-- F-62: the design tokens and the font keys now have English names. Rewrites the appearance
-- already saved: token overrides, chosen fonts and custom CSS.
DO $$
DECLARE
    -- No temporary table: Scaleway Serverless SQL Database refuses them.
    token_names CONSTANT jsonb := '{
        "--couleur-texte-plein-ecran": "--color-fullscreen-text",
        "--couleur-fond-plein-ecran": "--color-fullscreen-background",
        "--couleur-discrete-plein-ecran": "--color-fullscreen-muted",
        "--couleur-bordure-plein-ecran": "--color-fullscreen-border",
        "--couleur-texte-doux": "--color-text-soft",
        "--couleur-texte": "--color-text",
        "--couleur-fond": "--color-background",
        "--couleur-surface": "--color-surface",
        "--couleur-bande": "--color-band",
        "--couleur-image": "--color-image",
        "--couleur-discrete": "--color-muted",
        "--couleur-numero": "--color-number",
        "--couleur-filet": "--color-rule",
        "--couleur-bordure": "--color-border",
        "--couleur-accent": "--color-accent",
        "--couleur-voile-bouton": "--color-veil-button",
        "--couleur-voile": "--color-veil",
        "--couleur-contour-clair": "--color-outline-light",
        "--couleur-piste": "--color-track",
        "--couleur-succes-fond": "--color-success-background",
        "--couleur-succes": "--color-success",
        "--couleur-alerte-fond": "--color-alert-background",
        "--couleur-alerte": "--color-alert",
        "--police-titres": "--font-headings",
        "--police": "--font-body",
        "--taille-texte": "--text-size",
        "--largeur": "--page-width",
        "--marge": "--page-margin",
        "--gouttiere": "--gutter",
        "--colonne-min": "--column-min",
        "--ratio-vignette": "--thumbnail-ratio",
        "--duree-apparition": "--rise-duration",
        "--duree-zoom": "--zoom-duration",
        "--ombre-photo": "--photo-shadow"
    }';
    -- Anchors of the public pages, that custom CSS may target.
    anchors CONSTANT jsonb := '{"#achat": "#purchase", "#contenu": "#content"}';
    p        record;
    r        record;
    new_tokens jsonb;
    css      text;
BEGIN
    FOR p IN SELECT id, settings FROM portfolios WHERE settings ? 'tokens' OR settings ? 'custom_css' LOOP
        IF jsonb_typeof(p.settings -> 'tokens') = 'object' THEN
            SELECT COALESCE(jsonb_object_agg(COALESCE(token_names ->> t.key, t.key), CASE t.value
                       WHEN 'systeme' THEN 'system'
                       WHEN 'humaniste' THEN 'humanist'
                       WHEN 'chasse-fixe' THEN 'monospace'
                       ELSE t.value END), '{}')
            INTO new_tokens
            FROM jsonb_each_text(p.settings -> 'tokens') t;
            UPDATE portfolios SET settings = jsonb_set(settings, '{tokens}', new_tokens) WHERE id = p.id;
        END IF;
        IF jsonb_typeof(p.settings -> 'custom_css') = 'string' THEN
            css := p.settings ->> 'custom_css';
            FOR r IN SELECT key AS old_name, value AS new_name FROM jsonb_each_text(token_names || anchors) LOOP
                css := regexp_replace(css, r.old_name || '(?![A-Za-z0-9_-])', r.new_name, 'g');
            END LOOP;
            UPDATE portfolios SET settings = jsonb_set(settings, '{custom_css}', to_jsonb(css)) WHERE id = p.id;
        END IF;
    END LOOP;
END $$;
