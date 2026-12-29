-- F-80: shipping costs, by group of products. The numbers 0028, 0029 and 0031 belong to the books (J7).
CREATE TABLE shipping_groups (
    id               uuid PRIMARY KEY,
    portfolio_id     uuid NOT NULL REFERENCES portfolios ON DELETE CASCADE,
    name             text NOT NULL,
    first_cents      integer NOT NULL CHECK (first_cents >= 0),
    extra_cents      integer NOT NULL CHECK (extra_cents >= 0),
    -- From this value of the products of the group, the shipping costs from_price_cents; 0: never.
    from_cents       integer NOT NULL CHECK (from_cents >= 0),
    from_price_cents integer NOT NULL CHECK (from_price_cents >= 0),
    UNIQUE (id, portfolio_id)
);
CREATE INDEX shipping_groups_portfolio_idx ON shipping_groups (portfolio_id);

-- NO ACTION and not RESTRICT: deleting a portfolio removes its products and its groups together.
ALTER TABLE products ADD COLUMN shipping_group_id uuid,
    ADD COLUMN shipping_first_cents integer CHECK (shipping_first_cents >= 0),
    ADD COLUMN shipping_extra_cents integer CHECK (shipping_extra_cents >= 0),
    ADD CONSTRAINT products_own_shipping CHECK ((shipping_first_cents IS NULL) = (shipping_extra_cents IS NULL)),
    ADD CONSTRAINT products_shipping_group_fkey FOREIGN KEY (shipping_group_id, portfolio_id) REFERENCES shipping_groups (id, portfolio_id);
CREATE INDEX products_shipping_group_idx ON products (portfolio_id, shipping_group_id);

-- What the buyer paid for shipping, included in amount_cents.
ALTER TABLE orders ADD COLUMN shipping_cents integer NOT NULL DEFAULT 0 CHECK (shipping_cents >= 0);
