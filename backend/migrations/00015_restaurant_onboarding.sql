-- +goose Up
-- Restaurant onboarding (E04-S01, E04-S03, doc 05 §2): the signed partner agreement, when the
-- application was submitted, and the reviewer's note when ops ask for changes or reject.

ALTER TABLE restaurants
  ADD COLUMN agreement_version      text CHECK (char_length(agreement_version) BETWEEN 1 AND 40),
  ADD COLUMN agreement_accepted_at  timestamptz,
  ADD COLUMN agreement_accepted_by  uuid REFERENCES users(id),
  ADD COLUMN submitted_at           timestamptz,
  ADD COLUMN review_note            text CHECK (char_length(review_note) <= 500),
  ADD COLUMN created_by             uuid REFERENCES users(id);

-- A submitted application carries the agreement the applicant signed.
ALTER TABLE restaurants ADD CONSTRAINT ck_restaurants__submitted_agreement CHECK (
  submitted_at IS NULL OR (agreement_version IS NOT NULL AND agreement_accepted_at IS NOT NULL));

-- The ops review queue reads applications by status, oldest submission first.
CREATE INDEX ix_restaurants__review_queue ON restaurants (status, submitted_at)
  WHERE status IN ('SUBMITTED','CHANGES_REQUESTED');

-- +goose Down
DROP INDEX IF EXISTS ix_restaurants__review_queue;
ALTER TABLE restaurants DROP CONSTRAINT IF EXISTS ck_restaurants__submitted_agreement;
ALTER TABLE restaurants
  DROP COLUMN IF EXISTS created_by,
  DROP COLUMN IF EXISTS review_note,
  DROP COLUMN IF EXISTS submitted_at,
  DROP COLUMN IF EXISTS agreement_accepted_by,
  DROP COLUMN IF EXISTS agreement_accepted_at,
  DROP COLUMN IF EXISTS agreement_version;
