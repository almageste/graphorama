# Thèmes et apparence

[English](../themes.md)

Toute la présentation du site public vient d'un **thème** : gabarits `html/template`
(`templates/`), feuilles de style et jetons de design (`static/`), traductions (`locales/`), et un fichier `theme.json`
qui dit ce que l'administration laisse régler. Le thème par défaut est dans `themes/default`.

## Régler l'apparence depuis l'administration

La page **Apparence** de l'administration montre les vraies pages du site à côté des réglages, comme
sur un ordinateur ou sur un téléphone. Chaque changement se voit aussitôt dans cet aperçu, et **rien
ne change sur le site avant de publier** : vos essais attendent dans un brouillon, que vous
retrouvez à la visite suivante. Après une publication, *Revenir à la version d'avant* l'annule.

- **Style** : six styles prêts à l'emploi, chacun règle d'un coup les couleurs, les polices et les
  mises en page ;
- **Couleurs** : fond, texte et touche de couleur. Les nuances plus douces (filets, légendes)
  suivent. Un contraste texte/fond inférieur à 4,5:1 (seuil d'accessibilité WCAG AA) bloque la
  publication, et *Corriger pour moi* trouve la couleur lisible la plus proche ;
- **Polices** : sept paires, ou une police parmi 19 pour chaque type de titre (nom du site, séries,
  photos) et pour les textes. La liste montre un échantillon de chaque police. Les titres peuvent être
  en italique, en gras ou en petites capitales. Le site sert lui-même ces polices : aucun appel à un tiers ;
- **Logo et nom** : le nom et son sous-titre, ou un logo (PNG ou JPEG) en trois tailles. L'image est
  réduite à 800 × 240 pixels au plus et réencodée : ses métadonnées ne vont pas en ligne ;
- **Icône du site** : l'image de l'onglet du navigateur, des favoris et de l'écran d'accueil d'un
  téléphone, pour le site et son administration (PNG ou JPEG carré, réduit à 192 pixels). Sans
  image, l'icône du thème ;
- **Textes de l'accueil** : la phrase d'accueil, en grand, et une présentation facultative ;
- **Mises en page** : grille régulière ou mosaïque pour une série ; légende à côté de la photo ou
  plein écran ;
- **Avancé** : CSS personnalisé, ajouté après le thème : 20 000 caractères au plus, sans compter les
  espaces et retours à la ligne (l'assainissement remet le CSS en forme ; la version réaffichée se
  réenregistre telle quelle) ;
- **Enregistrer cette apparence** et **Charger une apparence** : un petit fichier `.zip` avec le style,
  les couleurs, les polices, les mises en page et le CSS, sans vos textes, votre logo ni votre icône. Une
  apparence chargée arrive dans le brouillon. Ce fichier ne contient aucun gabarit : pour partager
  un thème complet, partagez son dossier (voir plus bas) ;
- **Thème**, si plusieurs thèmes sont installés (voir plus bas).

Un clic sur le nom, un texte ou une photo dans l'aperçu ouvre son réglage. La page fonctionne aussi sans JavaScript, avec un envoi par changement.

Ces réglages sont servis dans une feuille propre au portfolio, `/portfolio.css?v=…`, chargée
après le thème. Le paramètre `v` change avec le contenu : une publication se voit tout de suite.

### Ce que le CSS personnalisé peut contenir

Le CSS est relu par un analyseur puis réécrit : rien n'est recopié tel quel. Sont gardés les
règles ordinaires, les variables, `@media`, `@supports`, `@container`, `@layer`, `@keyframes`,
`@page` et les règles imbriquées. Sont **retirés**, avec un message dans l'administration :

- `@import`, `@font-face` (seules les polices du thème sont servies) et les autres règles @ ;
- les `url()` qui ne visent pas un chemin du site (`/theme/…`, `/media/…`), `image-set()`,
  `src()`, `expression()`, les propriétés `behavior` et `-moz-binding` ;
- les commentaires, et toute règle ou déclaration mal formée ou qui contient un échappement
  `\` hors d'une chaîne.

La politique de sécurité du site (CSP) reste stricte : aucun script, aucun style en ligne.

## Installer d'autres thèmes

Placez chaque thème dans un sous-dossier du dossier `THEMES_DIR` (nom en minuscules, chiffres
et tirets). Un thème ne contient **que les fichiers qu'il remplace** : les autres viennent du
thème par défaut. Exemple fourni : [`docs/examples/themes/sepia`](../examples/themes/sepia), qui
ne remplace que `static/tokens.css` et `theme.json`.

```sh
THEMES_DIR=./docs/examples/themes go run ./cmd/server
```

Chaque portfolio choisit ensuite son thème dans **Apparence**. Les gabarits d'un thème sont
vérifiés au démarrage : une erreur empêche le serveur de démarrer plutôt que de casser une page.

`THEME_DIR` (au singulier) reste possible : ce dossier remplace des fichiers du thème par défaut
lui-même, pour toute l'instance.

### Liens dans les gabarits

Une galerie peut vivre dans un sous-dossier (`BASE_PATH=/gallery`). Les adresses fournies aux
gabarits (`.URL`, `.Static`, `.StyleURL`…) le portent déjà. Un lien écrit en dur dans un
gabarit commence par `{{base}}` : `href="{{base}}/photos"`, `action="{{base}}/checkout"`. Un
script lit le sous-dossier sur `<html data-base="{{base}}">`, comme `gallery.js`.

Les fichiers statiques se lient toujours par `.Static` (`{{static}}` dans les gabarits de
l'administration), jamais par `/theme/` écrit en dur : cette adresse contient une version qui change
avec les fichiers, pour qu'un navigateur ne mélange jamais les feuilles de style de deux versions.

### Textes et traductions

Le texte anglais sert de clé : un gabarit écrit `{{t "Your cart is empty."}}`, et
`locales/fr.json` en donne la traduction. Un texte sans traduction s'affiche en anglais. Les
e-mails ont un fichier par langue : `templates/mail/order-customer.en.txt`,
`order-customer.fr.txt`.

## theme.json

```json
{
  "name": "Mon thème",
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

Tout est facultatif. Les libellés sont des textes de l'interface : leur traduction va dans `locales/`.

- `colors` : variables CSS réglables, avec leur valeur par défaut (celle de `tokens.css`) et les
  couleurs suggérées ;
- `contrast` : paires de couleurs dont le contraste doit rester d'au moins 4,5:1 ;
- `derived` : variables calculées à partir du texte et du fond dès que l'un des deux change : `mix`
  est la part de texte, en pourcentage, `min_contrast` un contraste à garder avec le fond ;
- `fonts` et `font_choices` : variables de police réglables et polices proposées. Seules des
  polices déjà disponibles (servies par le thème ou installées sur l'appareil) ont un sens : le
  site ne charge aucune police d'un service tiers. `variants` est le préfixe des variables
  d'italique, de gras et de petites capitales (`--headings-style`, `--headings-weight`, `--headings-caps`), `scale` corrige
  la taille d'une police qui paraît plus grande que les autres, `file` est chargé en avance,
  `no_bold` et `no_italic` préviennent que le navigateur les imitera ;
- `font_pairs` et `styles` : jeux de valeurs prêts à l'emploi. Une valeur absente est celle par défaut.
