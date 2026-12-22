-- Content: each Translation (entry × language) keeps every version and points at the published one.
-- +goose Up
CREATE TABLE translations (
    entry             text NOT NULL, -- 'hero' for now
    lang              text NOT NULL CHECK (lang IN ('ru', 'en', 'uz')),
    published_version bigint,        -- NULL: not on the site
    PRIMARY KEY (entry, lang)
);

CREATE TABLE versions (
    id         bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY, -- the newest version of a Translation is its draft
    entry      text NOT NULL,
    lang       text NOT NULL,
    fields     jsonb NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (entry, lang) REFERENCES translations
);

ALTER TABLE translations ADD FOREIGN KEY (published_version) REFERENCES versions;

-- +goose Down
SELECT 1;
