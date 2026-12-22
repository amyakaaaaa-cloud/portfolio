-- Owner login: one account, sessions and failed attempts for the pause.
-- +goose Up
CREATE TABLE owner (
    id            int PRIMARY KEY CHECK (id = 1),
    login         text NOT NULL,
    salt          bytea NOT NULL,
    password_hash bytea NOT NULL -- PBKDF2-SHA256, 600 000 iterations
);

CREATE TABLE sessions (
    token_hash   bytea PRIMARY KEY, -- SHA-256 of the cookie value, so a database leak opens no session
    csrf         text NOT NULL,
    created_at   timestamptz NOT NULL,
    last_seen_at timestamptz NOT NULL
);

CREATE TABLE login_failures (
    at timestamptz NOT NULL
);

-- +goose Down
DROP TABLE login_failures;
DROP TABLE sessions;
DROP TABLE owner;
