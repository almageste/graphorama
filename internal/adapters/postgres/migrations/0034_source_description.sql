-- F-89: digest of the description file at the last push, to notice that it changed since. Empty:
-- there was none.
ALTER TABLE photo_sources ADD COLUMN spec_digest text NOT NULL DEFAULT '';
