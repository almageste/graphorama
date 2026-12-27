-- F-74: author of a limited print when it was sold. It is printed for them, even if the photo changes
-- author later: the same print must never be ordered twice.
ALTER TABLE order_items ADD COLUMN artist_id uuid,
    ADD FOREIGN KEY (artist_id, portfolio_id) REFERENCES artists (id, portfolio_id);

-- One order at the lab per recipient: an author, or the buyer when artist_id is NULL.
ALTER TABLE print_jobs ADD COLUMN artist_id uuid,
    ADD FOREIGN KEY (artist_id, portfolio_id) REFERENCES artists (id, portfolio_id),
    DROP CONSTRAINT print_jobs_pkey;
CREATE UNIQUE INDEX print_jobs_recipient_key ON print_jobs (portfolio_id, order_id, provider, coalesce(artist_id::text, ''));
