package whatsapp

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestCloudSendsTemplateWithCodeButton(t *testing.T) {
	var got map[string]any
	var auth, path string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth, path = r.Header.Get("Authorization"), r.URL.Path
		_ = json.NewDecoder(r.Body).Decode(&got)
		_, _ = w.Write([]byte(`{"messages":[{"id":"wamid.1"}]}`))
	}))
	defer srv.Close()

	c := NewCloud(srv.URL, "v21.0", "123", "tok")
	id, err := c.Send(context.Background(), Message{To: "+919876543210", Template: "rovo_login_code", Lang: "en",
		Body: []string{"482913"}, Button: "482913"})
	if err != nil || id != "wamid.1" {
		t.Fatalf("send = %q, %v", id, err)
	}
	if auth != "Bearer tok" || path != "/v21.0/123/messages" {
		t.Fatalf("auth %q path %q", auth, path)
	}
	if got["to"] != "919876543210" || got["type"] != "template" {
		t.Fatalf("payload %v", got)
	}
	tpl := got["template"].(map[string]any)
	comps := tpl["components"].([]any)
	if tpl["name"] != "rovo_login_code" || len(comps) != 2 {
		t.Fatalf("template %v", tpl)
	}
	btn := comps[1].(map[string]any)
	if btn["type"] != "button" || btn["sub_type"] != "url" || btn["index"] != "0" {
		t.Fatalf("button %v", btn)
	}
}

func TestCloudClassifiesRefusals(t *testing.T) {
	status := http.StatusBadRequest
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		_, _ = w.Write([]byte(`{"error":{"message":"Template name does not exist","code":132001}}`))
	}))
	defer srv.Close()
	c := NewCloud(srv.URL, "v21.0", "123", "tok")

	_, err := c.Send(context.Background(), Message{To: "+919876543210", Template: "x", Lang: "en"})
	if !IsPermanent(err) {
		t.Fatalf("400 should be permanent, got %v", err)
	}
	status = http.StatusTooManyRequests
	if _, err = c.Send(context.Background(), Message{To: "+919876543210", Template: "x", Lang: "en"}); err == nil || IsPermanent(err) {
		t.Fatalf("429 should be retryable, got %v", err)
	}
	status = http.StatusBadGateway
	if _, err = c.Send(context.Background(), Message{To: "+919876543210", Template: "x", Lang: "en"}); err == nil || IsPermanent(err) {
		t.Fatalf("502 should be retryable, got %v", err)
	}
}
