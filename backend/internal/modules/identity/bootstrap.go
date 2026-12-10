package identity

import (
	"context"
	"errors"
	"net/mail"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/storetmobiles2-code/rovo/backend/internal/platform/auth"
	"github.com/storetmobiles2-code/rovo/backend/internal/platform/db"
)

// ErrSuperAdminExists is returned by BootstrapAdmin when an active ADMIN_SUPER already exists:
// from then on admins are invited from the console, never from the command line (12 §3.3).
var ErrSuperAdminExists = errors.New("an active ADMIN_SUPER already exists; invite admins from the admin console")

// BootstrapResult is the first super admin and their one-time setup link token.
type BootstrapResult struct {
	UserID    uuid.UUID
	Email     string
	Token     string
	ExpiresAt time.Time
}

// BootstrapAdmin creates the first ADMIN_SUPER with no password and a 24-hour single-use setup
// link, or re-arms a STAFF account with that email when every super admin is gone (for example
// all disabled for inactivity). It refuses while any active ADMIN_SUPER exists.
func BootstrapAdmin(ctx context.Context, pool *pgxpool.Pool, email, fullName string, now time.Time) (BootstrapResult, error) {
	addr, err := mail.ParseAddress(strings.TrimSpace(email))
	if err != nil || addr.Name != "" {
		return BootstrapResult{}, errors.New("--email must be a plain email address")
	}
	email = normaliseEmail(addr.Address)
	fullName = strings.TrimSpace(fullName)
	if fullName == "" || len([]rune(fullName)) > 100 {
		return BootstrapResult{}, errors.New("--name is required (at most 100 characters)")
	}
	token := "aset_" + auth.RandomToken(32)
	expires := now.Add(adminSetupTTL)
	userID, err := db.InTx(ctx, pool, func(tx pgx.Tx) (uuid.UUID, error) {
		// Serialise concurrent bootstraps so two runs cannot both pass the check.
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('rovo.admin_bootstrap'))`); err != nil {
			return uuid.Nil, err
		}
		var exists bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM user_roles r JOIN users u ON u.id = r.user_id
			WHERE r.role = 'ADMIN_SUPER' AND r.revoked_at IS NULL AND u.kind = 'STAFF' AND u.status = 'ACTIVE')`).Scan(&exists); err != nil {
			return uuid.Nil, err
		}
		if exists {
			return uuid.Nil, ErrSuperAdminExists
		}
		var id uuid.UUID
		err := tx.QueryRow(ctx, `SELECT id FROM users WHERE kind = 'STAFF' AND email = $1 AND status <> 'ANONYMIZED'`, email).Scan(&id)
		switch {
		case db.IsNoRows(err):
			id = uuid.Must(uuid.NewV7())
			if _, err := tx.Exec(ctx, `INSERT INTO users (id, kind, email, full_name, status, created_at, updated_at)
				VALUES ($1, 'STAFF', $2, $3, 'ACTIVE', $4, $4)`, id, email, fullName, now); err != nil {
				return uuid.Nil, err
			}
		case err != nil:
			return uuid.Nil, err
		default:
			if _, err := tx.Exec(ctx, `UPDATE users SET status = 'ACTIVE', status_reason = NULL, full_name = $2,
				last_active_at = NULL WHERE id = $1`, id, fullName); err != nil {
				return uuid.Nil, err
			}
			if _, err := tx.Exec(ctx, `UPDATE sessions SET revoked_at = $2, revoke_reason = 'ADMIN_REVOKED'
				WHERE user_id = $1 AND revoked_at IS NULL`, id, now); err != nil {
				return uuid.Nil, err
			}
		}
		if _, err := tx.Exec(ctx, `INSERT INTO user_roles (id, user_id, role, granted_at)
			SELECT $1, $2, 'ADMIN_SUPER', $3
			WHERE NOT EXISTS (SELECT 1 FROM user_roles WHERE user_id = $2 AND role = 'ADMIN_SUPER' AND city_id IS NULL
			                  AND revoked_at IS NULL)`, uuid.Must(uuid.NewV7()), id, now); err != nil {
			return uuid.Nil, err
		}
		// A fresh credential: no password, no authenticator, no recovery codes, until setup.
		if _, err := tx.Exec(ctx, `INSERT INTO admin_credentials (user_id, password_hash, must_change_password,
			  password_changed_at, setup_token_sha256, setup_token_expires_at)
			VALUES ($1, NULL, false, $2, $3, $4)
			ON CONFLICT (user_id) DO UPDATE SET password_hash = NULL, totp_secret_enc = NULL, pii_key_id = NULL,
			  totp_enrolled_at = NULL, totp_last_step = NULL, totp_pending_enc = NULL, totp_pending_key_id = NULL,
			  totp_reenrol_required = false, totp_failed_attempts = 0, failed_attempts = 0, locked_until = NULL,
			  must_change_password = false, setup_token_sha256 = EXCLUDED.setup_token_sha256,
			  setup_token_expires_at = EXCLUDED.setup_token_expires_at`,
			id, now, auth.HashToken(token), expires); err != nil {
			return uuid.Nil, err
		}
		if _, err := tx.Exec(ctx, `UPDATE admin_recovery_codes SET used_at = $2 WHERE user_id = $1 AND used_at IS NULL`, id, now); err != nil {
			return uuid.Nil, err
		}
		_, err = tx.Exec(ctx, `INSERT INTO audit_logs (id, occurred_at, actor_type, action, resource_type, resource_id, outcome,
			retention_class) VALUES ($1, $2, 'CLI', 'admin.bootstrap', 'admin_user', $3, 'SUCCESS', 'SECURITY_1Y')`,
			uuid.Must(uuid.NewV7()), now, id)
		return id, err
	})
	if err != nil {
		return BootstrapResult{}, err
	}
	return BootstrapResult{UserID: userID, Email: email, Token: token, ExpiresAt: expires}, nil
}
