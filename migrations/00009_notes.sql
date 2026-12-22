-- Notes: blog posts, newest day first; their texts are Translations of entry 'note-<id>'.
-- +goose Up
CREATE TABLE notes (
    id   bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    slug text NOT NULL UNIQUE, -- the Latin address, one for every Translation
    day  date NOT NULL,
    tags text[] NOT NULL -- Latin, one set for every Translation; each is also the address of its page
);

-- Old addresses of Notes that were on the site, answered with a 301 to the current one.
CREATE TABLE note_redirects (
    slug    text PRIMARY KEY,
    note_id bigint NOT NULL REFERENCES notes ON DELETE CASCADE
);

-- +goose Down
SELECT 1;
