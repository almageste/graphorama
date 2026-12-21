-- Q-03, F-40: an order contains several items (cart). Each item keeps the title of the photo
-- and the label of the product at the time of purchase, and its unit price.
ALTER TABLE orders ADD CONSTRAINT orders_id_portfolio_id_key UNIQUE (id, portfolio_id);

CREATE TABLE order_items (
    portfolio_id      uuid NOT NULL,
    order_id          uuid NOT NULL,
    position          integer NOT NULL CHECK (position >= 0),
    photo_id          uuid NOT NULL,
    product_id        uuid NOT NULL,
    quantity          integer NOT NULL CHECK (quantity > 0),
    unit_amount_cents integer NOT NULL CHECK (unit_amount_cents >= 0),
    photo_title       text NOT NULL,
    product_label     text NOT NULL,
    PRIMARY KEY (order_id, position),
    FOREIGN KEY (order_id, portfolio_id) REFERENCES orders (id, portfolio_id) ON DELETE CASCADE,
    -- An ordered photo or product stays (history): hide it or take it off sale.
    FOREIGN KEY (photo_id, portfolio_id) REFERENCES photos (id, portfolio_id) ON DELETE RESTRICT,
    FOREIGN KEY (product_id, portfolio_id) REFERENCES products (id, portfolio_id) ON DELETE RESTRICT
);
CREATE INDEX order_items_photo_idx ON order_items (portfolio_id, photo_id);
CREATE INDEX order_items_product_idx ON order_items (portfolio_id, product_id);

-- Existing orders: one item each.
INSERT INTO order_items (portfolio_id, order_id, position, photo_id, product_id, quantity, unit_amount_cents, photo_title, product_label)
SELECT o.portfolio_id, o.id, 0, o.photo_id, o.product_id, o.quantity, o.amount_cents / o.quantity, ph.title, pr.label
FROM orders o
JOIN photos ph ON ph.id = o.photo_id AND ph.portfolio_id = o.portfolio_id
JOIN products pr ON pr.id = o.product_id AND pr.portfolio_id = o.portfolio_id;

ALTER TABLE orders DROP COLUMN photo_id, DROP COLUMN product_id, DROP COLUMN quantity;
