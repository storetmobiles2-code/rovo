package turnstile

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/storetmobiles2-code/rovo/backend/internal/adapters/botchallenge"
)

func TestVerify(t *testing.T) {
	var gotForm map[string]string
	reply := `{"success":true,"hostname":"app.rovo.in","action":"otp_request"}`
	status := http.StatusOK
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		gotForm = map[string]string{"secret": r.PostForm.Get("secret"), "response": r.PostForm.Get("response"), "remoteip": r.PostForm.Get("remoteip")}
		w.WriteHeader(status)
		_, _ = w.Write([]byte(reply))
	}))
	defer srv.Close()
	v := New("site", "sekret", WithEndpoint(srv.URL))
	check := botchallenge.Check{Token: "tok", RemoteIP: "203.0.113.9", Hostname: "app.rovo.in", Action: botchallenge.ActionOTPRequest}

	if err := v.Verify(context.Background(), check); err != nil {
		t.Fatalf("valid token: %v", err)
	}
	if gotForm["secret"] != "sekret" || gotForm["response"] != "tok" || gotForm["remoteip"] != "203.0.113.9" {
		t.Errorf("form = %v", gotForm)
	}

	cases := []struct {
		name   string
		status int
		reply  string
		check  botchallenge.Check
		want   error
	}{
		{"empty token", 200, reply, botchallenge.Check{Hostname: "app.rovo.in"}, botchallenge.ErrFailed},
		{"rejected", 200, `{"success":false,"error-codes":["timeout-or-duplicate"]}`, check, botchallenge.ErrFailed},
		{"other hostname", 200, `{"success":true,"hostname":"evil.example","action":"otp_request"}`, check, botchallenge.ErrFailed},
		{"other action", 200, `{"success":true,"hostname":"app.rovo.in","action":"signup"}`, check, botchallenge.ErrFailed},
		{"internal error", 200, `{"success":false,"error-codes":["internal-error"]}`, check, botchallenge.ErrUnavailable},
		{"bad secret", 200, `{"success":false,"error-codes":["invalid-input-secret"]}`, check, botchallenge.ErrUnavailable},
		{"5xx", 503, `oops`, check, botchallenge.ErrUnavailable},
		{"garbage", 200, `<html>`, check, botchallenge.ErrUnavailable},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			status, reply = tc.status, tc.reply
			if err := v.Verify(context.Background(), tc.check); !errors.Is(err, tc.want) {
				t.Errorf("Verify = %v, want %v", err, tc.want)
			}
		})
	}

	srv.Close()
	if err := v.Verify(context.Background(), check); !errors.Is(err, botchallenge.ErrUnavailable) {
		t.Errorf("server down = %v, want ErrUnavailable", err)
	}
}
