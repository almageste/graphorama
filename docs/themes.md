# Themes and appearance

[Français](fr/themes.md)

The whole presentation of the public site comes from a **theme**: `html/template` templates
(`templates/`), style sheets and design tokens (`static/`), translations (`locales/`), and a
`theme.json` file that says what the administration lets you adjust. The default theme is in
`themes/default`.

## Adjust the appearance from the administration

The **Appearance** page of the administration shows the real pages of the site next to the settings,
as on a computer or on a phone. Each change shows at once in this preview, and **nothing changes on
the site before you publish**: your changes wait in a draft, that you find again at your next visit.
After a publication, *Go back to the previous version* undoes it.

- **Style**: six ready-made styles, each sets the colors, the fonts and the layouts at once;
- **Colors**: background, text and touch of color. The softer shades (lines, captions) follow. A
  text/background contrast below 4.5:1 (WCAG AA accessibility threshold) blocks the publication, and
  *Correct it for me* finds the closest readable color;
- **Fonts**: seven pairs, or one of 19 fonts for each kind of title (site name, series, photos) and for
  the texts. The list shows a sample of each font. Titles can be in italics, bold or small capitals.
  The site serves these fonts itself: no request to a third party;
- **Logo and name**: the name and its subtitle, or a logo (PNG or JPEG) in three sizes. The picture
  is reduced to 800 × 240 pixels at most and encoded again: its metadata does not go online;
- **Site icon**: the picture of the browser tab, of the bookmarks and of the home screen of a phone,
  for the site and its admin (PNG or JPEG, square, reduced to 192 pixels). Without one, the icon of
  the theme;
- **Home page texts**: the tagline, in large type, and an optional presentation;
- **Layouts**: regular grid or masonry for a series; caption beside the photo or full screen;
- **Advanced**: custom CSS, added after the theme: 20,000 characters at most, not counting spaces
  and line breaks (sanitizing reformats the CSS; the version shown back can be saved again as is);
- **Save this look** and **Load a look**: a small `.zip` file with the style, colors, fonts, layouts
  and custom CSS, without your texts, your logo or your icon. A look that is loaded arrives in the draft. This
  file holds no template: to share a complete theme, share its folder (see below);
- **Theme**, if several themes are installed (see below).

A click on the name, a text or a photo in the preview opens its setting. The page also works without JavaScript, one submission per change.

These settings are served in a style sheet of the portfolio, `/portfolio.css?v=…`, loaded after
the theme. The `v` parameter changes with the content: a publication shows right away.

### What custom CSS can contain

The CSS is read by a parser, then rewritten: nothing is copied as is. Ordinary rules, variables,
`@media`, `@supports`, `@container`, `@layer`, `@keyframes`, `@page` and nested rules are kept.
The following are **removed**, with a message in the administration:

- `@import`, `@font-face` (only the fonts of the theme are served) and other @ rules;
- `url()` values that do not point to a path of the site (`/theme/…`, `/media/…`), `image-set()`,
  `src()`, `expression()`, the `behavior` and `-moz-binding` properties;
- comments, and any rule or declaration that is malformed or contains a `\` escape outside a
  string.

The security policy of the site (CSP) stays strict: no script, no inline style.

## Install other themes

Put each theme in a subfolder of the `THEMES_DIR` folder (name in lowercase letters, digits and
hyphens). A theme only contains **the files it replaces**: the others come from the default theme.
Example provided: [`docs/examples/themes/sepia`](examples/themes/sepia), which only replaces
`static/tokens.css` and `theme.json`.

```sh
THEMES_DIR=./docs/examples/themes go run ./cmd/server
```

Each portfolio then chooses its theme in **Appearance**. The templates of a theme are checked on
startup: an error prevents the server from starting rather than breaking a page.

`THEME_DIR` (singular) remains possible: this folder replaces files of the default theme itself,
for the whole instance.

### Links in the templates

A gallery can live in a subfolder (`BASE_PATH=/gallery`). The addresses given to the templates
(`.URL`, `.Static`, `.StyleURL`…) already carry it. A link written by hand in a template starts
with `{{base}}`: `href="{{base}}/photos"`, `action="{{base}}/checkout"`. A script reads the
subfolder from `<html data-base="{{base}}">`, as `gallery.js` does.

Always link to the static files through `.Static` (`{{static}}` in the admin templates), never
through `/theme/` written by hand: this address contains a version that changes with the files, so
that a browser never combines the style sheets of two releases.

### Texts and translations

The English text is the key: a template writes `{{t "Your cart is empty."}}`, and
`locales/fr.json` gives its translation. A text without a translation shows in English. Emails
have one file per language: `templates/mail/order-customer.en.txt`, `order-customer.fr.txt`.

## theme.json

```json
{
  "name": "My theme",
  "colors": [{"token": "--color-accent", "label": "Accent", "hint": "(small markers)", "default": "#d7372b",
              "swatches": [{"label": "Red", "value": "#d7372b"}]}],
  "contrast": [["--color-text", "--color-background"]],
  "derived": [{"token": "--color-muted", "mix": 72, "min_contrast": 4.5}],
  "fonts": [{"token": "--font-headings", "label": "Series titles", "default": "instrument-serif", "variants": "--headings"}],
  "font_choices": [{"key": "instrument-serif", "label": "Instrument Serif", "stack": "\"Instrument Serif\", Georgia, serif",
                    "scale": 1, "file": "instrument-serif.woff2", "no_bold": true}],
  "font_pairs": [{"key": "gallery", "label": "Gallery", "tokens": {"--font-headings": "instrument-serif"}}],
  "styles": [{"key": "light", "label": "Light gallery", "gallery_layout": "grid", "photo_layout": "standard",
              "tokens": {"--color-background": "#fafaf7", "--font-headings": "instrument-serif"}}]
}
```

Everything is optional. Labels are texts of the interface: their translation goes in `locales/`.

- `colors`: adjustable CSS variables, with their default value (the one in `tokens.css`) and the
  colors suggested;
- `contrast`: pairs of colors whose contrast must stay at 4.5:1 or more;
- `derived`: variables computed from the text and the background once one of them changes: `mix` is
  the share of text, in percent, `min_contrast` a contrast to keep with the background;
- `fonts` and `font_choices`: adjustable font variables and fonts offered. Only fonts that are
  already available (served by the theme or installed on the device) make sense: the site loads no
  font from a third-party service. `variants` is the prefix of the variables for italics, bold and
  small capitals (`--headings-style`, `--headings-weight`, `--headings-caps`), `scale` corrects the size of a font
  that looks larger than the others, `file` is loaded early, `no_bold` and `no_italic` warn that the
  browser will imitate them;
- `font_pairs` and `styles`: ready-made sets of values. A value left out is the default one.
