package notifications

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/storetmobiles2-code/rovo/backend/internal/adapters/whatsapp"
	"github.com/storetmobiles2-code/rovo/backend/internal/modules/catalog"
	"github.com/storetmobiles2-code/rovo/backend/internal/modules/ordering"
	"github.com/storetmobiles2-code/rovo/backend/internal/modules/users"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/app"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/apperr"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/db"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/events"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/money"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/queue"
)

// AlertConfig switches the WhatsApp order alerts (doc 34 §1).
type AlertConfig struct {
	Enabled bool
}

// WhatsApp template names. Their texts, as submitted to Meta for approval, are in
// docs/runbooks/whatsapp-templates.md; body variables fill {{1}}, {{2}}, ... in order.
const (
	TemplateNewOrder           = "rovo_new_order"            // restaurant: code, items, total
	TemplateOrderCancelledShop = "rovo_order_cancelled_shop" // restaurant: code
	TemplateOrderAccepted      = "rovo_order_accepted"       // customer: name, restaurant, code, minutes
	TemplateOnTheWayCOD        = "rovo_order_on_the_way_cod" // customer: name, code, amount to pay
	TemplateOnTheWay           = "rovo_order_on_the_way"     // customer: name, code
	TemplateDelivered          = "rovo_order_delivered"      // customer: name, code
	TemplateCancelled          = "rovo_order_cancelled"      // customer: name, code, restaurant
	recipientCustomer          = "CUSTOMER"
	recipientRestaurant        = "RESTAURANT"
	alertHandler               = "notifications.order_alert"
	alertMaxAttempts           = 5
)

// OrderAlertArgs turns one order event into the WhatsApp messages it calls for.
type OrderAlertArgs struct {
	EventID   uuid.UUID `json:"eventId"`
	EventType string    `json:"eventType"`
	OrderID   uuid.UUID `json:"orderId"`
	ActorRole string    `json:"actorRole,omitempty"`
	// FromStatus is where a cancelled order stood, when the event says so.
	FromStatus string `json:"fromStatus,omitempty"`
}

// Kind implements queue.JobArgs.
func (OrderAlertArgs) Kind() string { return alertHandler }

// SendWhatsAppArgs sends one queued outbound message.
type SendWhatsAppArgs struct {
	MessageID uuid.UUID `json:"messageId"`
}

// Kind implements queue.JobArgs.
func (SendWhatsAppArgs) Kind() string { return "notifications.send_whatsapp" }

// alertEvents are the order events that alert someone.
var alertEvents = []string{
	ordering.EventOrderPlaced, ordering.EventOrderAccepted, ordering.EventOrderRejected,
	ordering.EventOrderCancelled, ordering.EventOrderPickedUp, ordering.EventOrderDelivered,
	ordering.EventOrderUndeliverable,
}

func (s *service) subscribe(reg *events.Registry) {
	for _, t := range alertEvents {
		reg.Subscribe(t, events.Subscriber{
			Handler: alertHandler,
			Queue:   queue.QueueDefault,
			Build: func(env events.Envelope, payload []byte) queue.JobArgs {
				var p struct {
					FromStatus string `json:"fromStatus"`
				}
				_ = json.Unmarshal(payload, &p) // an event without it is an order that was never cancelled
				return OrderAlertArgs{EventID: env.ID, EventType: env.Type, OrderID: env.AggregateID,
					ActorRole: env.Actor.Role, FromStatus: p.FromStatus}
			},
		})
	}
}

// planned is one message an event calls for, before its phone number is looked up.
type planned struct {
	recipient string
	template  string
	params    []string
}

// rupees formats paise for a message: 381 or 381.50.
func rupees(m money.Money) string {
	p := int64(m.Paise())
	if p%100 == 0 {
		return strconv.FormatInt(p/100, 10)
	}
	return fmt.Sprintf("%d.%02d", p/100, p%100)
}

