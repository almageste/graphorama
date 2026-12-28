-- F-76: artists of a portfolio. The address receives the prints to sign, it is never public.
CREATE TABLE artists (
    id           uuid PRIMARY KEY,
    portfolio_id uuid NOT NULL REFERENCES portfolios ON DELETE CASCADE,
    name         text NOT NULL,
    address      jsonb NOT NULL,
    is_default   boolean NOT NULL,
    UNIQUE (id, portfolio_id)
);
CREATE UNIQUE INDEX artists_default_key ON artists (portfolio_id) WHERE is_default;

-- Author of a photo; NULL: the default artist of the portfolio, if there is one. NO ACTION and not
-- RESTRICT: deleting a portfolio removes its photos and its artists in the same statement.
ALTER TABLE photos ADD COLUMN artist_id uuid,
    ADD CONSTRAINT photos_artist_fkey FOREIGN KEY (artist_id, portfolio_id) REFERENCES artists (id, portfolio_id);
CREATE INDEX photos_artist_idx ON photos (portfolio_id, artist_id);
