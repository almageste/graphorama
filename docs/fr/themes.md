# Thèmes et apparence

[English](../themes.md)

Toute la présentation du site public vient d'un **thème** : gabarits `html/template`
(`templates/`), feuilles de style et jetons de design (`static/`), traductions (`locales/`), et un fichier `theme.json`
qui dit ce que l'administration laisse régler. Le thème par défaut est dans `themes/default`.

## Régler l'apparence depuis l'administration

Page **Apparence** de l'administration :

- **Thème**, si plusieurs thèmes sont installés (voir plus bas) ;
- **Galeries** : grille régulière ou mosaïque ; **fiche photo** : standard ou plein écran ;
- **Couleurs** et **polices** que le thème déclare réglables. Un contraste texte/fond inférieur
  à 4,5:1 (seuil d'accessibilité WCAG AA) est refusé ;
- **CSS personnalisé**, ajouté après le thème : 20 000 caractères au plus, sans compter les espaces et
  retours à la ligne (l'assainissement remet le CSS en forme ; la version réaffichée se réenregistre telle quelle).

Ces réglages sont servis dans une feuille propre au portfolio, `/portfolio.css?v=…`, chargée
après le thème. Le paramètre `v` change avec le contenu : un changement se voit tout de suite.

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

### Textes et traductions

Le texte anglais sert de clé : un gabarit écrit `{{t "Your cart is empty."}}`, et
`locales/fr.json` en donne la traduction. Un texte sans traduction s'affiche en anglais. Les
e-mails ont un fichier par langue : `templates/mail/order-customer.en.txt`,
`order-customer.fr.txt`.

## theme.json

```json
{
  "name": "Galerie claire",
  "colors": [{"token": "--color-accent", "label": "Accent", "default": "#d7372b"}],
  "contrast": [["--color-text", "--color-background"]],
  "fonts": [{"token": "--font-headings", "label": "Police des titres", "default": "instrument-serif"}],
  "font_choices": [{"key": "instrument-serif", "label": "Instrument Serif", "stack": "\"Instrument Serif\", Georgia, serif"}]
}
```

- `colors` : variables CSS réglables, avec leur valeur par défaut (celle de `tokens.css`) ;
- `contrast` : paires de couleurs dont le contraste doit rester d'au moins 4,5:1 ;
- `fonts` et `font_choices` : variables de police réglables et polices proposées. Seules des
  polices déjà disponibles (servies par le thème ou installées sur l'appareil) ont un sens : le
  site ne charge aucune police d'un service tiers.
