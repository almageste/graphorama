-- F-65: draft and previous version of the appearance of a portfolio. The published one stays in
-- portfolios.settings, the only one that the public pages read.
CREATE TABLE portfolio_appearances (
    portfolio_id uuid PRIMARY KEY REFERENCES portfolios (id) ON DELETE CASCADE,
    draft        jsonb,
    previous     jsonb,
    updated_at   timestamptz NOT NULL DEFAULT now()
);

-- The default theme now serves its seven fonts itself: the ones that depended on the device are
-- replaced by the closest. The site name and the photo titles, now set apart, follow the font of
-- the headings that was chosen.
UPDATE portfolios p
SET settings = jsonb_set(p.settings, '{tokens}', (
    SELECT jsonb_object_agg(k.token, CASE t.value
               WHEN 'georgia' THEN 'eb-garamond'
               WHEN 'system' THEN 'instrument-sans'
               WHEN 'humanist' THEN 'work-sans'
               WHEN 'monospace' THEN 'courier-prime'
               ELSE t.value END)
    FROM jsonb_each_text(p.settings -> 'tokens') t
    CROSS JOIN LATERAL unnest(CASE t.key
        WHEN '--font-headings' THEN ARRAY['--font-headings', '--font-site-name', '--font-photo-title']
        ELSE ARRAY[t.key] END) AS k (token)))
WHERE jsonb_typeof(p.settings -> 'tokens') = 'object'
  AND p.settings -> 'tokens' <> '{}'
  AND COALESCE(p.settings ->> 'theme', '') IN ('', 'default');
