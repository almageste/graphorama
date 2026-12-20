-- Optional expiry and last use of the API tokens (S-04, B10 of the J2 audit).
ALTER TABLE api_tokens
    ADD COLUMN expires_at   timestamptz,
    ADD COLUMN last_used_at timestamptz;
