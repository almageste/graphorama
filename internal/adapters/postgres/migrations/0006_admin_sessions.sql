-- F-30, S-03: sign-in to the administration.
--
-- users.totp_last_step: last TOTP step accepted, to refuse the replay of a code.
-- admin_sessions: sessions, by the SHA-256 digest of their identifier. A session is valid for
--   one account in one portfolio: the foreign key to memberships closes it by itself when the
--   account leaves the portfolio or disappears.
-- login_failures: recent sign-in failures (by email address and by IP address), erased after
--   one day. In the database rather than in memory: the limit holds with several instances of
--   the container and after a scale to zero.

ALTER TABLE users ADD COLUMN totp_last_step bigint NOT NULL DEFAULT 0;

CREATE TYPE admin_session_state AS ENUM ('totp', 'active');

CREATE TABLE admin_sessions (
    id_hash      text PRIMARY KEY,
    portfolio_id uuid NOT NULL,
    user_id      uuid NOT NULL,
    csrf_token   text NOT NULL,
    state        admin_session_state NOT NULL,
    created_at   timestamptz NOT NULL,
    last_seen_at timestamptz NOT NULL,
    expires_at   timestamptz NOT NULL,
    FOREIGN KEY (portfolio_id, user_id) REFERENCES memberships (portfolio_id, user_id) ON DELETE CASCADE
);
CREATE INDEX admin_sessions_user_idx ON admin_sessions (user_id);
CREATE INDEX admin_sessions_expires_idx ON admin_sessions (expires_at);

CREATE TABLE login_failures (
    id           bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    portfolio_id uuid NOT NULL REFERENCES portfolios ON DELETE CASCADE,
    key          text NOT NULL,
    at           timestamptz NOT NULL
);
CREATE INDEX login_failures_key_idx ON login_failures (portfolio_id, key, at);
CREATE INDEX login_failures_at_idx ON login_failures (at);
