-- +goose Up
-- Module: catalog (restaurant_kyc_documents), E04-S02. One upload backs one KYC document only,
-- so the same file cannot be filed twice or moved to another restaurant.

CREATE UNIQUE INDEX ux_restaurant_kyc__file ON restaurant_kyc_documents (file_id);

-- +goose Down
DROP INDEX IF EXISTS ux_restaurant_kyc__file;
