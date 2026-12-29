# Site de documentation

[English](README.md)

Transforme les pages Markdown de [`docs/`](../docs) en un site statique, <https://graphorama.app>, avec
[Astro Starlight](https://starlight.astro.build). La recherche se fait dans le navigateur. Rien n'est
chargé depuis un autre site.

```sh
cd site
npm ci
npm run dev      # aperçu sur http://localhost:4321
npm run build    # écrit dist/, puis vérifie les liens, les langues et la recherche
```

`COMING_SOON=1 npm run build` fait le site montré avant la version 1.0 : un bandeau « Bientôt
disponible » sur chaque page et pas d'installeur (`src/soon.mjs`).

- **Écrire une page** : un fichier dans `docs/` et sa traduction dans `docs/fr/`, du même nom. La
  première ligne est le titre (`# …`), puis vient le lien vers l'autre langue. Les liens vers les
  autres pages sont des liens relatifs ordinaires, qui marchent aussi sur GitHub.
- **Dessiner un schéma** : une image SVG dans `docs/images/` et sa traduction dans `docs/fr/images/`, large
  de 360 unités au plus pour rester lisible sur un téléphone. Le site la place dans la page, sans son
  `<style>`, pour que `currentColor` suive le thème.
- **Montrer une vidéo** : une image qui mène à un fichier `.mp4` de `docs/fr/images/`,
  `[![Ce qu'elle montre](images/tour.webp)](images/tour.mp4)`. Le site affiche un lecteur, GitHub l'image et le
  lien. La visite en vidéo a un fichier par langue, sans son, d'environ 6 Mo : chaque version reste dans
  l'historique du dépôt, donc ne la remplacez que si une fonction montrée a changé.
- **Menu** : `src/sections.mjs`. Ses trois parties sont les onglets de l'en-tête.
- **Page d'accueil** : `src/components/Home.astro`, ses textes dans `src/home/` et ses images, un jeu par
  langue, dans `src/assets/home/`. `docs/index.md` n'est que le sommaire sur GitHub.
- `tools/install/install.sh` est servi à l'adresse `/install.sh` : la commande d'installation en dépend.

- **Mots de la recherche** : `src/content/i18n/fr.json`, pour ceux que Starlight ne traduit pas.

## Publication

Chaque changement sur `main` est publié par le workflow « Documentation site » une fois le dépôt
public. À faire une fois, à ce moment-là :

1. lancer le workflow à la main (*Actions > Documentation site > Run workflow*) : il crée la branche
   `gh-pages` ;
2. *Settings > Pages* : source « Deploy from a branch », branche `gh-pages`, dossier `/` ; domaine
   personnalisé `graphorama.app` ;
3. chez le bureau d'enregistrement, remplacer les enregistrements de `graphorama.app` par les quatre
   adresses `A` données par la
   [documentation de GitHub](https://docs.github.com/fr/pages/configuring-a-custom-domain-for-your-github-pages-site/managing-a-custom-domain-for-your-github-pages-site) ;
4. de retour dans *Settings > Pages*, cocher « Enforce HTTPS » dès que le certificat est prêt : les
   adresses en `.app` ne marchent qu'en HTTPS.

La commande d'installation a aussi besoin d'une première version, lancée par l'étiquette `v1.0.0` (voir
`.github/workflows/release.yml`). GitHub crée son image de conteneur **privée** : personne ne pourrait
installer Graphorama. Juste après cette première version, ouvrir le paquet `graphorama` dans l'onglet
*Packages* du compte, puis *Package settings > Change visibility > Public*. Vérifier, déconnecté de
GitHub : `docker logout ghcr.io && docker pull ghcr.io/almageste/graphorama`.
