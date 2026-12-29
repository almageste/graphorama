# Graphorama

[English](README.md)

**Galerie photo libre et multi-portfolio.** Graphorama publie vos photos en ligne sans redéploiement et permet de vendre des tirages, des livres photo et des objets fabriqués à la demande. Il est pensé pour un photographe, puis pour des associations qui veulent montrer leur travail simplement.

> État : version 1.2. La galerie, l'administration et l'installation sont prêtes à l'emploi. La vente de tirages et de livres photo fonctionne, mais n'a pas encore imprimé de vraie commande : essayez-la d'abord avec un paiement de test. Les changements de chaque version sont dans la [liste des versions](https://github.com/almageste/graphorama/releases).

![Page d'accueil d'une galerie faite avec Graphorama](docs/fr/images/home.webp)

**[Regardez la visite en vidéo](https://graphorama.app/fr/tour/)** (un peu plus de deux minutes). Documentation : <https://graphorama.app/fr/>, ou dans [docs/](docs/fr/index.md).

## Pourquoi Graphorama

- **Libre** : licence AGPL-3.0. Une instance modifiée et mise en ligne doit partager son code.
- **Vos originaux restent chez vous** : le public ne voit que des JPEG compressés, filigranés et sans métadonnées. Les fichiers d'impression restent privés et ne sont lus qu'au moment d'une commande.
- **Publier sans redéployer** : une photo ajoutée est en ligne dès la fin de l'envoi.
- **Plusieurs portfolios** sur une même installation, chacun avec son domaine et son apparence.
- **Sobre** : pages légères, sans traceur ni bandeau de cookies. Le plus petit serveur d'un hébergeur suffit.
- **Rien d'obligatoire** : paiement, impression, IA et e-mail sont des options. Le minimum, c'est une base PostgreSQL et un disque.

## Ce que fait Graphorama

- une galerie publique : accueil, séries, fiche photo avec les données de prise de vue et les formats en vente, filtre par tags cumulables, navigation au clavier ;
- une galerie et une administration en français ou en anglais, au choix de chaque portfolio ;
- un thème par défaut sobre et accessible, en grille ou en mosaïque, avec une fiche photo plein écran et le mode sombre ;
- une apparence modifiable sans toucher au code : couleurs, polices et espacements sont des variables CSS, à surcharger dans un dossier de thème ;
- des pages « À propos » et « Contact », des aperçus de partage pour les réseaux sociaux, un flux Atom et un sitemap ;
- une commande `graphorama` pour publier depuis votre ordinateur : tailles web, filigrane, suppression des métadonnées et des coordonnées GPS, publication immédiate, archivage des originaux ([mode d'emploi](docs/fr/cli.md)) ;
- l'envoi d'un lot de photos directement depuis l'administration, sans outil à installer : le navigateur prépare les images et les originaux restent sur l'ordinateur ;
- des tags suggérés par IA à l'envoi (un service en ligne, ou un modèle local avec Ollama), qui reprennent votre vocabulaire et ne sont publiés qu'après votre validation ;
- une photo peut figurer dans plusieurs séries ;
- une administration dans le navigateur, protégée par mot de passe et code à usage unique ([comptes et sécurité](docs/fr/admin.md)) : photos, tags, séries, livres photo, formats et prix, frais de port, commandes, réglages, un éditeur visuel de l'apparence avec aperçu en direct et 19 polices, validation des tags suggérés ;
- la vente de tirages par carte bancaire avec Stripe, avec un panier sans compte : la commande est enregistrée au paiement, le photographe et l'acheteur reçoivent un e-mail ([vendre des tirages](docs/fr/sales.md)) ;
- des tirages numérotés en [édition limitée](docs/fr/sales.md#éditions-limitées) : jamais deux fois le même numéro, un registre des exemplaires et un certificat d'authenticité à signer ;
- vos [livres photo](docs/fr/sales.md#livres-photo), avec quelques pages à feuilleter, proposés sur la page de leur série et achetés dans le même panier que les tirages ;
- des [frais de port](docs/fr/sales.md#frais-de-port) par groupe de produits, un par labo par exemple, annoncés à l'acheteur avant le paiement ;
- plusieurs artistes sur un même site : chaque photo affiche son auteur ;
- l'impression et l'expédition automatiques chez Gelato, et une page où l'acheteur suit sa commande ;
- 20 photos de démonstration pour essayer sans rien publier ;
- un serveur qui démarre avec une base PostgreSQL (version 15 ou plus récente) et un stockage sur disque ou compatible S3 ;
- une galerie à la racine d'un domaine ou [dans un sous-dossier d'un site existant](docs/fr/proxy.md) (`https://exemple.fr/galerie`), derrière Caddy ou nginx ;
- une installation sur un serveur en une commande : base de données, HTTPS automatique, sauvegarde chaque nuit et mises à jour comprises ;
- [plusieurs sites sur une même installation](docs/fr/portfolios.md), chacun avec son domaine et ses comptes ;
- un site de documentation, en français et en anglais, avec un guide pour [installer une galerie](docs/fr/install.md) sans programmer ;
- une image Docker et un environnement local en une commande.

## Installer sur un serveur

Sur un serveur Debian ou Ubuntu vers lequel pointe déjà votre nom de domaine :

```sh
curl -fsSL https://graphorama.app/install.sh | sudo bash
```

La commande demande la langue, le nom de domaine, le nom du site et votre adresse e-mail, puis affiche votre mot de passe et un QR code pour les codes de connexion. Relancez-la pour mettre à jour. `sudo graphorama-server help` liste les commandes : sauvegarde, restauration, mise à jour, comptes.

Le [guide d'installation](docs/fr/install.md) avance pas à pas, de la location du serveur aux premières photos. Ensuite : [mises à jour et sauvegardes](docs/fr/maintain.md), [un serveur qui porte déjà un site](docs/fr/proxy.md).

## Essayer en local

Il suffit de Docker :

```sh
git clone https://github.com/almageste/graphorama
cd graphorama
docker compose up --build
```

Graphorama répond sur <http://localhost:8080>, avec une base PostgreSQL locale, un stockage sur disque et 20 photos de démonstration (désactivables avec `DEMO_CONTENT=false`). `GET /healthz` indique l'état des dépendances.

Pour changer l'apparence, copiez `themes/default/static/tokens.css` dans un dossier `mon-theme/static/`, modifiez les couleurs ou les polices, et mettez `mon-theme` dans `THEME_DIR` : la page suit au prochain rechargement.

## Développer

Le code suit une architecture hexagonale : les règles métier ne dépendent de rien, chaque service extérieur (base, stockage, paiement…) se branche par un adaptateur interchangeable.

- [Travailler sur le code](docs/fr/contributing.md) : le lancer, le tester, proposer une modification.
- [Architecture](docs/fr/architecture.md) : les couches, le parcours d'une photo et d'une commande, l'arborescence.
- [Référence de l'API](docs/fr/api.md) : publier et gérer les photos depuis un programme.
- [Cahier des charges](SPEC.md) complet (en anglais).

## Configuration

Tout passe par des variables d'environnement, documentées (en anglais) dans [.env.example](.env.example). Le minimum : `DATABASE_URL` et `FILE_SIGNING_SECRET`. Une intégration à moitié configurée empêche le démarrage, avec un message qui dit quoi corriger.

## Licence

[GNU Affero General Public License v3.0 ou ultérieure](LICENSE).
