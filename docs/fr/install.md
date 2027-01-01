# Installer votre galerie sur un serveur

[English](../install.md)

Ce guide met votre galerie en ligne à votre propre adresse, par exemple `photos.exemple.fr`, avec une
seule commande. Aucune connaissance en programmation n'est nécessaire : comptez une demi-heure,
surtout passée à attendre l'hébergeur et le nom de domaine.

## Ce qu'il vous faut

- **Un serveur** (souvent appelé VPS), loué au mois chez l'hébergeur de votre choix. Le plus petit
  avec 2 Go de mémoire suffit pour commencer. Choisissez le système **Ubuntu** ou **Debian**, et laissez ce serveur
  à Graphorama seul ;
- **de l'espace disque** pour vos photos : chaque photo en ligne prend environ 1 Mo, plus le fichier
  d'impression si vous vendez des tirages ;
- **un nom de domaine**, comme `exemple.fr`, acheté chez le bureau d'enregistrement de votre choix ;
- **un téléphone** avec une application d'authentification : Aegis, FreeOTP, Google Authenticator,
  1Password… Elle donne les codes qui protègent votre administration.

## 1. Louer le serveur

Commandez le serveur, avec Ubuntu ou Debian. L'hébergeur indique ensuite, sur son site ou par e-mail :

- l'**adresse IP** du serveur : quatre nombres comme `203.0.113.10` ;
- le **nom d'utilisateur** : souvent `root`, `ubuntu` ou `debian` ;
- le **mot de passe**, sauf si vous avez fourni une clé.

Si l'hébergeur propose un pare-feu, laissez passer les ports **22**, **80** et **443**.

## 2. Faire pointer le nom de domaine vers le serveur

Sur le site de votre bureau d'enregistrement, ouvrez les enregistrements DNS du domaine et
ajoutez-en un :

| Type | Nom | Valeur |
| --- | --- | --- |
| `A` | `photos` | l'adresse IP du serveur |

Cela donne `photos.exemple.fr`. Pour utiliser `exemple.fr` directement, le nom est `@`. Si un enregistrement
`A` ou `AAAA` du même nom existe déjà, remplacez-le. Le changement prend de quelques minutes à quelques
heures.

## 3. Se connecter au serveur

Ouvrez l'application **Terminal** (sous Windows : *Windows PowerShell*), puis tapez cette ligne avec votre nom
d'utilisateur et votre adresse IP :

```sh
ssh ubuntu@203.0.113.10
```

Répondez `yes` à la question sur l'authenticité du serveur, puis tapez le mot de passe. Rien ne
s'affiche pendant la frappe : c'est normal.

## 4. Installer

Copiez cette ligne, collez-la dans le terminal et appuyez sur Entrée :

```sh
curl -fsSL https://graphorama.app/install.sh | sudo bash
```

Elle demande d'abord la langue : répondez `fr`, et la suite s'affiche en français. Elle demande ensuite le
nom de domaine, le nom du site et votre adresse e-mail. Un nom écrit `Lou Martin · Photographies` affiche
« Photographies » en sous-titre.

Quelques minutes plus tard, elle affiche votre **mot de passe** et un **QR code**. Ils ne sont
affichés **qu'une seule fois** :

1. enregistrez le mot de passe dans un gestionnaire de mots de passe ;
2. scannez le QR code avec l'application d'authentification.

:::tip
Le site répond tout de suite en `https` : le certificat est obtenu, puis renouvelé, sans vous.
:::

### Vérifier d'abord l'installeur

Cette étape est facultative. La ligne ci-dessus fait confiance au site d'où elle télécharge. Pour
vérifier le fichier avant de le lancer, téléchargez-le depuis GitHub avec son empreinte, puis lancez-le
seulement si la troisième ligne répond `install.sh: OK` (ou `Réussi`) :

```sh
curl -fsSLO https://github.com/almageste/graphorama/releases/latest/download/install.sh
curl -fsSLO https://github.com/almageste/graphorama/releases/latest/download/SHA256SUMS
sha256sum --check --ignore-missing SHA256SUMS
sudo bash install.sh
```

Avec la [ligne de commande de GitHub](https://cli.github.com), vous pouvez aussi vérifier que le fichier
a été produit par ce projet : `gh attestation verify install.sh --repo almageste/graphorama`.

Les mises à jour suivantes vérifient l'empreinte d'elles-mêmes.

## 5. Se connecter à l'administration

Ouvrez `https://photos.exemple.fr/admin` dans votre navigateur, avec votre propre nom de domaine. Tapez
votre adresse e-mail et le mot de passe, puis le code à 6 chiffres de l'application.

![Les photos dans l'administration](images/admin-photos.webp)

## 6. Publier vos premières photos

1. Ouvrez **Envoi** et déposez vos photos sur la page.
2. Donnez-leur un titre, choisissez ou créez une série.
3. Appuyez sur **Publier**. Votre navigateur prépare les images : les originaux restent sur votre
   ordinateur, et le lieu de la prise de vue n'est jamais envoyé.

[En savoir plus sur l'envoi des photos](admin.md#envoyer-des-photos)

## 7. Personnaliser

Ouvrez **Apparence** : choisissez un style, puis ajustez les couleurs, les polices, le logo et les textes
de l'accueil. L'aperçu montre aussitôt le résultat, et vos visiteurs ne voient rien avant que vous
n'appuyiez sur **Publier**.

![L'éditeur d'apparence](images/appearance.webp)

[En savoir plus sur l'apparence](themes.md)

Dans **Réglages**, écrivez vos pages *À propos* et *Contact*, et choisissez le texte, la place et la
taille du [filigrane](admin.md#filigrane) de vos prochaines photos.

## Et ensuite

- [Mettre à jour, sauvegarder et restaurer](maintain.md) : deux commandes à connaître.
- [Vendre des tirages](sales.md), si vous le souhaitez.
- [Ajouter un autre site](portfolios.md) sur le même serveur.
- [Garder une page à vous](proxy.md) à la racine du domaine, avec la galerie dans un sous-dossier.

## En cas de problème

**« ne pointe encore vers aucun serveur »** : l'enregistrement DNS manque ou n'est pas encore connu
partout. Vérifiez-le chez votre bureau d'enregistrement, patientez, puis relancez la commande.

**« ne répond pas encore »** à la fin : le plus souvent, les ports 80 et 443 sont fermés dans le pare-feu
de l'hébergeur. Ouvrez-les : le certificat est redemandé tout seul, en quelques minutes.

**« un autre serveur web utilise déjà le port 80 ou 443 »** : le serveur héberge déjà un site. L'installateur
a besoin des deux ports : prenez un autre serveur, ou [placez la galerie derrière le serveur web que vous avez](proxy.md).

**« Docker est absent »** : le système n'est ni Debian ni Ubuntu. Réinstallez le serveur avec l'un des
deux, ou installez vous-même Docker avec son extension Compose.

**Téléphone perdu** : sur le serveur, `sudo graphorama-server user unlock` suivi de votre adresse
e-mail donne un code de secours. Si le mot de passe est perdu aussi, mettez `-new-password` avant
l'adresse. Voir [Téléphone perdu, mot de passe oublié](admin.md#téléphone-perdu-mot-de-passe-oublié).

**Pour tout le reste**, `sudo graphorama-server status` dit ce qui tourne, et `sudo graphorama-server logs`
montre les derniers messages. Joignez-les à un
[ticket sur GitHub](https://github.com/almageste/graphorama/issues), sans votre mot de passe.
