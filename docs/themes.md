# Themes and appearance

[Français](fr/themes.md)

The whole presentation of the public site comes from a **theme**: `html/template` templates
(`templates/`), style sheets and design tokens (`static/`), translations (`locales/`), and a
`theme.json` file that says what the administration lets you adjust. The default theme is in
`themes/default`.

## Adjust the appearance from the administration

**Appearance** page of the administration:

- **Theme**, if several themes are installed (see below);
- **Galleries**: regular grid or mosaic; **photo page**: standard or full screen;
- **Colors** and **fonts** that the theme declares adjustable. A text/background contrast below
  4.5:1 (WCAG AA accessibility threshold) is refused;
- **Custom CSS**, added after the theme: 20,000 characters at most, not counting spaces and line
  breaks (sanitizing reformats the CSS; the version shown back can be saved again as is).

These settings are served in a style sheet of the portfolio, `/portfolio.css?v=…`, loaded after
the theme. The `v` parameter changes with the content: a change shows right away.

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

### Texts and translations

The English text is the key: a template writes `{{t "Your cart is empty."}}`, and
`locales/fr.json` gives its translation. A text without a translation shows in English. Emails
have one file per language: `templates/mail/order-customer.en.txt`, `order-customer.fr.txt`.

## theme.json

```json
{
  "name": "Light gallery",
  "colors": [{"token": "--color-accent", "label": "Accent", "default": "#d7372b"}],
  "contrast": [["--color-text", "--color-background"]],
  "fonts": [{"token": "--font-headings", "label": "Heading font", "default": "instrument-serif"}],
  "font_choices": [{"key": "instrument-serif", "label": "Instrument Serif", "stack": "\"Instrument Serif\", Georgia, serif"}]
}
```

- `colors`: adjustable CSS variables, with their default value (the one in `tokens.css`);
- `contrast`: pairs of colors whose contrast must stay at 4.5:1 or more;
- `fonts` and `font_choices`: adjustable font variables and fonts offered. Only fonts that are
  already available (served by the theme or installed on the device) make sense: the site loads no
  font from a third-party service.
