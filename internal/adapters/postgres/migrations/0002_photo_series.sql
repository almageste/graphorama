-- F-10: a photo can belong to several series, with its own position in each.
-- The column photos.series_id becomes the join table photo_series; photos.position remains
-- the position of the photo outside any series. Existing links are kept with their position.

CREATE TABLE photo_series (
    portfolio_id uuid NOT NULL REFERENCES portfolios ON DELETE CASCADE,
    photo_id     uuid NOT NULL,
    series_id    uuid NOT NULL,
    position     integer NOT NULL DEFAULT 0,
    PRIMARY KEY (photo_id, series_id),
    FOREIGN KEY (photo_id, portfolio_id) REFERENCES photos (id, portfolio_id) ON DELETE CASCADE,
    FOREIGN KEY (series_id, portfolio_id) REFERENCES series (id, portfolio_id) ON DELETE CASCADE
);
CREATE INDEX photo_series_series_idx ON photo_series (portfolio_id, series_id, position);

INSERT INTO photo_series (portfolio_id, photo_id, series_id, position)
SELECT portfolio_id, id, series_id, position FROM photos WHERE series_id IS NOT NULL;

ALTER TABLE photos DROP COLUMN series_id;
