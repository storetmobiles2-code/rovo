-- +goose Up
-- Module: identity, notifications (doc 34 §1). Login codes and order alerts go by WhatsApp at
-- launch. Login codes record their channel; order alerts are kept per message so ops can see what
-- went out and what failed.

ALTER TABLE otp_challenges DROP CONSTRAINT otp_challenges_channel_check;
ALTER TABLE otp_challenges ADD CONSTRAINT otp_challenges_channel_check CHECK (channel IN ('SMS','WHATSAPP'));

CREATE TABLE outbound_messages (
  id                   uuid PRIMARY KEY,
  channel              text NOT NULL DEFAULT 'WHATSAPP' CHECK (channel IN ('WHATSAPP')),
  recipient_type       text NOT NULL CHECK (recipient_type IN ('CUSTOMER','RESTAURANT')),
  to_e164              text NOT NULL CHECK (to_e164 ~ '^\+[1-9][0-9]{7,14}$'),
  template             text NOT NULL,
  lang                 text NOT NULL,
  params               jsonb NOT NULL DEFAULT '[]',
  order_id             uuid NOT NULL,
  event_id             uuid NOT NULL,
  status               text NOT NULL DEFAULT 'QUEUED' CHECK (status IN ('QUEUED','SENT','FAILED')),
  attempts             smallint NOT NULL DEFAULT 0,
  provider_message_id  text,
  last_error           text CHECK (char_length(last_error) <= 500),
  created_at           timestamptz NOT NULL DEFAULT now(),
  sent_at              timestamptz,
  CONSTRAINT ux_outbound_messages__event_recipient UNIQUE (event_id, recipient_type)
);
CREATE INDEX ix_outbound_messages__order ON outbound_messages (order_id, created_at);
CREATE INDEX ix_outbound_messages__failed ON outbound_messages (created_at) WHERE status = 'FAILED';

-- +goose Down
DROP TABLE IF EXISTS outbound_messages;
UPDATE otp_challenges SET channel = 'SMS' WHERE channel = 'WHATSAPP';
ALTER TABLE otp_challenges DROP CONSTRAINT otp_challenges_channel_check;
ALTER TABLE otp_challenges ADD CONSTRAINT otp_challenges_channel_check CHECK (channel IN ('SMS'));
