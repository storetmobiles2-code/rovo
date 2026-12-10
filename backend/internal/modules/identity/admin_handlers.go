package identity

import (
	"net/http"
	"time"

	"github.com/storetmobiles2-code/rovo/backend/internal/modules/users"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/app"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/apperr"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/auth"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/httpx"
)

func (s *service) registerAdminRoutes(mux *httpx.Mux) {
	mux.Handle("POST /api/v1/auth/admin/login", adminHostOnly(s.handleAdminLogin))
	mux.Handle("POST /api/v1/auth/admin/mfa", adminHostOnly(s.handleAdminMFA))
	mux.Handle("POST /api/v1/auth/admin/setup/start", adminHostOnly(s.handleAdminSetupStart))
	mux.Handle("POST /api/v1/auth/admin/setup/complete", adminHostOnly(s.handleAdminSetupComplete))
	mux.Handle("POST /api/v1/auth/admin/step-up", adminHostOnly(httpx.RequireAdmin(s.handleAdminStepUp)))
	mux.Handle("POST /api/v1/auth/admin/password", adminHostOnly(httpx.RequireAdmin(s.handleAdminPassword)))
	mux.Handle("POST /api/v1/auth/admin/totp/enrol", adminHostOnly(httpx.RequireAdmin(s.handleTOTPEnrol)))
	mux.Handle("POST /api/v1/auth/admin/totp/confirm", adminHostOnly(httpx.RequireAdmin(s.handleTOTPConfirm)))
}

// adminHostOnly refuses admin auth endpoints on any host but the admin console's.
func adminHostOnly(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if httpx.AudienceFrom(r.Context()) != auth.AudienceAdmin {
			httpx.Error(w, r, apperr.NotFound("Not found."))
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		h(w, r)
	}
}

type adminLoginBody struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

type adminLoginResponse struct {
	MFAToken   string   `json:"mfaToken"`
	MFAMethods []string `json:"mfaMethods"`
}

func (s *service) handleAdminLogin(w http.ResponseWriter, r *http.Request) {
	body, err := httpx.DecodeJSON[adminLoginBody](w, r, 4<<10)
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	ch, err := s.AdminLogin(r.Context(), AdminLoginInput{Email: body.Email, Password: body.Password,
		IP: httpx.ClientIP(r), UserAgent: r.UserAgent()})
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, adminLoginResponse{MFAToken: ch.MFAToken, MFAMethods: ch.Methods})
}

type adminMFABody struct {
	MFAToken     string  `json:"mfaToken"`
	TOTP         *string `json:"totp"`
	RecoveryCode *string `json:"recoveryCode"`
}

type adminMFAResponse struct {
	User                users.Me  `json:"user"`
	AccessExpiresAt     time.Time `json:"accessExpiresAt"`
	MustChangePassword  bool      `json:"mustChangePassword"`
	TOTPReenrolRequired bool      `json:"totpReenrolRequired"`
}

func deref(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func (s *service) handleAdminMFA(w http.ResponseWriter, r *http.Request) {
	body, err := httpx.DecodeJSON[adminMFABody](w, r, 4<<10)
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	sess, err := s.AdminMFA(r.Context(), AdminMFAInput{MFAToken: body.MFAToken, TOTP: deref(body.TOTP),
		RecoveryCode: deref(body.RecoveryCode), IP: httpx.ClientIP(r), UserAgent: r.UserAgent()})
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	usersSvc, ok := s.deps.Service(app.ServiceUsers).(users.Service)
	if !ok {
		httpx.Error(w, r, apperr.Unavailable("", "Profile service unavailable."))
		return
	}
	me, err := usersSvc.Me(r.Context(), sess.Principal.UserID)
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	s.deps.Cookies.SetSession(w, auth.AudienceAdmin, sess.AccessToken, sess.AccessExpiresAt, sess.RefreshToken,
		sess.RefreshMaxAge, s.deps.Clock.Now())
	httpx.JSON(w, http.StatusOK, adminMFAResponse{User: me, AccessExpiresAt: sess.AccessExpiresAt,
		MustChangePassword: sess.MustChangePassword, TOTPReenrolRequired: sess.TOTPReenrolRequired})
}

type setupTokenBody struct {
	Token string `json:"token"`
}

type totpEnrolmentResponse struct {
	Email      string `json:"email"`
	TOTPSecret string `json:"totpSecret"`
	TOTPURI    string `json:"totpUri"`
}

func (s *service) handleAdminSetupStart(w http.ResponseWriter, r *http.Request) {
	body, err := httpx.DecodeJSON[setupTokenBody](w, r, 4<<10)
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	e, err := s.StartAdminSetup(r.Context(), body.Token)
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, totpEnrolmentResponse{Email: e.Email, TOTPSecret: e.Secret, TOTPURI: e.URI})
}

type setupCompleteBody struct {
	Token    string `json:"token"`
	Password string `json:"password"`
	TOTP     string `json:"totp"`
}

type recoveryCodesResponse struct {
	RecoveryCodes []string `json:"recoveryCodes"`
}

func (s *service) handleAdminSetupComplete(w http.ResponseWriter, r *http.Request) {
	body, err := httpx.DecodeJSON[setupCompleteBody](w, r, 4<<10)
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	codes, err := s.CompleteAdminSetup(r.Context(), AdminSetupInput(body))
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, recoveryCodesResponse{RecoveryCodes: codes})
}

type totpBody struct {
	TOTP string `json:"totp"`
}

func (s *service) handleAdminStepUp(w http.ResponseWriter, r *http.Request) {
	body, err := httpx.DecodeJSON[totpBody](w, r, 1<<10)
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	until, err := s.AdminStepUp(r.Context(), httpx.Principal(r), body.TOTP)
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]time.Time{"stepUpExpiresAt": until})
}

type passwordChangeBody struct {
	CurrentPassword string `json:"currentPassword"`
	NewPassword     string `json:"newPassword"`
}

func (s *service) handleAdminPassword(w http.ResponseWriter, r *http.Request) {
	body, err := httpx.DecodeJSON[passwordChangeBody](w, r, 4<<10)
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	if err := s.ChangeAdminPassword(r.Context(), httpx.Principal(r), body.CurrentPassword, body.NewPassword); err != nil {
		httpx.Error(w, r, err)
		return
	}
	httpx.NoContent(w)
}

func (s *service) handleTOTPEnrol(w http.ResponseWriter, r *http.Request) {
	e, err := s.StartTOTPEnrolment(r.Context(), httpx.Principal(r))
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, totpEnrolmentResponse{Email: e.Email, TOTPSecret: e.Secret, TOTPURI: e.URI})
}

func (s *service) handleTOTPConfirm(w http.ResponseWriter, r *http.Request) {
	body, err := httpx.DecodeJSON[totpBody](w, r, 1<<10)
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	codes, err := s.ConfirmTOTPEnrolment(r.Context(), httpx.Principal(r), body.TOTP)
	if err != nil {
		httpx.Error(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, recoveryCodesResponse{RecoveryCodes: codes})
}
