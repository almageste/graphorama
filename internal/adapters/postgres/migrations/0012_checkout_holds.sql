-- F-41: open payment. A payment page stays open until it expires: as long as it can be paid,
-- the photo and the product cannot be deleted (otherwise the payment would be collected with no
-- possible order). An expired hold no longer counts.
CREATE TABLE checkout_holds (
    portfolio_id uuid NOT NULL REFERENCES portfolios ON DELETE CASCADE,
    photo_id     uuid NOT NULL,
    product_id   uuid NOT NULL,
    expires_at   timestamptz NOT NULL,
    PRIMARY KEY (portfolio_id, photo_id, product_id),
    FOREIGN KEY (photo_id, portfolio_id) REFERENCES photos (id, portfolio_id) ON DELETE RESTRICT,
    FOREIGN KEY (product_id, portfolio_id) REFERENCES products (id, portfolio_id) ON DELETE RESTRICT
);
