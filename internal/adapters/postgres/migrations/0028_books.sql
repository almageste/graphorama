-- F-44: photo books. The product carries the price and the lab; it belongs to one book only. The PDF is
-- private (S-01). NO ACTION on the product and not RESTRICT: deleting a portfolio removes both in the
-- same statement.
CREATE TABLE books (
    id             uuid PRIMARY KEY,
    portfolio_id   uuid NOT NULL REFERENCES portfolios ON DELETE CASCADE,
    product_id     uuid NOT NULL,
    slug           text NOT NULL,
    title          text NOT NULL,
    description_md text NOT NULL,
    published      boolean NOT NULL,
    pictures       jsonb NOT NULL,
    file_key       text,
    file_name      text NOT NULL,
    file_bytes     bigint NOT NULL,
    file_pages     integer NOT NULL,
    created_at     timestamptz NOT NULL,
    updated_at     timestamptz NOT NULL,
    UNIQUE (id, portfolio_id),
    CONSTRAINT books_slug_key UNIQUE (portfolio_id, slug),
    CONSTRAINT books_product_key UNIQUE (portfolio_id, product_id),
    FOREIGN KEY (product_id, portfolio_id) REFERENCES products (id, portfolio_id)
);
CREATE UNIQUE INDEX books_file_key ON books (portfolio_id, file_key) WHERE file_key IS NOT NULL;
