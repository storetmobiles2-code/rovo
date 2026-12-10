-- +goose Up
-- OTP abuse defences (E02-S03, doc 12 §2.2): the global SMS budget breaker state and per-phone
-- OTP login locks after too many failed verifies.

-- One row. A periodic job compares the last hour's OTP sends with the trailing-7-day hourly p95:
-- 2× → ALERT, 4× → STRICT (bot challenge for everyone, per-IP hard limits).
CREATE TABLE otp_breaker_state (
  id               smallint PRIMARY KEY DEFAULT 1 CHECK (id = 1),
  mode             text NOT NULL DEFAULT 'NORMAL' CHECK (mode IN ('NORMAL','ALERT','STRICT')),
  baseline_hourly  int NOT NULL DEFAULT 0 CHECK (baseline_hourly >= 0),
  last_hour_sends  int NOT NULL DEFAULT 0 CHECK (last_hour_sends >= 0),
  mode_since       timestamptz NOT NULL DEFAULT now(),
  evaluated_at     timestamptz NOT NULL DEFAULT now()
);
INSERT INTO otp_breaker_state (id) VALUES (1);

-- 10 failed verifies in an hour or 20 in a day lock OTP login for the phone for 1 h, with one
-- SMS notice per 24 h. Keyed by an HMAC of the phone, never the raw number.
CREATE TABLE otp_phone_locks (
  phone_hmac      bytea PRIMARY KEY,
  locked_until    timestamptz NOT NULL,
  notice_sent_at  timestamptz,
  created_at      timestamptz NOT NULL DEFAULT now(),
  updated_at      timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX ix_otp_phone_locks__until ON otp_phone_locks (locked_until);

-- The breaker counts sends per hour; risk checks look up prior sessions for a device.
CREATE INDEX ix_otp_challenges__created ON otp_challenges (created_at);
CREATE INDEX ix_sessions__device ON sessions (device_id, created_at DESC) WHERE device_id IS NOT NULL;

-- +goose Down
DROP INDEX IF EXISTS ix_sessions__device;
DROP INDEX IF EXISTS ix_otp_challenges__created;
DROP TABLE IF EXISTS otp_phone_locks;
DROP TABLE IF EXISTS otp_breaker_state;
