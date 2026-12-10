-- +goose Up
-- Admin authentication (E02-S07, doc 12 §3): setup-link onboarding, TOTP enrolment and
-- re-enrolment, the password-step MFA challenge, per-email login throttling and the admin
-- session cap.

-- A bootstrapped or invited admin has no password until they open their setup link.
ALTER TABLE admin_credentials ALTER COLUMN password_hash DROP NOT NULL;

ALTER TABLE admin_credentials
  ADD COLUMN totp_failed_attempts  int NOT NULL DEFAULT 0,
  -- A TOTP secret shown to the admin but not yet confirmed with a code (setup or re-enrolment).
  ADD COLUMN totp_pending_enc      bytea,
  ADD COLUMN totp_pending_key_id   text,
  -- Set after a recovery code is used: the admin must enrol a new authenticator (12 §3.2).
  ADD COLUMN totp_reenrol_required boolean NOT NULL DEFAULT false,
  ADD CONSTRAINT ck_admin_credentials__totp_pending CHECK ((totp_pending_enc IS NULL) = (totp_pending_key_id IS NULL));

-- Step 1 → step 2 of admin login: an opaque token proving the password was correct.
CREATE TABLE admin_mfa_challenges (
  id            uuid PRIMARY KEY,
  user_id       uuid NOT NULL REFERENCES users(id),
  token_sha256  bytea NOT NULL UNIQUE,
  expires_at    timestamptz NOT NULL,
  used_at       timestamptz,
  created_ip    inet,
  created_at    timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX ix_admin_mfa_challenges__user ON admin_mfa_challenges (user_id) WHERE used_at IS NULL;

-- Password-failure throttle keyed by an HMAC of the submitted email, so unknown and known
-- emails are throttled identically and the lock state reveals nothing (12 §3.1).
CREATE TABLE admin_login_throttle (
  email_hmac         bytea PRIMARY KEY,
  failures           int NOT NULL DEFAULT 0,
  window_started_at  timestamptz NOT NULL,
  last_failed_at     timestamptz NOT NULL,
  locked_until       timestamptz
);

ALTER TABLE sessions DROP CONSTRAINT sessions_revoke_reason_check;
ALTER TABLE sessions ADD CONSTRAINT sessions_revoke_reason_check CHECK (revoke_reason IN (
  'LOGOUT','LOGOUT_OTHERS','REFRESH_REUSE','ADMIN_REVOKED','USER_BLOCKED','PHONE_CHANGED','PASSWORD_CHANGED',
  'GLOBAL_NOT_BEFORE','DEVICE_REVOKED','SESSION_LIMIT','INACTIVITY'));

-- +goose Down
UPDATE sessions SET revoke_reason = 'ADMIN_REVOKED' WHERE revoke_reason IN ('SESSION_LIMIT','INACTIVITY');
ALTER TABLE sessions DROP CONSTRAINT sessions_revoke_reason_check;
ALTER TABLE sessions ADD CONSTRAINT sessions_revoke_reason_check CHECK (revoke_reason IN (
  'LOGOUT','LOGOUT_OTHERS','REFRESH_REUSE','ADMIN_REVOKED','USER_BLOCKED','PHONE_CHANGED','PASSWORD_CHANGED',
  'GLOBAL_NOT_BEFORE','DEVICE_REVOKED'));
DROP TABLE IF EXISTS admin_login_throttle;
DROP TABLE IF EXISTS admin_mfa_challenges;
ALTER TABLE admin_credentials
  DROP CONSTRAINT ck_admin_credentials__totp_pending,
  DROP COLUMN totp_reenrol_required,
  DROP COLUMN totp_pending_key_id,
  DROP COLUMN totp_pending_enc,
  DROP COLUMN totp_failed_attempts;
-- Admins who never finished setup get an unusable hash ('!' never verifies) and a new link later.
UPDATE admin_credentials SET password_hash = '!' WHERE password_hash IS NULL;
ALTER TABLE admin_credentials ALTER COLUMN password_hash SET NOT NULL;
