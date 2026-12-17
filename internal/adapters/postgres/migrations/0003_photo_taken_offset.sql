-- F-04, F-21: the shooting date is displayed in the local time of the place of the shot.
-- taken_at keeps the instant; taken_at_offset keeps the time offset of the camera, in
-- seconds (NULL: camera time without a known time zone, stored as is, as UTC).
ALTER TABLE photos ADD COLUMN taken_at_offset integer
    CHECK (taken_at_offset BETWEEN -64800 AND 64800);
