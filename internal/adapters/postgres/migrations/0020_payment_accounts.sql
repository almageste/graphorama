-- F-47: one payment account per portfolio. Both secrets are encrypted by the application
-- (SECRETS_KEY). A replaced account stays, without its key, to accept its last notifications.
CREATE TABLE payment_accounts (
    id             uuid PRIMARY KEY,
    portfolio_id   uuid NOT NULL REFERENCES portfolios ON DELETE CASCADE,
    provider       text NOT NULL,
    secret_key     text NOT NULL,
    webhook_secret text NOT NULL,
    endpoint_ref   text NOT NULL,
    key_hint       text NOT NULL,
    test_mode      boolean NOT NULL,
    created_at     timestamptz NOT NULL,
    retired_at     timestamptz
);
CREATE UNIQUE INDEX payment_accounts_active_key ON payment_accounts (portfolio_id) WHERE retired_at IS NULL;
CREATE INDEX payment_accounts_portfolio_idx ON payment_accounts (portfolio_id);

-- S-06, F-51: a payment reference is only unique within a portfolio. Otherwise the account of one
-- portfolio could take a reference and block the order of another.
ALTER TABLE orders DROP CONSTRAINT orders_payment_provider_payment_ref_key;
ALTER TABLE orders ADD CONSTRAINT orders_portfolio_payment_key UNIQUE (portfolio_id, payment_provider, payment_ref);
