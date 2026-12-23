// Package dispatch owns rider onboarding/approval, online/offline + location pings, the two-tier
// candidate search (R34), offers with the 45 s timeout cascade (River) and REVOKED, admin manual
// assign, delivery milestones, the delivery OTP (prepaid ≥ ₹300, R39), COD collection + cash-in-
// hand limit (R6) and undeliverable handling (charter §3, doc 06).
//
// The launch version (doc 34 step 3) runs on manual assignment: ops assign each delivery to an
// online rider from the admin app, and the rider moves it through arrived, picked up and
// delivered from the rider app. A delivery that fails at the door is reported by the rider and
// decided by ops (undeliverable.go). Offers and the automatic cascade come later; StartDispatch and
// AcceptOffer stay unimplemented until then.
package dispatch

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/storetmobiles2-code/rovo/backend/internal/modules/adminaudit"
	"github.com/storetmobiles2-code/rovo/backend/internal/modules/catalog"
	"github.com/storetmobiles2-code/rovo/backend/internal/modules/identity"
	"github.com/storetmobiles2-code/rovo/backend/internal/modules/ordering"
	"github.com/storetmobiles2-code/rovo/backend/internal/modules/users"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/app"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/apperr"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/queue"
)

// Service is the dispatch module's public API (charter §5).
type Service interface {
	// StartDispatch begins the candidate search and offer cascade for a ready order.
	StartDispatch(ctx context.Context, orderID uuid.UUID) error
	// AcceptOffer assigns a delivery to the accepting rider.
	AcceptOffer(ctx context.Context, offerID, riderID uuid.UUID) (Delivery, error)
	// OrderAccepted creates the order's delivery, UNASSIGNED, inside the accept transaction (D-01).
	OrderAccepted(ctx context.Context, tx pgx.Tx, orderID uuid.UUID) error
	// OrderClosed cancels the order's open delivery and frees its rider (D-15).
	OrderClosed(ctx context.Context, tx pgx.Tx, orderID uuid.UUID) error
	// LockDelivery locks the order's delivery, if any, ahead of a cancel (doc 13 §7.1).
	LockDelivery(ctx context.Context, tx pgx.Tx, orderID uuid.UUID) error
}

// Delivery is the delivery aggregate view.
type Delivery struct {
	ID      uuid.UUID
	OrderID uuid.UUID
	RiderID uuid.UUID
	Status  string
	Version int
}

// OfferTimeoutArgs expires an unaccepted offer and advances the cascade (R16/R34).
type OfferTimeoutArgs struct {
	OfferID uuid.UUID `json:"offerId"`
}

// Kind implements queue.JobArgs.
func (OfferTimeoutArgs) Kind() string { return "dispatch.offer_timeout" }

// DispatchRetryArgs re-runs the candidate search when no rider accepted (R34).
type DispatchRetryArgs struct {
	OrderID uuid.UUID `json:"orderId"`
	Attempt int       `json:"attempt"`
}

// Kind implements queue.JobArgs.
func (DispatchRetryArgs) Kind() string { return "dispatch.retry" }

type service struct{ deps *app.Deps }

// New constructs the dispatch module.
func New(deps *app.Deps) *app.Module {
	s := &service{deps: deps}
	return &app.Module{Name: app.ServiceDispatch, Service: Service(s), Routes: s.registerRoutes, Jobs: s.registerJobs}
}

func (s *service) StartDispatch(context.Context, uuid.UUID) error {
	return apperr.NotImplemented("dispatch.StartDispatch")
}

func (s *service) AcceptOffer(context.Context, uuid.UUID, uuid.UUID) (Delivery, error) {
	return Delivery{}, apperr.NotImplemented("dispatch.AcceptOffer")
}

func (s *service) registerJobs(_ *queue.Registry, _ *app.Deps) {}

func (s *service) ordering() (ordering.Service, error) {
	o, ok := s.deps.Service(app.ServiceOrdering).(ordering.Service)
	if !ok {
		return nil, apperr.Unavailable("", "Orders are unavailable right now.")
	}
	return o, nil
}

func (s *service) catalog() (catalog.Service, error) {
	c, ok := s.deps.Service(app.ServiceCatalog).(catalog.Service)
	if !ok {
		return nil, apperr.Unavailable("", "Restaurants are unavailable right now.")
	}
	return c, nil
}

func (s *service) users() (users.Service, error) {
	u, ok := s.deps.Service(app.ServiceUsers).(users.Service)
	if !ok {
		return nil, apperr.Unavailable("", "Accounts are unavailable right now.")
	}
	return u, nil
}

func (s *service) identity() (identity.Service, error) {
	i, ok := s.deps.Service(app.ServiceIdentity).(identity.Service)
	if !ok {
		return nil, apperr.Unavailable("", "Sign-in service unavailable.")
	}
	return i, nil
}

func (s *service) audit() (adminaudit.Service, bool) {
	a, ok := s.deps.Service(app.ServiceAdminAudit).(adminaudit.Service)
	return a, ok
}
