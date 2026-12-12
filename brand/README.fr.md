# Identité visuelle de Graphorama

[English](README.md)

Le symbole est la **demi-plaque** : un G circulaire, coupé à la verticale. À gauche il est imprimé en positif, à droite il apparaît en réserve dans une plaque noire, comme un original et son contretype réunis dans une seule lettre. L'anneau rappelle la rotonde des panoramas (« -rama »), le G l'écriture de la lumière (« graph- »). Le point rouge, au centre de l'anneau et sur la coupure, est le spectateur.

## Fichiers

| Fichier | Usage |
|---|---|
| `graphorama-logo.svg` | Logo horizontal, couleur, sur fond clair |
| `graphorama-logo-inverted.svg` | Logo horizontal sur fond sombre |
| `graphorama-logo-mono.svg` | Logo horizontal, une couleur (tampon, gravure, photocopie) |
| `graphorama-logo-square.svg` | Logo carré (avatar, affiche) |
| `graphorama-symbol.svg` | Symbole seul, couleur |
| `graphorama-symbol-mono.svg` | Symbole seul, une couleur |
| `graphorama-symbol-inverted.svg` | Symbole sur fond sombre |
| `graphorama-symbol-inverted-mono.svg` | Symbole sur fond sombre, une couleur |
| `graphorama-symbol-small.svg` | Symbole sans point, pour 24 px et moins |
| `graphorama-symbol-small-inverted.svg` | Idem, sur fond sombre |
| `favicon.svg` | Favicon vectoriel sans point, suit le thème clair ou sombre du navigateur |
| `favicon.ico` | 16 et 24 px sans point, 32 et 48 px avec point |
| `apple-touch-icon.png` | Icône d'écran d'accueil, 180 px |
| `icon-512.png` | Icône 512 px (manifeste web, avatar) |

Tous les SVG sont des tracés purs : pas de police à installer, pas de masque, pas d'effet.

## Règles d'usage

- **Petite taille** : à 24 px et moins, utiliser la version sans point (`*-small.svg`). Le point est conservé à partir de 32 px.
- **Couleurs** : encre `#16161A`, papier `#FAFAF7`, rouge inactinique `#D7372B`. Le rouge ne sert qu'au point. En une couleur, le point devient lui-même moitié plein, moitié réserve.
- **Zone de protection** : laisser autour du logo au moins la largeur du trait de l'anneau, soit un huitième de la hauteur du symbole.
- **À ne pas faire** : déformer, changer les couleurs du G, ajouter une ombre ou un dégradé, recomposer le mot dans une autre police.
- Sur un portfolio, le logo reste une signature discrète (pied de page, admin). L'identité du portfolio passe par son thème.

## Police

Le mot est composé en **Instrument Sans** semi-grasse (600), sous licence SIL Open Font License 1.1 (`OFL-Instrument-Sans.txt`). Dans le logo, les lettres sont converties en tracés. L'OFL est compatible avec la distribution aux côtés du code AGPL : la police reste un fichier à part, sous sa propre licence.

## Licence des fichiers de marque

Les fichiers de ce dossier (hors police) sont publiés sous **Creative Commons Attribution - Partage dans les mêmes conditions 4.0 International** (CC BY-SA 4.0, texte dans `LICENSE-CC-BY-SA-4.0.txt`), distincte de l'AGPL-3.0 du code. Attribution : « Logo Graphorama, les contributeurs de Graphorama, CC BY-SA 4.0 ».

La licence porte sur le droit d'auteur des fichiers. Elle n'autorise pas à présenter un autre logiciel ou un service comme étant Graphorama.

## Régénérer

Les scripts de `sources/` produisent les tracés (Python avec `shapely`, `fonttools` et `uharfbuzz`) :

```
python sources/marks.py marks.json                      # géométrie du symbole
python sources/word.py InstrumentSans-SemiBold.ttf graphorama -0.01 > word600.json
python sources/build.py .                               # SVG de ce dossier
```

Les PNG et l'ICO sont rendus depuis `graphorama-symbol.svg` et `graphorama-symbol-small.svg`.
