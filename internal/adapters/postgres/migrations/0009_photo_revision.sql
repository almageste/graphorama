-- F-31: revision of a photo, so that an upload from the CLI does not silently overwrite a
-- change made in the admin (and conversely). Existing photos start level.
ALTER TABLE photos
	ADD COLUMN revision integer NOT NULL DEFAULT 0,
	ADD COLUMN push_revision integer NOT NULL DEFAULT 0;
