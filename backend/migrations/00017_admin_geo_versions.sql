-- +goose Up
-- Module: geo (cities, localities), E03-S01. Admin edits use If-Match, so cities and localities
-- carry a row version like zones already do.

ALTER TABLE cities     ADD COLUMN version int NOT NULL DEFAULT 1;
ALTER TABLE localities ADD COLUMN version int NOT NULL DEFAULT 1;

-- +goose Down
ALTER TABLE localities DROP COLUMN IF EXISTS version;
ALTER TABLE cities     DROP COLUMN IF EXISTS version;
