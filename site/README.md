# Documentation site

[Français](README.fr.md)

Turns the Markdown pages of [`docs/`](../docs) into the static site <https://graphorama.app>, with
[Astro Starlight](https://starlight.astro.build). The search runs in the browser. Nothing is loaded
from another site.

```sh
cd site
npm ci
npm run dev      # preview on http://localhost:4321
npm run build    # writes dist/, then checks links, languages and search
```

`COMING_SOON=1 npm run build` makes the site shown before version 1.0: a “Coming soon” banner on every
page and no installer (`src/soon.mjs`).

- **Write a page**: a file in `docs/` and its translation in `docs/fr/`, with the same name. The
  first line is the title (`# …`), then the link to the other language. Links to other pages are
  ordinary relative links, that also work on GitHub.
- **Draw a diagram**: an SVG image in `docs/images/` and its translation in `docs/fr/images/`, at most 360
  units wide to stay readable on a phone. The site puts it inside the page, without its `<style>`, so that
  `currentColor` follows the theme.
- **Show a video**: a picture that links to an `.mp4` file of `docs/images/`,
  `[![What it shows](images/tour.webp)](images/tour.mp4)`. The site shows a player, GitHub the picture and the
  link. The video tour has one file per language, without sound, about 6 MB: every version stays in the
  history of the repository, so replace it only when a feature it shows has changed.
- **Menu**: `src/sections.mjs`. Its three parts are the tabs of the header.
- **Home page**: `src/components/Home.astro`, its texts in `src/home/` and its pictures, one set per language,
  in `src/assets/home/`. `docs/index.md` is only the table of contents on GitHub.
- `tools/install/install.sh` is served at `/install.sh`: the installation command depends on it.

- **Words of the search**: `src/content/i18n/fr.json`, for those Starlight does not translate.

## Publication

Each change on `main` is published by the "Documentation site" workflow once the repository is
public. To do once, at that moment:

1. start the workflow by hand (*Actions > Documentation site > Run workflow*): it creates the
   `gh-pages` branch;
2. *Settings > Pages*: source "Deploy from a branch", branch `gh-pages`, folder `/`; custom domain
   `graphorama.app`;
3. at the registrar, replace the records of `graphorama.app` with the four `A` addresses given by the
   [GitHub documentation](https://docs.github.com/en/pages/configuring-a-custom-domain-for-your-github-pages-site/managing-a-custom-domain-for-your-github-pages-site);
4. back in *Settings > Pages*, tick "Enforce HTTPS" as soon as the certificate is ready: `.app`
   addresses only work over HTTPS.

The installation command also needs a first version, started by the tag `v1.0.0` (see
`.github/workflows/release.yml`). GitHub creates its container image **private**: nobody could install
Graphorama. Right after this first version, open the `graphorama` package in the *Packages* tab of the
account, then *Package settings > Change visibility > Public*. Check, signed out of GitHub:
`docker logout ghcr.io && docker pull ghcr.io/almageste/graphorama`.
