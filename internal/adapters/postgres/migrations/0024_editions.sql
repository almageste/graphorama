-- F-70: limited edition of a photo in one size. The other sizes of the photo stay free.
CREATE TABLE editions (
    id           uuid PRIMARY KEY,
    portfolio_id uuid NOT NULL REFERENCES portfolios ON DELETE CASCADE,
    photo_id     uuid NOT NULL,
    product_id   uuid NOT NULL,
    size         integer NOT NULL CHECK (size > 0),
    signed       boolean NOT NULL,
    created_at   timestamptz NOT NULL,
    closed_at    timestamptz,
    UNIQUE (id, portfolio_id),
    UNIQUE (portfolio_id, photo_id, product_id),
    FOREIGN KEY (photo_id, portfolio_id) REFERENCES photos (id, portfolio_id) ON DELETE CASCADE,
    FOREIGN KEY (product_id, portfolio_id) REFERENCES products (id, portfolio_id) ON DELETE CASCADE
);

-- F-73: register of an edition. A line is never erased, so an edition with copies keeps its photo
-- and its product.
CREATE TABLE edition_copies (
    id           uuid PRIMARY KEY,
    portfolio_id uuid NOT NULL,
    edition_id   uuid NOT NULL,
    number       integer NOT NULL CHECK (number > 0),
    proof        boolean NOT NULL,
    status       text NOT NULL CHECK (status IN ('held', 'released', 'destroyed', 'replaced')),
    order_id     uuid,
    test         boolean NOT NULL,
    holder       text NOT NULL,
    note         text NOT NULL,
    assigned_at  timestamptz NOT NULL,
    signed_at    timestamptz,
    ended_at     timestamptz,
    FOREIGN KEY (edition_id, portfolio_id) REFERENCES editions (id, portfolio_id) ON DELETE RESTRICT,
    FOREIGN KEY (order_id, portfolio_id) REFERENCES orders (id, portfolio_id) ON DELETE RESTRICT
);
-- Last safeguard: a number is never given twice. Test sales have their own numbers.
CREATE UNIQUE INDEX edition_copies_number_key ON edition_copies (edition_id, proof, test, number)
    WHERE status IN ('held', 'destroyed');
CREATE INDEX edition_copies_edition_idx ON edition_copies (portfolio_id, edition_id);
CREATE INDEX edition_copies_order_idx ON edition_copies (portfolio_id, order_id);
