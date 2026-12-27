# Mettre à jour, sauvegarder et restaurer

[English](../maintain.md)

Ces commandes concernent une galerie [installée en une commande](install.md). Tapez-les sur le
serveur, une fois connecté avec `ssh`. Tout se trouve dans le dossier `/opt/graphorama`.

## Mettre à jour

```sh
sudo graphorama-server update
```

La base de données est d'abord sauvegardée, puis la dernière version est téléchargée et démarrée. Vos
photos, textes, comptes et réglages ne changent pas. Le site s'arrête quelques secondes. Si le fichier
téléchargé ne correspond pas à son empreinte publiée, la mise à jour s'arrête et rien ne change.

Pour rester sur une version donnée, écrivez son numéro dans `/opt/graphorama/.env`
(`GRAPHORAMA_VERSION=1.2.0`), puis lancez la mise à jour.

### Revenir à la version précédente

Si le site ne marche plus après une mise à jour, retrouvez le numéro de la version que vous aviez dans
la [liste des versions](https://github.com/almageste/graphorama/releases), écrivez-le dans
`/opt/graphorama/.env`, par exemple `GRAPHORAMA_VERSION=1.2.0`, puis relancez la mise à jour. Vos photos
restent en place. La base de données garde les changements faits par la version plus récente : si
l'ancienne refuse de démarrer avec elle, remettez une **sauvegarde complète** faite avant la mise à jour.

Avant une grosse mise à jour, faites donc une sauvegarde complète. Une fois le problème réglé, écrivez
de nouveau `latest`.

## Sauvegarder

La **base de données** (textes, comptes, commandes, apparence) est enregistrée chaque nuit dans
`/opt/graphorama/backups`, et gardée 14 jours. Les **photos** ne sont pas dans cette copie de nuit,
ni la clé `SECRETS_KEY` de `/opt/graphorama/settings.env`, qui chiffre dans la base les secrets des
applications d'authentification et les clés Stripe. Une sauvegarde complète contient les deux.

Une **sauvegarde complète**, avec les photos, tient en une commande :

```sh
sudo graphorama-server backup
```

Elle écrit un fichier comme `graphorama-20270115-101500.tar` dans le même dossier. Les sauvegardes
complètes ne sont jamais effacées à votre place, et chacune prend autant de place que toutes vos
photos : une fois copiées, supprimez les anciennes du serveur (`sudo rm`, avec le nom du fichier).

:::caution
Une sauvegarde qui reste sur le serveur est perdue avec lui. Copiez-la sur votre ordinateur, en
deux étapes.

Sur le serveur, déplacez-la dans votre dossier personnel :

```sh
sudo mv /opt/graphorama/backups/graphorama-20270115-101500.tar ~/graphorama.tar
sudo chown "$USER" ~/graphorama.tar
```

Puis, depuis un terminal **de votre ordinateur**, sous Windows, macOS ou Linux :

```sh
scp ubuntu@203.0.113.10:graphorama.tar .
```

Ce fichier contient vos comptes et vos commandes : gardez-le privé.
:::

Vérifiez que les deux fichiers ont la même taille, puis supprimez celui du serveur :
`rm ~/graphorama.tar`.

## Restaurer, ou changer de serveur

1. Sur un nouveau serveur, [installez Graphorama](install.md) avec le même nom de domaine.
2. Copiez-y la sauvegarde : `scp graphorama.tar ubuntu@203.0.113.20:`
3. Restaurez-la :

```sh
sudo graphorama-server restore graphorama.tar
```

La commande remplace tout le contenu du site, après une confirmation. Si le fichier est abîmé, rien
ne change. Connectez-vous avec les comptes de la sauvegarde.

## Réglages facultatifs

Les e-mails, la vente et les [tags suggérés par IA](admin.md#tags-suggérés-par-ia) se règlent dans
`/opt/graphorama/settings.env`, une ligne `NOM=valeur` par réglage. La liste complète est dans [.env.example](../../.env.example). Appliquez un changement avec :

```sh
sudo graphorama-server restart
```

:::caution
Ne changez pas et ne supprimez pas la ligne `SECRETS_KEY` : les codes des applications d'authentification ne
marcheraient plus et les commandes seraient suspendues. Si elle est perdue, `sudo graphorama-server user reset`
suivi de votre adresse e-mail rouvre votre compte ; saisissez ensuite à nouveau votre clé Stripe dans la page
*Paiement*.
:::

## Toutes les commandes

| Commande | Effet |
| --- | --- |
| `status` | état du site |
| `logs` | derniers messages (Ctrl+C pour arrêter) |
| `start`, `stop`, `restart` | démarrer ou arrêter le site |
| `update` | installer la dernière version |
| `backup`, `backup --database` | sauvegarde complète, ou base de données seule |
| `restore <fichier>` | remettre une sauvegarde complète |
| `portfolio …` | [plusieurs sites](portfolios.md) sur ce serveur |
| `user …`, `token …` | [comptes](admin.md#créer-un-compte) et [jetons d'accès](cli.md) |

Le serveur a aussi besoin de ses propres mises à jour : sur Debian et Ubuntu,
`sudo apt update && sudo apt upgrade` de temps en temps.
