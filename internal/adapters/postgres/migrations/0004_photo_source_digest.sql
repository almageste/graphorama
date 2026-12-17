-- F-24: SHA-256 digest of the last source file sent for a photo. It makes it possible to
-- report a change of picture when an identifier of a description file is reused.
ALTER TABLE photos ADD COLUMN source_digest text;
