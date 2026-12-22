-- +goose Up
CREATE SCHEMA IF NOT EXISTS notifier;

-- +goose Down
DROP SCHEMA IF EXISTS notifier CASCADE;
