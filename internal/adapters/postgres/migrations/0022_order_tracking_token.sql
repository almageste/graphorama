-- F-46: unguessable identifier of the page where the buyer follows their order. The database draws it
-- (244 random bits), for the existing orders too.
ALTER TABLE orders ADD COLUMN tracking_token text NOT NULL
    DEFAULT replace(gen_random_uuid()::text || gen_random_uuid()::text, '-', '');
CREATE UNIQUE INDEX orders_tracking_token_key ON orders (portfolio_id, tracking_token);
