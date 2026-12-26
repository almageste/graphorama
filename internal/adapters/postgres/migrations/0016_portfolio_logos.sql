-- F-67: logos of the portfolios. Small re-encoded pictures (800 × 240 pixels at most), kept in the
-- database: they follow its backups, and the server needs no write access to the web files.
CREATE TABLE portfolio_logos (
    id           uuid PRIMARY KEY,
    portfolio_id uuid NOT NULL REFERENCES portfolios (id) ON DELETE CASCADE,
    png          bytea NOT NULL,
    width        integer NOT NULL CHECK (width > 0),
    height       integer NOT NULL CHECK (height > 0),
    created_at   timestamptz NOT NULL,
    UNIQUE (id, portfolio_id)
);
CREATE INDEX portfolio_logos_portfolio ON portfolio_logos (portfolio_id);

-- The name and the tagline are now part of the appearance: the drafts already saved take the
-- current ones.
UPDATE portfolio_appearances a
SET draft = p.texts || a.draft, previous = p.texts || a.previous
FROM (SELECT id, jsonb_build_object('name', name, 'tagline', COALESCE(settings ->> 'tagline', '')) AS texts FROM portfolios) p
WHERE p.id = a.portfolio_id;
