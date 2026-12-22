-- The version taken off the site: it is not a draft, unlike one saved after it.
-- +goose Up
ALTER TABLE translations ADD COLUMN withdrawn_version bigint REFERENCES versions; -- set by every unpublish
-- Texts taken off before this migration stay drafts, as they were: which version was on the site is not known.

-- +goose Down
SELECT 1;