// plan decides who hears about an event and with which template (doc 34 §1).
func plan(a OrderAlertArgs, o ordering.DeliveryOrder) []planned {
	name, code := o.CustomerFirstName, o.Code
	if name == "" {
		name = "there"
	}
	switch a.EventType {
	case ordering.EventOrderPlaced:
		return []planned{{recipientRestaurant, TemplateNewOrder, []string{code, strconv.Itoa(o.ItemCount), rupees(o.Total)}}}
	case ordering.EventOrderAccepted:
		minutes := "20"
		if o.PrepMinutes != nil {
			minutes = strconv.Itoa(*o.PrepMinutes)
		}
		return []planned{{recipientCustomer, TemplateOrderAccepted, []string{name, o.RestaurantName, code, minutes}}}
	case ordering.EventOrderPickedUp:
		if o.PaymentMethod == "COD" {
			return []planned{{recipientCustomer, TemplateOnTheWayCOD, []string{name, code, rupees(o.Total)}}}
		}
		return []planned{{recipientCustomer, TemplateOnTheWay, []string{name, code}}}
	case ordering.EventOrderDelivered:
		return []planned{{recipientCustomer, TemplateDelivered, []string{name, code}}}
	case ordering.EventOrderRejected, ordering.EventOrderUndeliverable:
		return []planned{{recipientCustomer, TemplateCancelled, []string{name, code, o.RestaurantName}}}
	case ordering.EventOrderCancelled:
		var out []planned
		// Whoever cancelled already knows; tell the other side.
		if a.ActorRole != "CUSTOMER" {
			out = append(out, planned{recipientCustomer, TemplateCancelled, []string{name, code, o.RestaurantName}})
		}
		// The shop's message says not to prepare the order, which is wrong once the rider has it.
		if a.ActorRole != "RESTAURANT_STAFF" && a.ActorRole != "RESTAURANT_OWNER" &&
			a.FromStatus != string(ordering.StatusPickedUp) {
			out = append(out, planned{recipientRestaurant, TemplateOrderCancelledShop, []string{code}})
		}
		return out
	}
	return nil
}

// OrderAlert records the messages for one order event and queues their sends. It runs once per
// event (processed_events); the messages go out in their own jobs so one slow send never holds
// the others.
func (s *service) OrderAlert(ctx context.Context, a OrderAlertArgs) error {
	if !s.alerts.Enabled || s.wa == nil {
		return nil
	}
	ord, ok := s.deps.Service(app.ServiceOrdering).(ordering.Service)
	if !ok {
		return errors.New("notifications: ordering service missing")
	}
	o, err := ord.DeliveryOrder(ctx, s.deps.Pool, a.OrderID)
	if err != nil {
		var ae *apperr.Error
		if errors.As(err, &ae) && ae.Status == http.StatusNotFound {
			return nil
		}
		return err
	}
	type row struct {
		planned
		to, lang string
	}
	var rows []row
	for _, p := range plan(a, o) {
		to, lang, err := s.recipient(ctx, p.recipient, o)
		if err != nil {
			return err
		}
		if to == "" {
			s.deps.Logger.WarnContext(ctx, "order alert skipped: no phone", "order_id", o.ID, "recipient", p.recipient)
			continue
		}
		rows = append(rows, row{p, to, lang})
	}
	return db.WithTx(ctx, s.deps.Pool, func(tx pgx.Tx) error {
		first, err := events.MarkProcessed(ctx, tx, alertHandler, a.EventID)
		if err != nil || !first {
			return err
		}
		for _, r := range rows {
			params, err := json.Marshal(r.params)
			if err != nil {
				return err
			}
			id := s.deps.IDs.NewID()
			tag, err := tx.Exec(ctx, `INSERT INTO outbound_messages
				(id, recipient_type, to_e164, template, lang, params, order_id, event_id, created_at)
				VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9) ON CONFLICT (event_id, recipient_type) DO NOTHING`,
				id, r.recipient, r.to, r.template, r.lang, params, o.ID, a.EventID, s.deps.Clock.Now())
			if err != nil {
				return err
			}
			if tag.RowsAffected() == 0 {
				continue
			}
			if err := s.deps.Queue.EnqueueTx(ctx, tx, SendWhatsAppArgs{MessageID: id},
				queue.InsertOpts{Queue: queue.QueueDefault, MaxAttempts: alertMaxAttempts}); err != nil {
				return err
			}
		}
		return nil
	})
}

