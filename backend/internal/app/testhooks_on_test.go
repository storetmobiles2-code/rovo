//go:build testhooks

package app

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	platform "github.com/storetmobiles2-code/rovo/backend/internal/platform/app"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/config"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/testhooks"
)

// Not a credential: built here so that secret scanners do not have to guess.
var hookSecret = strings.Repeat("x", 16)

func hookApp(addr string) *App {
	return &App{
		Deps: &platform.Deps{
			Config:   &config.Config{TesthooksAddr: addr, TesthooksSecret: hookSecret},
			Services: map[string]any{},
		},
		Outbox: &testhooks.Outbox{},
	}
}

func hookCall(h http.Handler, method, path, secret, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if secret != "" {
		req.Header.Set("X-Rovo-Testhooks-Secret", secret)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestTesthooksHandlerServesTheOTPOutbox(t *testing.T) {
	a := hookApp(":9191")
	h := a.TesthooksHandler()
	if h == nil {
		t.Fatal("no handler although an address is configured")
	}
	a.Outbox.Add(testhooks.Message{Channel: "OTP", To: "+919999900011", Code: "111111"})
	a.Outbox.Add(testhooks.Message{Channel: "OTP", To: "+919999900011", Code: "222222"})

	const path = "/_test/otp?phone=%2B919999900011"
	if rec := hookCall(h, http.MethodGet, path, hookSecret, ""); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "222222") {
		t.Fatalf("latest code: %d %s", rec.Code, rec.Body)
	}
	for _, bad := range []string{"", "wrong-secret-value"} {
		if rec := hookCall(h, http.MethodGet, path, bad, ""); rec.Code != http.StatusForbidden {
			t.Fatalf("secret %q: got %d, want 403", bad, rec.Code)
		}
	}
	if rec := hookCall(h, http.MethodGet, "/_test/otp?phone=%2B910000000000", hookSecret, ""); rec.Code != http.StatusNotFound {
		t.Fatalf("unknown phone: got %d, want 404", rec.Code)
	}
}

// Controls the composition root does not provide must say so instead of panicking or claiming
// to have worked.
func TestTesthooksUnwiredControlsAnswer501(t *testing.T) {
	h := hookApp(":9191").TesthooksHandler()
	for _, path := range []string{"/_test/clock/advance", "/_test/jobs/run-due", "/_test/reset"} {
		if rec := hookCall(h, http.MethodPost, path, hookSecret, `{"advance":"1m"}`); rec.Code != http.StatusNotImplemented {
			t.Errorf("%s: got %d, want 501", path, rec.Code)
		}
	}
}

func TestTesthooksHandlerNeedsAnAddress(t *testing.T) {
	if hookApp("").TesthooksHandler() != nil {
		t.Fatal("handler returned although no address is configured")
	}
}
