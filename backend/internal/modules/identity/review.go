package identity

import (
	"context"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/storetmobiles2-code/rovo/backend/internal/modules/adminaudit"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/app"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/apperr"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/auth"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/obs"
)

// Store reviewer sign-in. Apple and Google review the customer app but cannot receive our WhatsApp
// code, so ROVO_REVIEWER_LOGINS may name a few phone numbers with a fixed code each. It is off when
// that is empty. Such a login:
//   - works on the customer app only, and goes through the same bot check, send budgets, attempt
//     limit and lockout as any other;
//   - opens nothing but a plain customer account: an account that holds any other role is refused,
//     and a role granted later ends the session at its next refresh;
//   - ends when the number is taken out of the configuration;
//   - is audited and logged as a security event.

// providerReview marks a challenge that carries a configured code (otp_challenges.provider).
const providerReview = "REVIEW"

// amrReview marks a session opened with a configured code (sessions.amr).
const amrReview = "review"

// reviewAccountName is what restaurants and riders see on an order from a new review account.
const reviewAccountName = "Test (app review)"

func isReview(provider *string) bool { return provider != nil && *provider == providerReview }

func reviewProvider(review bool) *string {
	if !review {
		return nil
	}
	p := providerReview
	return &p
}

// reviewCode returns the configured code for a review number on the customer app.
func (s *service) reviewCode(phone string, aud auth.Audience) (string, bool) {
	if s.deps.Config == nil || aud != auth.AudienceCustomer {
		return "", false
	}
	code, ok := s.deps.Config.ReviewerLogins[phone]
	return code, ok
}

func (s *service) reviewAllowed(phone string, aud auth.Audience) bool {
	_, ok := s.reviewCode(phone, aud)
	return ok
}

type reviewLogin struct {
	userID uuid.UUID
	isNew  bool
	ip     string
}

// openReview checks and records a review sign-in after the code was right.
func (s *service) openReview(ctx context.Context, tx pgx.Tx, in reviewLogin, now time.Time) (*apperr.Error, error) {
	grants, err := loadGrants(ctx, tx, in.userID)
	if err != nil {
		return nil, err
	}
	outcome, reason := adminaudit.OutcomeSuccess, ""
	if !plainCustomer(grants) {
		outcome, reason = adminaudit.OutcomeDenied, "ACCOUNT_HAS_OTHER_ROLES"
	}
	s.deps.Logger.WarnContext(ctx, "store review sign-in", "log.stream", "security", "user_id", in.userID,
		"outcome", string(outcome))
	if audit, ok := s.deps.Service(app.ServiceAdminAudit).(adminaudit.Service); ok {
		if err := audit.Record(ctx, tx, adminaudit.Entry{OccurredAt: now, ActorType: adminaudit.ActorUser, ActorID: in.userID,
			RequestID: obs.RequestID(ctx), Action: "auth.review_login", ResourceType: "user", ResourceID: in.userID,
			Outcome: outcome, Reason: reason}); err != nil {
			return nil, err
		}
	}
	if outcome != adminaudit.OutcomeSuccess {
		return apperr.Forbidden(apperr.CodeAccountBlocked, "This account is not available. Contact support."), nil
	}
	if in.isNew {
		if _, err := tx.Exec(ctx, `UPDATE users SET full_name = $2 WHERE id = $1`, in.userID, reviewAccountName); err != nil {
			return nil, err
		}
	}
	return nil, nil
}

// reviewStillAllowed is checked at every refresh of a review session.
func (s *service) reviewStillAllowed(phone string, aud auth.Audience, grants []grant) bool {
	return s.reviewAllowed(phone, aud) && plainCustomer(grants)
}

// plainCustomer reports whether the account holds no role other than CUSTOMER.
func plainCustomer(grants []grant) bool {
	return !slices.ContainsFunc(grants, func(g grant) bool { return g.role != auth.RoleCustomer })
}
