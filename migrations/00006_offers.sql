-- The «Открыт к предложениям» badge: one flag for the whole site, in every language.
-- +goose Up
CREATE TABLE site_flags (
    id             int PRIMARY KEY CHECK (id = 1),
    open_to_offers boolean NOT NULL DEFAULT false
);
INSERT INTO site_flags (id) VALUES (1);

-- +goose Down
SELECT 1;
