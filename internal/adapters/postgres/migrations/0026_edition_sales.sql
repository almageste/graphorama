-- F-72: an open payment page holds a print of a limited edition until it expires. Another payment
-- page of the same buyer takes its place.
CREATE TABLE edition_reservations (
    portfolio_id uuid NOT NULL,
    edition_id   uuid NOT NULL,
    id           uuid NOT NULL,
    buyer        text NOT NULL,
    test         boolean NOT NULL,
    expires_at   timestamptz NOT NULL,
    PRIMARY KEY (edition_id, id),
    FOREIGN KEY (edition_id, portfolio_id) REFERENCES editions (id, portfolio_id) ON DELETE CASCADE
);

-- The number sold with an item. Without a number, the edition was sold out when a very late payment
-- was confirmed: the item is to be refunded.
ALTER TABLE order_items
    ADD COLUMN edition_id     uuid,
    ADD COLUMN edition_number integer CHECK (edition_number > 0),
    ADD COLUMN edition_size   integer CHECK (edition_size > 0),
    ADD CHECK ((edition_id IS NULL) = (edition_size IS NULL)),
    ADD CHECK (edition_number IS NULL OR edition_id IS NOT NULL),
    ADD FOREIGN KEY (edition_id, portfolio_id) REFERENCES editions (id, portfolio_id) ON DELETE RESTRICT;
