-- F-43: account of a portfolio at a print provider. Both secrets are encrypted by the application
-- (SECRETS_KEY).
CREATE TABLE print_accounts (
    portfolio_id   uuid NOT NULL REFERENCES portfolios ON DELETE CASCADE,
    provider       text NOT NULL,
    api_key        text NOT NULL,
    webhook_secret text NOT NULL,
    key_hint       text NOT NULL,
    draft          boolean NOT NULL,
    created_at     timestamptz NOT NULL,
    PRIMARY KEY (portfolio_id, provider)
);

-- F-43: what became of an order at a print provider. One row per provider: the items of a cart can
-- be printed in several places. provider_ref is empty until the provider has accepted the order.
CREATE TABLE print_jobs (
    portfolio_id   uuid NOT NULL,
    order_id       uuid NOT NULL,
    provider       text NOT NULL,
    provider_ref   text NOT NULL DEFAULT '',
    state          text NOT NULL DEFAULT 'pending',
    provider_state text NOT NULL DEFAULT '',
    shipments      jsonb NOT NULL DEFAULT '[]',
    problem        text NOT NULL DEFAULT '',
    attempts       integer NOT NULL DEFAULT 1,
    claimed_at     timestamptz,
    updated_at     timestamptz NOT NULL,
    PRIMARY KEY (portfolio_id, order_id, provider),
    FOREIGN KEY (order_id, portfolio_id) REFERENCES orders (id, portfolio_id) ON DELETE CASCADE
);
CREATE UNIQUE INDEX print_jobs_ref_key ON print_jobs (portfolio_id, provider, provider_ref) WHERE provider_ref <> '';
