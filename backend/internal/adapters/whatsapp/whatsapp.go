// Package whatsapp sends WhatsApp template messages through Meta's WhatsApp Cloud API (doc 34
// §1: login codes and order alerts by WhatsApp at launch). It needs no SDK: one JSON POST per
// message. Fake records messages in the testhooks outbox for dev, CI and E2E tests.
package whatsapp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/storetmobiles2-code/rovo/backend/internal/platform/testhooks"
)

// Message is one approved template message.
type Message struct {
	// To is the recipient in E.164 (+91...).
	To string
	// Template is the approved template name, e.g. rovo_login_code.
	Template string
	// Lang is the template language code, e.g. en or te.
	Lang string
	// Body fills the body's {{1}}, {{2}}, ... in order.
	Body []string
	// Button, when set, fills the first URL or copy-code button (authentication templates).
	Button string
}

// Sender sends one template message and returns the provider's message id.
type Sender interface {
	Send(ctx context.Context, m Message) (string, error)
}

// PermanentError is a refusal that will not succeed on retry (a bad number, an unapproved or
// paused template, a missing permission). Callers stop retrying on it.
type PermanentError struct {
	Status  int
	Code    int
	Message string
}

func (e *PermanentError) Error() string {
	return fmt.Sprintf("whatsapp: refused (http %d, code %d): %s", e.Status, e.Code, e.Message)
}

// IsPermanent reports whether err will not succeed on retry.
func IsPermanent(err error) bool {
	var p *PermanentError
	return errors.As(err, &p)
}

// Cloud sends through the WhatsApp Cloud API.
type Cloud struct {
	BaseURL       string // https://graph.facebook.com
	APIVersion    string // v21.0
	PhoneNumberID string
	AccessToken   string
	HTTP          *http.Client
}

// NewCloud builds a Cloud sender with a 10 s timeout.
func NewCloud(baseURL, version, phoneNumberID, token string) *Cloud {
	return &Cloud{BaseURL: strings.TrimRight(baseURL, "/"), APIVersion: version, PhoneNumberID: phoneNumberID,
		AccessToken: token, HTTP: &http.Client{Timeout: 10 * time.Second}}
}

type param struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

type component struct {
	Type       string  `json:"type"`
	SubType    string  `json:"sub_type,omitempty"`
	Index      string  `json:"index,omitempty"`
	Parameters []param `json:"parameters"`
}

type request struct {
	MessagingProduct string `json:"messaging_product"`
	To               string `json:"to"`
	Type             string `json:"type"`
	Template         struct {
		Name     string `json:"name"`
		Language struct {
			Code string `json:"code"`
		} `json:"language"`
		Components []component `json:"components,omitempty"`
	} `json:"template"`
}

// payload builds the Cloud API request body for m.
func payload(m Message) request {
	var r request
	r.MessagingProduct = "whatsapp"
	r.To = strings.TrimPrefix(m.To, "+")
	r.Type = "template"
	r.Template.Name = m.Template
	r.Template.Language.Code = m.Lang
	if len(m.Body) > 0 {
		c := component{Type: "body"}
		for _, v := range m.Body {
			c.Parameters = append(c.Parameters, param{Type: "text", Text: v})
		}
		r.Template.Components = append(r.Template.Components, c)
	}
	if m.Button != "" {
		r.Template.Components = append(r.Template.Components, component{Type: "button", SubType: "url", Index: "0",
			Parameters: []param{{Type: "text", Text: m.Button}}})
	}
	return r
}

// Send posts the message. 4xx answers other than 429 are permanent.
func (c *Cloud) Send(ctx context.Context, m Message) (string, error) {
	body, err := json.Marshal(payload(m))
	if err != nil {
		return "", err
	}
	url := fmt.Sprintf("%s/%s/%s/messages", c.BaseURL, c.APIVersion, c.PhoneNumberID)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+c.AccessToken)
	res, err := c.HTTP.Do(req)
	if err != nil {
		return "", fmt.Errorf("whatsapp: send: %w", err)
	}
	defer func() { _ = res.Body.Close() }()
	raw, err := io.ReadAll(io.LimitReader(res.Body, 64<<10))
	if err != nil {
		return "", fmt.Errorf("whatsapp: read answer: %w", err)
	}
	var out struct {
		Messages []struct {
			ID string `json:"id"`
		} `json:"messages"`
		Error *struct {
			Message string `json:"message"`
			Code    int    `json:"code"`
		} `json:"error"`
	}
	_ = json.Unmarshal(raw, &out)
	if res.StatusCode >= 200 && res.StatusCode < 300 && len(out.Messages) > 0 {
		return out.Messages[0].ID, nil
	}
	msg, code := http.StatusText(res.StatusCode), 0
	if out.Error != nil {
		msg, code = out.Error.Message, out.Error.Code
	}
	if res.StatusCode >= 400 && res.StatusCode < 500 && res.StatusCode != http.StatusTooManyRequests {
		return "", &PermanentError{Status: res.StatusCode, Code: code, Message: msg}
	}
	return "", fmt.Errorf("whatsapp: http %d, code %d: %s", res.StatusCode, code, msg)
}

// Fake records each message in the testhooks outbox and never fails.
type Fake struct{ Outbox *testhooks.Outbox }

// Send records m.
func (f Fake) Send(_ context.Context, m Message) (string, error) {
	if f.Outbox != nil {
		meta := map[string]string{"lang": m.Lang}
		for i, v := range m.Body {
			meta[fmt.Sprintf("p%d", i+1)] = v
		}
		f.Outbox.Add(testhooks.Message{Channel: "WHATSAPP", To: m.To, Body: m.Template, Meta: meta,
			CreatedAt: time.Now().UTC()})
	}
	return "fake-wa-" + uuid.NewString(), nil
}

var (
	_ Sender = (*Cloud)(nil)
	_ Sender = Fake{}
)
