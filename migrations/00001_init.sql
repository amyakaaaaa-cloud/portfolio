-- Baseline: tables arrive with the tickets that need them. Migrations only add, never drop.
-- +goose Up
SELECT 1;

-- +goose Down
SELECT 1;
