-- F-35: order tracking from the administration. A readable number per portfolio and the date
-- of each step (sent to the lab, shipped, cancelled).
ALTER TABLE orders
    ADD COLUMN number         integer,
    ADD COLUMN sent_to_lab_at timestamptz,
    ADD COLUMN shipped_at     timestamptz,
    ADD COLUMN cancelled_at   timestamptz;

-- Orders already present (none before J4 in principle): numbered by date.
UPDATE orders o SET number = n.rn
FROM (SELECT id, row_number() OVER (PARTITION BY portfolio_id ORDER BY created_at, id) AS rn FROM orders) n
WHERE o.id = n.id;

ALTER TABLE orders ALTER COLUMN number SET NOT NULL;
ALTER TABLE orders ADD CONSTRAINT orders_portfolio_number_key UNIQUE (portfolio_id, number);
CREATE INDEX orders_portfolio_created_idx ON orders (portfolio_id, created_at DESC);
