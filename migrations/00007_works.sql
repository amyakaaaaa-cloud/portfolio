-- Cases and Projects: one ordered list; their texts are Translations of entry '<kind>-<id>'.
-- +goose Up
CREATE TABLE works (
    id       bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    kind     text NOT NULL CHECK (kind IN ('case', 'project')),
    slug     text NOT NULL, -- the Latin address, one for every Translation
    position bigint NOT NULL, -- manual order in the Home panel, smaller first
    UNIQUE (kind, slug)
);

-- Old addresses of records that were on the site, answered with a 301 to the current one.
CREATE TABLE work_redirects (
    kind    text NOT NULL,
    slug    text NOT NULL,
    work_id bigint NOT NULL REFERENCES works ON DELETE CASCADE,
    PRIMARY KEY (kind, slug)
);

-- +goose Down
SELECT 1;
