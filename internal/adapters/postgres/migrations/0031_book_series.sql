-- F-79: the book of a series. Deleting the series keeps the book, without the link.
ALTER TABLE books
    ADD COLUMN series_id uuid,
    ADD CONSTRAINT books_series_fkey FOREIGN KEY (series_id, portfolio_id) REFERENCES series (id, portfolio_id)
        ON DELETE SET NULL (series_id);
CREATE INDEX books_series ON books (portfolio_id, series_id) WHERE series_id IS NOT NULL;
