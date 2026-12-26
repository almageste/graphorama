-- S-04: a token created in the admin belongs to the account that created it, and stops working with its
-- access. NULL: token created on the server, or before this migration.
ALTER TABLE api_tokens
    ADD COLUMN user_id uuid REFERENCES users (id) ON DELETE CASCADE;
CREATE INDEX api_tokens_user_idx ON api_tokens (user_id);
