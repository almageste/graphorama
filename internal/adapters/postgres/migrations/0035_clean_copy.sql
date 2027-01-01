-- F-93: private copy of each photo without a watermark, from which the web files can be made again.
-- Empty for the photos sent before. As for the other files (migration 0005), one file, one photo.
ALTER TABLE photos ADD COLUMN clean_key text;
CREATE UNIQUE INDEX photos_clean_key_key ON photos (portfolio_id, clean_key) WHERE clean_key IS NOT NULL;
