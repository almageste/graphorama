# Plusieurs sites sur un même serveur

[English](../portfolios.md)

Une installation peut accueillir plusieurs galeries : la vôtre, celle d'un proche, celles des membres
d'une association. Chacune a son nom de domaine, ses comptes, ses photos, son apparence et sa langue.
Rien d'une galerie n'apparaît dans une autre.

Ces commandes concernent une galerie [installée en une commande](install.md). Tapez-les sur le
serveur. Pour toute autre installation, utilisez les mêmes commandes sans `sudo`, là où
`DATABASE_URL` est définie.

## Ajouter un site

1. Faites pointer le nouveau nom de domaine vers le serveur, comme pour [le premier](install.md).
2. Sur le serveur :

```sh
sudo graphorama-server portfolio create -name "Photo-club" -hostname club.exemple.org -email club@exemple.org -language fr
```

La commande affiche le mot de passe et le QR code du nouveau compte, **une seule fois** :
transmettez-les en privé. Si l'adresse a déjà un compte sur ce serveur, elle garde son mot de passe et gère
désormais les deux sites.

3. Ouvrez `https://club.exemple.org`. Le certificat HTTPS est demandé à cette première visite : cela
   peut prendre quelques secondes.

On se connecte à chaque site à sa propre adresse, par exemple `https://club.exemple.org/admin`.

Si la commande répond que le premier site n'a pas encore de nom de domaine (« has no domain name
yet »), donnez-lui-en un : seul, il répond à toutes les adresses, ce qui n'est plus possible à deux.

```sh
sudo graphorama-server portfolio domain portfolio photos.exemple.fr
```

## Qui a accès à quoi

| Rôle | Accès |
| --- | --- |
| Administrateur de portfolio (`portfolio_admin`) | les sites auxquels son compte a été ajouté |
| Administrateur de l'instance (`instance_admin`) | tous les sites du serveur, avec le même compte |

Le compte créé par l'installation administre l'instance ; ceux des sites que vous ajoutez administrent
leur portfolio. Ajouter un site et choisir qui le gère se fait seulement sur le serveur.

```sh
sudo graphorama-server portfolio list
sudo graphorama-server user list -portfolio club-exemple-org
sudo graphorama-server user create -portfolio club-exemple-org quelquun@exemple.org
sudo graphorama-server user revoke -portfolio club-exemple-org quelquun@exemple.org
```

`revoke` retire aussitôt l'accès à un site et révoque les jetons d'API que le compte y a créés. La commande est refusée pour une personne qui administre
l'instance, car ce rôle ouvre tous les sites, et pour la dernière à l'administrer. `user delete` supprime
le compte de tout le serveur.

## Changer de nom de domaine

Dans les *Réglages* du site, ou sur le serveur. La commande remplace toute la liste ; le premier nom est
l'adresse principale. Sur un serveur qui accueille plusieurs sites, la page *Réglages* ne laisse que
l'administrateur de l'instance ajouter un nom ; l'administrateur d'un portfolio peut toujours en retirer un
ou changer leur ordre.

```sh
sudo graphorama-server portfolio domain club-exemple-org www.club.exemple.org club.exemple.org
```

## Supprimer un site

Pour un site créé par erreur, ou fermé :

```sh
sudo graphorama-server portfolio delete club-exemple-org
```

Le site ne doit plus contenir de photo : supprimez-les d'abord dans son administration. Un site avec des
commandes est gardé, tout comme le seul site d'un serveur. Il n'y a pas de retour possible, sauf par une
sauvegarde.

## Ce que les sites partagent

- **Le serveur** : son disque, ses mises à jour, ses sauvegardes. Une restauration remet tous les sites.
- **Les pays de livraison** des tirages.
- **L'adresse d'envoi** des e-mails.

**Les paiements ne sont pas partagés** : chaque site est payé sur son propre compte Stripe, connecté dans sa
page *Paiement*. Un compte réglé sur le serveur avec `STRIPE_SECRET_KEY` ne sert que le premier site. Voir
[Vendre des tirages](sales.md#connecter-votre-compte-stripe).

Avec des images dans des buckets S3, autorisez chaque nom de domaine à y envoyer des fichiers : voir
[Envoyer des photos](admin.md#envoyer-des-photos).
