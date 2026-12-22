-- The version taken off the site: it is not a draft, unlike one saved after it.
-- +goose Up
ALTER TABLE translations ADD COLUMN withdrawn_version bigint REFERENCES versions; -- set by every unpublish
UPDATE translations t SET withdrawn_version =
    (SELECT max(id) FROM versions v WHERE v.entry = t.entry AND v.lang = t.lang AND v.created_at <= t.changed_at)
    WHERE published_version IS NULL AND changed_at IS NOT NULL;

-- +goose Down
SELECT 1;
