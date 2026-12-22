-- Skills: their names are Translations of entry 'skill-<id>'; each is tied to the Cases and Projects where it was used.
-- +goose Up
CREATE TABLE skills (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY -- also the order on the site
);

CREATE TABLE skill_works (
    skill_id bigint NOT NULL REFERENCES skills ON DELETE CASCADE,
    work_id  bigint NOT NULL REFERENCES works ON DELETE CASCADE,
    PRIMARY KEY (skill_id, work_id)
);

-- +goose Down
SELECT 1;
