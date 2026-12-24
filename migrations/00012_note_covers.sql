-- Covers of Notes: SVG shapes that passed cleanCover; empty is the default drawing.
-- +goose Up
ALTER TABLE notes
    ADD COLUMN cover text NOT NULL DEFAULT '',
    ADD COLUMN cover_draft text NOT NULL DEFAULT ''; -- drawn by Tony, waits for the owner
UPDATE notes SET cover = '<path pathLength="1" d="M40 176h240"/><rect pathLength="1" class="f" x="54" y="124" width="52" height="52" rx="5"/><rect pathLength="1" class="f" x="112" y="124" width="52" height="52" rx="5"/><rect pathLength="1" class="a" x="112" y="62" width="52" height="52" rx="5"/><path pathLength="1" d="M256 176V96L206 34l-68 12v16M112 62h52M236 176h40"/><circle pathLength="1" class="f" cx="256" cy="96" r="9"/><circle pathLength="1" class="f" cx="206" cy="34" r="9"/>'
WHERE slug = 'notes0001';

-- +goose Down
SELECT 1;
