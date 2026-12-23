-- +goose Up
-- Account deletion (CUS-AUTH-007, doc 10 §13.1). Every change widens what is allowed, so the
-- previous app version keeps working while this rolls out.

-- A fresh code confirms the deletion (purpose ACCOUNT_DELETION).
ALTER TABLE otp_challenges DROP CONSTRAINT otp_challenges_purpose_check;
ALTER TABLE otp_challenges ADD CONSTRAINT otp_challenges_purpose_check CHECK (purpose IN
  ('LOGIN','PHONE_CHANGE_OLD','PHONE_CHANGE_NEW','STEP_UP','PARTNER_AGREEMENT','ACCOUNT_DELETION'));

-- The owner's contact number is removed from an outlet that leaves with its owner. Every other
-- outlet still needs one.
ALTER TABLE restaurants ALTER COLUMN phone_e164 DROP NOT NULL;
ALTER TABLE restaurants ADD CONSTRAINT ck_restaurants__phone CHECK (phone_e164 IS NOT NULL OR status = 'OFFBOARDED');

-- The hourly catch-up job looks for requests whose files are not deleted yet.
CREATE INDEX ix_erasure_requests__executing ON erasure_requests (created_at) WHERE status = 'EXECUTING';

-- Nothing new may be written for a person whose account is deleted. A request that was already
-- running when the account went (an order being placed, a file being uploaded) waits for the
-- users row here and is then refused. TG_ARGV[0] is the column that holds the user id.
-- +goose StatementBegin
CREATE FUNCTION refuse_erased_user() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
  uid        uuid;
  uid_status text;
BEGIN
  EXECUTE format('SELECT ($1).%I', TG_ARGV[0]) INTO uid USING NEW;
  IF uid IS NULL THEN
    RETURN NEW;
  END IF;
  SELECT status INTO uid_status FROM users WHERE id = uid FOR KEY SHARE;
  IF uid_status = 'ANONYMIZED' THEN
    RAISE EXCEPTION 'user % is erased', uid
      USING ERRCODE = 'check_violation', CONSTRAINT = 'ck_users__not_erased', TABLE = TG_TABLE_NAME;
  END IF;
  RETURN NEW;
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER trg_orders__user_not_erased BEFORE INSERT ON orders
  FOR EACH ROW EXECUTE FUNCTION refuse_erased_user('customer_id');
CREATE TRIGGER trg_quotes__user_not_erased BEFORE INSERT ON quotes
  FOR EACH ROW EXECUTE FUNCTION refuse_erased_user('user_id');
CREATE TRIGGER trg_customer_addresses__user_not_erased BEFORE INSERT ON customer_addresses
  FOR EACH ROW EXECUTE FUNCTION refuse_erased_user('user_id');
CREATE TRIGGER trg_customer_profiles__user_not_erased BEFORE INSERT ON customer_profiles
  FOR EACH ROW EXECUTE FUNCTION refuse_erased_user('user_id');
CREATE TRIGGER trg_waitlist__user_not_erased BEFORE INSERT ON waitlist
  FOR EACH ROW EXECUTE FUNCTION refuse_erased_user('user_id');
CREATE TRIGGER trg_sessions__user_not_erased BEFORE INSERT ON sessions
  FOR EACH ROW EXECUTE FUNCTION refuse_erased_user('user_id');
CREATE TRIGGER trg_user_roles__user_not_erased BEFORE INSERT ON user_roles
  FOR EACH ROW EXECUTE FUNCTION refuse_erased_user('user_id');
CREATE TRIGGER trg_restaurant_users__user_not_erased BEFORE INSERT ON restaurant_users
  FOR EACH ROW EXECUTE FUNCTION refuse_erased_user('user_id');
CREATE TRIGGER trg_riders__user_not_erased BEFORE INSERT ON riders
  FOR EACH ROW EXECUTE FUNCTION refuse_erased_user('user_id');
CREATE TRIGGER trg_push_subscriptions__user_not_erased BEFORE INSERT ON push_subscriptions
  FOR EACH ROW EXECUTE FUNCTION refuse_erased_user('user_id');
CREATE TRIGGER trg_file_objects__user_not_erased BEFORE INSERT ON file_objects
  FOR EACH ROW EXECUTE FUNCTION refuse_erased_user('owner_user_id');
CREATE TRIGGER trg_file_objects__ready_not_erased BEFORE UPDATE OF status ON file_objects
  FOR EACH ROW WHEN (NEW.status = 'READY' AND OLD.status <> 'READY')
  EXECUTE FUNCTION refuse_erased_user('owner_user_id');

-- +goose Down
DROP TRIGGER IF EXISTS trg_file_objects__ready_not_erased ON file_objects;
DROP TRIGGER IF EXISTS trg_file_objects__user_not_erased ON file_objects;
DROP TRIGGER IF EXISTS trg_push_subscriptions__user_not_erased ON push_subscriptions;
DROP TRIGGER IF EXISTS trg_riders__user_not_erased ON riders;
DROP TRIGGER IF EXISTS trg_restaurant_users__user_not_erased ON restaurant_users;
DROP TRIGGER IF EXISTS trg_user_roles__user_not_erased ON user_roles;
DROP TRIGGER IF EXISTS trg_sessions__user_not_erased ON sessions;
DROP TRIGGER IF EXISTS trg_waitlist__user_not_erased ON waitlist;
DROP TRIGGER IF EXISTS trg_customer_profiles__user_not_erased ON customer_profiles;
DROP TRIGGER IF EXISTS trg_customer_addresses__user_not_erased ON customer_addresses;
DROP TRIGGER IF EXISTS trg_quotes__user_not_erased ON quotes;
DROP TRIGGER IF EXISTS trg_orders__user_not_erased ON orders;
DROP FUNCTION IF EXISTS refuse_erased_user();
DROP INDEX IF EXISTS ix_erasure_requests__executing;
ALTER TABLE restaurants DROP CONSTRAINT IF EXISTS ck_restaurants__phone;
-- Outlets that left with their owner get a number nobody can hold (E.164 has no country code 999).
UPDATE restaurants SET phone_e164 = '+99900000000' WHERE phone_e164 IS NULL;
ALTER TABLE restaurants ALTER COLUMN phone_e164 SET NOT NULL;
DELETE FROM otp_challenges WHERE purpose = 'ACCOUNT_DELETION';
ALTER TABLE otp_challenges DROP CONSTRAINT otp_challenges_purpose_check;
ALTER TABLE otp_challenges ADD CONSTRAINT otp_challenges_purpose_check CHECK (purpose IN
  ('LOGIN','PHONE_CHANGE_OLD','PHONE_CHANGE_NEW','STEP_UP','PARTNER_AGREEMENT'));
