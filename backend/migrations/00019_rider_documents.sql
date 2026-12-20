-- +goose Up
-- Module: dispatch (rider_kyc_documents). One upload backs one rider document only, so the same
-- file cannot be filed twice or moved to another rider.

CREATE UNIQUE INDEX ux_rider_kyc__file ON rider_kyc_documents (file_id);

-- +goose Down
DROP INDEX IF EXISTS ux_rider_kyc__file;
