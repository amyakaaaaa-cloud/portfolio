-- The AI agent's key: one key, set by a command on the server.
-- +goose Up
CREATE TABLE agent_key (
    id       int PRIMARY KEY CHECK (id = 1),
    key_hash bytea NOT NULL -- SHA-256 of the random key, so a database leak gives no access
);

-- +goose Down
SELECT 1;
