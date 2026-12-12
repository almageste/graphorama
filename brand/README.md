# Graphorama visual identity

[Français](README.fr.md)

The symbol is the **half plate**: a circular G, cut vertically. On the left it is printed in positive, on the right it appears reversed out of a black plate, like an original and its contact copy brought together in a single letter. The ring recalls the rotunda of the panoramas ("-rama"), the G the writing of light ("graph-"). The red dot, at the center of the ring and on the cut, is the spectator.

## Files

| File | Use |
|---|---|
| `graphorama-logo.svg` | Horizontal logo, color, on a light background |
| `graphorama-logo-inverted.svg` | Horizontal logo on a dark background |
| `graphorama-logo-mono.svg` | Horizontal logo, one color (stamp, engraving, photocopy) |
| `graphorama-logo-square.svg` | Square logo (avatar, poster) |
| `graphorama-symbol.svg` | Symbol alone, color |
| `graphorama-symbol-mono.svg` | Symbol alone, one color |
| `graphorama-symbol-inverted.svg` | Symbol on a dark background |
| `graphorama-symbol-inverted-mono.svg` | Symbol on a dark background, one color |
| `graphorama-symbol-small.svg` | Symbol without the dot, for 24 px and below |
| `graphorama-symbol-small-inverted.svg` | Same, on a dark background |
| `favicon.svg` | Vector favicon without the dot, follows the light or dark theme of the browser |
| `favicon.ico` | 16 and 24 px without the dot, 32 and 48 px with it |
| `apple-touch-icon.png` | Home screen icon, 180 px |
| `icon-512.png` | 512 px icon (web manifest, avatar) |

Every SVG is made of pure paths: no font to install, no mask, no effect.

## Rules of use

- **Small sizes**: at 24 px and below, use the version without the dot (`*-small.svg`). The dot is kept from 32 px up.
- **Colors**: ink `#16161A`, paper `#FAFAF7`, safelight red `#D7372B`. Red is only used for the dot. In one color, the dot itself becomes half solid, half reversed.
- **Clear space**: leave around the logo at least the width of the stroke of the ring, one eighth of the height of the symbol.
- **Do not**: distort it, change the colors of the G, add a shadow or a gradient, set the word in another font.
- On a portfolio, the logo stays a discreet signature (footer, admin). The identity of the portfolio goes through its theme.

## Font

The word is set in **Instrument Sans** semi-bold (600), under the SIL Open Font License 1.1 (`OFL-Instrument-Sans.txt`). In the logo, the letters are converted to paths. The OFL is compatible with distribution alongside AGPL code: the font stays a separate file, under its own license.

## License of the brand files

The files of this folder (except the font) are published under **Creative Commons Attribution-ShareAlike 4.0 International** (CC BY-SA 4.0, text in `LICENSE-CC-BY-SA-4.0.txt`), distinct from the AGPL-3.0 of the code. Attribution: "Graphorama logo, the Graphorama contributors, CC BY-SA 4.0".

The license covers the copyright of the files. It does not allow presenting another piece of software or a service as being Graphorama.

## Regenerate

The scripts in `sources/` produce the paths (Python with `shapely`, `fonttools` and `uharfbuzz`):

```
python sources/marks.py marks.json                      # geometry of the symbol
python sources/word.py InstrumentSans-SemiBold.ttf graphorama -0.01 > word600.json
python sources/build.py .                               # SVGs of this folder
```

The PNGs and the ICO are rendered from `graphorama-symbol.svg` and `graphorama-symbol-small.svg`.
