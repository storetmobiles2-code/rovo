package users

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/storetmobiles2-code/rovo/backend/internal/modules/adminaudit"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/app"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/apperr"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/auth"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/db"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/httpx"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/obs"
)

// Cash-on-delivery standing (R5): a cash order that fails through the customer's fault is a
// strike, and the second strike switches cash on delivery off until ops switch it back on.

// StrikesToDisableCOD is cod.strikes_to_disable (doc 13 §5.1).
const StrikesToDisableCOD = 2

const (
	codEnabled     = "ENABLED"
	codDisabled    = "DISABLED"
	codStrikesText = "COD_STRIKES"
)

// codRoles may switch a customer's cash on delivery on or off (doc 11).
var codRoles = []auth.Role{auth.RoleAdminSuper, auth.RoleAdminOps, auth.RoleAdminSupport}

func (s *service) AddCODStrike(ctx context.Context, tx pgx.Tx, userID uuid.UUID) error {
	_, err := tx.Exec(ctx, `INSERT INTO customer_profiles AS p (user_id, cod_strike_count) VALUES ($1, 1)
		ON CONFLICT (user_id) DO UPDATE SET
		  cod_strike_count = p.cod_strike_count + 1,
		  cod_status = CASE WHEN p.cod_strike_count + 1 >= $2 THEN 'DISABLED' ELSE p.cod_status END,
		  cod_disabled_reason = CASE WHEN p.cod_strike_count + 1 >= $2 AND p.cod_status = 'ENABLED' THEN $3
		                             ELSE p.cod_disabled_reason END`,
		userID, StrikesToDisableCOD, codStrikesText)
	return err
}

// CODStatus is the answer to a cod-status command.
type CODStatus struct {
	UserID  uuid.UUID `json:"userId"`
	Status  string    `json:"status"`
	Strikes int       `json:"strikes"`
}

// SetCODStatus switches cash on delivery on or off for a customer. Switching it on clears the
// strikes, so one more failed order does not switch it straight off again.
func (s *service) SetCODStatus(ctx context.Context, p *auth.Principal, userID uuid.UUID, status, reason string) (CODStatus, error) {
	if p == nil || p.Audience != auth.AudienceAdmin || !p.HasRole(codRoles...) {
		return CODStatus{}, apperr.Forbidden(apperr.CodeForbidden, "You cannot change cash on delivery.")
	}
	if status != codEnabled && status != codDisabled {
		return CODStatus{}, apperr.Validation(apperr.FieldError{Field: "status", Code: "INVALID_ENUM", Detail: "must be ENABLED or DISABLED"})
	}
	reason = strings.TrimSpace(reason)
	if n := len([]rune(reason)); n < 3 || n > 500 {
		return CODStatus{}, apperr.Validation(apperr.FieldError{Field: "reason", Code: "OUT_OF_RANGE", Detail: "3 to 500 characters"})
	}
	return db.InTx(ctx, s.deps.Pool, func(tx pgx.Tx) (CODStatus, error) {
		// Members have no city of their own; an admin limited to some cities reaches those with an
		// address there.
		var known bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM users u WHERE u.id = $1 AND u.kind = 'MEMBER'
			AND ($2::uuid[] IS NULL OR EXISTS (SELECT 1 FROM customer_addresses a WHERE a.user_id = u.id AND a.city_id = ANY($2))))`,
			userID, nilIfNoScope(p.CityScopes)).Scan(&known); err != nil {
			return CODStatus{}, err
		}
		if !known {
			return CODStatus{}, apperr.NotFound("Customer not found.")
		}
		if _, err := tx.Exec(ctx, `INSERT INTO customer_profiles (user_id) VALUES ($1) ON CONFLICT (user_id) DO NOTHING`, userID); err != nil {
			return CODStatus{}, err
		}
		var from string
		if err := tx.QueryRow(ctx, `SELECT cod_status FROM customer_profiles WHERE user_id = $1 FOR UPDATE`, userID).Scan(&from); err != nil {
			return CODStatus{}, err
		}
		out := CODStatus{UserID: userID, Status: status}
		if err := tx.QueryRow(ctx, `UPDATE customer_profiles SET cod_status = $2,
			cod_disabled_reason = CASE WHEN $2 = 'DISABLED' THEN $3 END,
			cod_strike_count = CASE WHEN $2 = 'ENABLED' THEN 0 ELSE cod_strike_count END
			WHERE user_id = $1 RETURNING cod_strike_count`, userID, status, reason).Scan(&out.Strikes); err != nil {
			return CODStatus{}, err
		}
		audit, ok := s.deps.Service(app.ServiceAdminAudit).(adminaudit.Service)
		if !ok {
			return CODStatus{}, apperr.Unavailable("", "The audit log is unavailable right now.")
		}
		changes, err := json.Marshal(map[string]any{"codStatus": map[string]string{"from": from, "to": status}})
		if err != nil {
			return CODStatus{}, err
		}
		roles := make([]string, len(p.Roles))
		for i, r := range p.Roles {
			roles[i] = string(r)
		}
		return out, audit.Record(ctx, tx, adminaudit.Entry{
			OccurredAt: s.deps.Clock.Now(), ActorType: adminaudit.ActorAdmin, ActorID: p.UserID, ActorRoles: roles,
			SessionID: p.SessionID, RequestID: obs.RequestID(ctx), Action: "customer.cod_status", ResourceType: "user",
			ResourceID: userID, Outcome: adminaudit.OutcomeSuccess, Reason: reason, Changes: changes,
			RetentionClass: adminaudit.RetentionOps2Y,
		})
	})
}

func nilIfNoScope(ids []uuid.UUID) []uuid.UUID {
	if len(ids) == 0 {
		return nil
	}
	return ids
}

type codStatusBody struct {
	Status string `json:"status"`
	Reason string `json:"reason"`
}

func (s *service) handleCODStatus(w http.ResponseWriter, r *http.Request) {
	if httpx.AudienceFrom(r.Context()) != auth.AudienceAdmin {
		httpx.Error(w, r, apperr.NotFound("Not found."))
		return
	}
	httpx.Require(codRoles...)(func(w http.ResponseWriter, r *http.Request) {
		id, err := uuid.Parse(r.PathValue("id"))
		if err != nil {
			httpx.Error(w, r, apperr.NotFound("Customer not found."))
			return
		}
		in, err := httpx.DecodeJSON[codStatusBody](w, r, 4<<10)
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		out, err := s.SetCODStatus(r.Context(), httpx.Principal(r), id, in.Status, in.Reason)
		if err != nil {
			httpx.Error(w, r, err)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		httpx.JSON(w, http.StatusOK, out)
	})(w, r)
}