// recipient finds the phone and template language for one side of the order. An empty phone
// means there is no one to message.
func (s *service) recipient(ctx context.Context, who string, o ordering.DeliveryOrder) (string, string, error) {
	if who == recipientRestaurant {
		cat, ok := s.deps.Service(app.ServiceCatalog).(catalog.Service)
		if !ok {
			return "", "", errors.New("notifications: catalog service missing")
		}
		c, err := cat.PickupContact(ctx, o.RestaurantID)
		if err != nil {
			return "", "", err
		}
		return c.Phone, "en", nil
	}
	us, ok := s.deps.Service(app.ServiceUsers).(users.Service)
	if !ok {
		return "", "", errors.New("notifications: users service missing")
	}
	me, err := us.Me(ctx, o.CustomerID)
	if err != nil {
		return "", "", err
	}
	phone, err := us.ContactPhone(ctx, o.CustomerID)
	if err != nil {
		return "", "", err
	}
	lang := "en"
	if me.PreferredLocale == "te" {
		lang = "te"
	}
	return phone, lang, nil
}

// SendWhatsApp sends one queued message. A refusal that cannot succeed on retry, or the last
// attempt, marks it FAILED so ops can see it; anything else is retried by the queue.
func (s *service) SendWhatsApp(ctx context.Context, id uuid.UUID, attempt, maxAttempts int) error {
	var (
		to, template, lang, status string
		raw                        []byte
	)
	err := s.deps.Pool.QueryRow(ctx, `SELECT to_e164, template, lang, params, status FROM outbound_messages WHERE id = $1`, id).
		Scan(&to, &template, &lang, &raw, &status)
	if db.IsNoRows(err) || (err == nil && status != "QUEUED") {
		return nil
	}
	if err != nil {
		return err
	}
	var params []string
	if err := json.Unmarshal(raw, &params); err != nil {
		return err
	}
	msgID, sendErr := s.wa.Send(ctx, whatsapp.Message{To: to, Template: template, Lang: lang, Body: params})
	now := s.deps.Clock.Now()
	if sendErr == nil {
		_, err := s.deps.Pool.Exec(ctx, `UPDATE outbound_messages SET status = 'SENT', provider_message_id = $2,
			attempts = $3, sent_at = $4, last_error = NULL WHERE id = $1 AND status = 'QUEUED'`, id, msgID, attempt, now)
		return err
	}
	final := whatsapp.IsPermanent(sendErr) || attempt >= maxAttempts
	msg := sendErr.Error()
	if len(msg) > 500 {
		msg = msg[:500]
	}
	if _, err := s.deps.Pool.Exec(ctx, `UPDATE outbound_messages SET attempts = $2, last_error = $3,
		status = CASE WHEN $4 THEN 'FAILED' ELSE status END WHERE id = $1 AND status = 'QUEUED'`,
		id, attempt, msg, final); err != nil {
		return err
	}
	if final {
		s.deps.Logger.WarnContext(ctx, "whatsapp message failed", "message_id", id, "template", template, "error", msg)
		return nil
	}
	return sendErr
}

type orderAlertWorker struct {
	queue.WorkerDefaults[OrderAlertArgs]
	s *service
}

func (w *orderAlertWorker) Work(ctx context.Context, j *queue.Job[OrderAlertArgs]) error {
	return w.s.OrderAlert(ctx, j.Args)
}

type sendWhatsAppWorker struct {
	queue.WorkerDefaults[SendWhatsAppArgs]
	s *service
}

func (w *sendWhatsAppWorker) Work(ctx context.Context, j *queue.Job[SendWhatsAppArgs]) error {
	return w.s.SendWhatsApp(ctx, j.Args.MessageID, j.Attempt, j.MaxAttempts)
}

// Timeout keeps one stuck send from holding a worker.
func (w *sendWhatsAppWorker) Timeout(*queue.Job[SendWhatsAppArgs]) time.Duration {
	return 30 * time.Second
}
