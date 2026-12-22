-- When the page of a Translation last changed on the site, for lastmod in the sitemap.
-- +goose Up
ALTER TABLE translations ADD COLUMN changed_at timestamptz; -- set by every publish
UPDATE translations t SET changed_at = v.created_at FROM versions v WHERE v.id = t.published_version;

-- +goose Down
SELECT 1;
