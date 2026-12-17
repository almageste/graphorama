-- S-01: a file belongs to a single photo. Without this rule, two photos could share a web
-- prefix or a print file: deleting one erased the files of the other, and a photo could sell
-- the print of another.
CREATE UNIQUE INDEX photos_web_key_prefix_key ON photos (portfolio_id, web_key_prefix);
CREATE UNIQUE INDEX photos_print_key_key ON photos (portfolio_id, print_key) WHERE print_key IS NOT NULL;
