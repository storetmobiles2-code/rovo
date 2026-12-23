-- +goose Up
-- Module: dispatch (deliveries). What the rider wrote with an undeliverable request (doc 13 D-11)
-- and what ops answered when they asked for another try (D-11r). The rider's app shows the answer.
-- Nullable columns only, so the previous release keeps running against this schema.

ALTER TABLE deliveries
  ADD COLUMN undeliverable_note       text CHECK (char_length(undeliverable_note) <= 500),
  ADD COLUMN undeliverable_reply      text CHECK (char_length(undeliverable_reply) <= 500),
  ADD COLUMN undeliverable_replied_at timestamptz;

-- +goose Down
ALTER TABLE deliveries
  DROP COLUMN IF EXISTS undeliverable_note,
  DROP COLUMN IF EXISTS undeliverable_reply,
  DROP COLUMN IF EXISTS undeliverable_replied_at;
