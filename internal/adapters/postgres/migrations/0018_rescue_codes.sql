-- S-03: rescue code of an account whose authenticator app is lost. 6 digits, single use, valid for a
-- short time and for a few tries; only its hash is stored. It replaces the TOTP code once, after the
-- password, and only opens the page that sets up a new app (session state 'enrolling').
ALTER TABLE users
    ADD COLUMN rescue_code_hash text,
    ADD COLUMN rescue_expires_at timestamptz,
    ADD COLUMN rescue_tries integer NOT NULL DEFAULT 0,
    ADD CONSTRAINT users_rescue_code_check CHECK ((rescue_code_hash IS NULL) = (rescue_expires_at IS NULL));

ALTER TYPE admin_session_state ADD VALUE 'enrolling';
