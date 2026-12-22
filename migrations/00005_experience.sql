-- Experience: one list of records; their texts are Translations of entry 'exp/<id>'.
-- +goose Up
CREATE TABLE experience (
    id       bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    position bigint NOT NULL, -- manual order, smaller first
    in_path  boolean NOT NULL DEFAULT false -- false: only in the Résumé PDF
);

-- +goose Down
SELECT 1;
