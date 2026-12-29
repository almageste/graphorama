# Démarrage rapide

[English](../quickstart.md)

Pour voir d'abord ce qu'il fait, regardez la [visite en vidéo](tour.md). Il y a ensuite deux façons de commencer : essayer Graphorama sur votre ordinateur pour voir s'il vous plaît, ou
mettre tout de suite votre galerie en ligne.

## L'essayer sur votre ordinateur

Il faut [Docker](https://docs.docker.com/get-started/get-docker/) et Git. Tapez ces lignes dans un terminal :

```sh
git clone https://github.com/almageste/graphorama
cd graphorama
docker compose up --build
```

Après quelques minutes, ouvrez <http://localhost:8080> : la galerie est là, avec 20 photos d'exemple.
Rien n'est mis en ligne.

Pour ouvrir aussi l'administration, créez un compte depuis un second terminal, dans le même dossier :

```sh
docker compose exec app graphorama-server user create vous@example.com
```

La commande affiche un **mot de passe** et un **QR code**, une seule fois. Scannez le QR code avec une
application d'authentification, puis connectez-vous sur <http://localhost:8080/admin>.

Pour arrêter, appuyez sur `Ctrl+C`. Pour tout effacer : `docker compose down --volumes`.

## Mettre votre galerie en ligne

Il faut un serveur Debian ou Ubuntu et un nom de domaine qui pointe vers lui. Sur le serveur, une seule
commande installe tout :

```sh
curl -fsSL https://graphorama.app/install.sh | sudo bash
```

Elle demande la langue, le nom de domaine, le nom du site et votre adresse e-mail, puis affiche votre mot
de passe et un QR code. Votre site répond en `https`, prêt pour vos premières photos.

Vous n'avez jamais loué de serveur ? [Le guide d'installation](install.md) avance pas à pas, de la
location à la première photo.

## Ensuite

- [Publier et organiser vos photos](admin.md)
- [Changer l'apparence](themes.md)
- [Vendre des tirages](sales.md), en [éditions limitées](sales.md#éditions-limitées) si vous le souhaitez,
  et vos [livres photo](admin.md#livres-photo)
- [Tous les guides](guides.md)
