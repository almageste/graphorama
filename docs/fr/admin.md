# Administration web

[English](../admin.md)

L'administration est à l'adresse `/admin` du site. Elle demande une adresse e-mail, un mot de
passe, puis le code à 6 chiffres d'une application d'authentification (Aegis, FreeOTP,
Google Authenticator, 1Password…).

## Première installation

`init` crée le premier site et le premier compte, administrateur de l'instance. La commande affiche
le mot de passe et un QR code à scanner avec l'application d'authentification, **une seule fois**.
Relancée, elle ne change rien.

```sh
graphorama-server init -name "Lou Martin · Photographies" -email lou@exemple.fr -language fr -hostname lou.exemple.fr
```

## Créer un compte

Les comptes se créent depuis la machine qui a accès à la base (variable `DATABASE_URL`) :

```sh
graphorama-server user create lou@exemple.fr
```

La commande affiche **une seule fois** :

- un mot de passe tiré au sort (24 caractères), à changer dans « Mon compte » après la première connexion ;
- le secret TOTP, à saisir dans l'application d'authentification (« saisir une clé ») ;
- un lien `otpauth://`, que la plupart des applications savent ouvrir directement.

Options : `-portfolio <slug>` pour un autre portfolio que le premier, `-role instance_admin`,
`-password-stdin` pour choisir le mot de passe (12 caractères au moins) au lieu d'en tirer un.
Si l'adresse a déjà un compte, elle est simplement ajoutée au portfolio ; sans `-role`,
elle garde le rôle qu'elle avait.

## Artistes

*Artistes* dans le menu liste les auteurs des photos. Sans artiste, le site n'affiche pas d'auteur.
Le premier que vous ajoutez est l'auteur par défaut : son nom apparaît sur la page de chaque photo
qui ne nomme personne. Sur un site partagé par plusieurs photographes, ajoutez les autres, puis
choisissez l'auteur sur la page de chaque photo dans l'administration. Une série peut mêler les
photos de plusieurs artistes.

L'adresse de réception est facultative et jamais publique. Les paiements arrivent tous sur le compte
Stripe du site : le partage entre les artistes vous revient.

## Envoyer des photos

*Envoi* dans le menu : déposez un lot de photos, donnez un titre à chacune, choisissez la série,
les tags et la visibilité du lot, puis *Publier*. Il n'y a aucun outil à installer.

Le navigateur prépare tout avant l'envoi : les données de prise de vue (appareil, objectif,
exposition, date), trois tailles réduites, le filigrane, le retrait des métadonnées. L'original
reste sur votre ordinateur et la position GPS n'est jamais envoyée. Si vous cochez des produits, un
fichier d'impression en pleine définition et sans métadonnées part aussi, vers le stockage privé.

- Le JPEG en pleine définition est le choix sûr. PNG et WebP passent partout ; HEIC seulement si le
  navigateur sait le lire (Safari). Les couleurs sont converties en sRGB.
- Gardez la page ouverte jusqu'à la fin. Une photo en échec se renvoie avec le même bouton.
- Une photo déjà sur le site est reconnue et laissée telle quelle, même si son fichier a changé de nom.
- L'archivage des originaux passe seulement par la [ligne de commande](cli.md).

Si les images sont dans des buckets S3, le navigateur y écrit directement : les deux buckets
doivent accepter les requêtes `PUT` venues de l'adresse du site (CORS), avec les en-têtes
`content-type` et `cache-control`. Par exemple :

```sh
aws s3api put-bucket-cors --bucket mon-bucket-web --cors-configuration '{"CORSRules": [{
  "AllowedOrigins": ["https://photos.exemple.fr"], "AllowedMethods": ["PUT"],
  "AllowedHeaders": ["content-type", "cache-control"], "MaxAgeSeconds": 3600}]}'
```

Les fichiers attendent sous `uploads/` jusqu'à la publication de la photo, puis ils en sont sortis et
effacés. Un envoi abandonné en route y laisse les siens : une règle sur les deux buckets les efface après
un jour.

```sh
aws s3api put-bucket-lifecycle-configuration --bucket mon-bucket-web --lifecycle-configuration '{"Rules": [{
  "ID": "unpublished-uploads", "Status": "Enabled", "Filter": {"Prefix": "uploads/"}, "Expiration": {"Days": 1}}]}'
```

La page d'une photo envoyée par la commande `graphorama` dit aussi où est son original, sur quel disque et dans quel dossier : voir [Retrouver où sont les originaux](cli.md#retrouver-où-sont-les-originaux). Personne d'autre ne le voit.

## Livres photo

*Livres* dans le menu contient vos livres photo. Vous mettez le livre en page dans votre logiciel ; sa
page, ici, réunit ce que voient les visiteurs et ce qu'il faut à l'imprimeur.

1. Créez le livre : titre, texte, format (« Couverture rigide, 21 × 28 cm, 60 pages ») et prix. Il reste masqué.
2. Ajoutez jusqu'à 12 images : la couverture d'abord, puis quelques pages. Le navigateur les réduit et y met
   le filigrane, comme pour les photos.
3. Ajoutez le PDF, 1 Go au plus. Le site vérifie qu'il s'ouvre et compte ses pages. Préférez le PDF/X-4, sans
   mot de passe. Il va dans le stockage privé : les visiteurs ne le voient jamais, et vous pouvez le
   télécharger à nouveau depuis cette page.
4. Choisissez qui l'imprime : vous, ou [Gelato](sales.md#livres-photo).
5. Reliez-le à une série, s'il la raconte : la page de la série montre alors le livre et mène à son achat.
   Une série peut avoir plusieurs livres, par exemple un souple et un rigide.
6. Cochez *Afficher le livre sur le site*, puis *En vente*, et enregistrez. *Livres* apparaît dans le menu du
   site dès qu'un livre est affiché. Un livre qui n'est pas en vente n'affiche pas de prix. Voir
   [comment un livre se vend](sales.md#livres-photo).

Avec des buckets S3, le PDF demande la même règle CORS que les fichiers d'impression, sur le bucket privé.

## Tags suggérés par IA

C'est une option, à régler sur le serveur. Sans elle, la page d'envoi ne suggère aucun tag et
n'envoie rien à une IA.

Avec elle, la page d'envoi montre une case *Suggérer des tags par IA*, cochée au départ. Une fois la
photo en ligne, l'IA suggère 3 à 10 tags, en reprenant les vôtres dès qu'ils conviennent. Ils vous
attendent dans *Suggestions* et sur la page de la photo : **aucun tag suggéré n'est publié avant
votre validation**.

- L'IA reçoit une copie de 1 200 px sans métadonnées : jamais l'original, le fichier d'impression ni
  la position.
- Si l'IA est en panne ou trop lente, la photo est en ligne quand même, sans suggestions.
- Gardez la page ouverte jusqu'à l'arrivée de la dernière suggestion.

Pour l'activer, ajoutez la clé d'un service d'IA aux réglages du serveur
([où les mettre](maintain.md#réglages-facultatifs)) :

```sh
GRAPHORAMA_AI_KEY=…
```

Le service par défaut est Scaleway Generative APIs, hébergé en France et payé à l'usage. Sa clé n'a
besoin que du droit `GenerativeApisModelAccess`. Si vous limitez la clé à un seul projet Scaleway, ce
qui est plus sûr, ajoutez aussi l'adresse de ce projet, sinon la clé est refusée (erreur 403) :

```sh
GRAPHORAMA_AI_URL=https://api.scaleway.ai/<identifiant du projet>/v1
```

Un autre
service compatible OpenAI se règle avec `GRAPHORAMA_AI_URL` et `GRAPHORAMA_AI_MODEL`. Un modèle
installé sur la même machine, comme Ollama, marche sans clé et n'envoie rien à l'extérieur, mais
seulement si Graphorama tourne sans Docker : dans un conteneur, il n'atteint pas le `localhost` de
la machine.

La ligne de commande a [ses propres réglages](cli.md#tags-suggérés-par-lia), sur votre ordinateur.

## Téléphone perdu, mot de passe oublié

**Vous changez de téléphone et avez encore l'ancien** : connectez-vous, puis *Mon compte* >
*Application d'authentification*. Tapez votre mot de passe : la page montre un QR code à scanner avec
le nouveau téléphone.

**Le téléphone est perdu** : la personne qui gère le serveur crée un code de secours.

```sh
graphorama-server user unlock lou@exemple.fr
```

La commande montre 6 chiffres, une seule fois. Connectez-vous avec votre mot de passe habituel, puis
tapez ces chiffres à la place du code de l'application. La page montre un QR code : scannez-le avec
une application d'authentification, tapez le code qu'elle donne, et vous voilà connecté. L'ancienne
application ne marche plus.

**Le mot de passe est perdu aussi** : ajoutez `-new-password`. La commande montre en plus un nouveau
mot de passe, à changer dans *Mon compte* une fois connecté.

Le code de secours marche **une seule fois**, pendant une heure, et meurt après 5 essais faux. Il ne
remplace jamais le mot de passe. Transmettez-le à la bonne personne par un moyen sûr, comme un appel.

`user reset <e-mail>` tire d'un coup un nouveau mot de passe et un nouveau secret pour l'application,
à saisir sans passer par l'admin, ferme toutes les sessions du compte et révoque les jetons d'API
qu'il a créés.
`user list` liste les comptes d'un portfolio, `user revoke <e-mail>` retire l'accès à ce
portfolio et révoque les jetons d'API que le compte y a créés, `user delete <e-mail>` supprime le
compte et ses jetons. Voir [Plusieurs sites sur un même serveur](portfolios.md).

### E-mails de connexion

Si le serveur sait [envoyer des e-mails](sales.md), chaque connexion en envoie un à l'adresse du compte,
avec la date et l'adresse IP. L'emploi d'un code de secours en envoie un différent. Si cette connexion ne
vient pas de vous, changez votre mot de passe dans *Mon compte* : cela ferme les autres sessions.

## Réglages, apparence et jetons

- **Réglages** : langue, noms de domaine (le premier est l'adresse principale ;
  celui par lequel vous êtes connecté ne peut pas être retiré, et sur un serveur qui
  accueille [plusieurs sites](portfolios.md), seul l'administrateur de l'instance peut en ajouter un), pages À propos et Contact en
  Markdown, [filigrane](#filigrane) des prochaines photos publiées, adresse pour les avis de commande. Si le serveur
  est copié ailleurs, la date de la dernière copie et un bouton pour en faire une tout de suite.
- **Apparence** : éditeur visuel avec aperçu en direct : styles prêts à l'emploi, couleurs, polices, logo,
  nom, textes de l'accueil,
  mises en page. Les essais attendent dans un brouillon jusqu'à la publication, qui peut être
  annulée. Voir [themes.md](themes.md).
- **Paiement** : le compte Stripe qui reçoit les ventes du site. Voir
  [Vendre des tirages](sales.md#connecter-votre-compte-stripe).
- **Impression** : le compte Gelato qui imprime les commandes sans intervention. Voir
  [Vendre des tirages](sales.md#imprimer-automatiquement-avec-gelato).
- **Jetons** : un jeton par ordinateur qui publie avec la commande `graphorama`, avec une durée
  de validité. Le jeton n'est affiché qu'une fois ; la liste montre sa dernière utilisation. Il
  appartient au compte qui le crée et cesse de marcher avec son accès. Un jeton créé sur le serveur
  avec `token create`, ou avant cette version, n'appartient à aucun compte : seul `token revoke`
  l'arrête.

### Filigrane

*Réglages > Filigrane* règle le texte, la place, l'opacité et la taille. 100 % est la taille normale, de 50 %
à 500 % ; un texte trop large pour la photo est réduit jusqu'à ce qu'il tienne.

Un filigrane dans un coin laisse la photo dégagée, mais se retire facilement en recadrant. **Répété sur toute
l'image**, il s'écrit partout en lignes inclinées : il en reste une partie quel que soit le recadrage. Une
opacité d'environ 25 % le garde discret.

Le réglage vaut pour les prochaines photos, envoyées depuis le navigateur ou avec la commande `graphorama`.
Mettez d'abord la commande à jour, car la version 1.3.0 et les précédentes ne connaissent pas la taille et
refusent le filigrane répété.

Pour les **photos déjà en ligne**, enregistrez le réglage, puis appuyez sur *Appliquer le filigrane à ces
photos* en bas de la page. Le serveur refait les trois tailles web, une photo après l'autre, sans en retirer
aucune du site. Les titres, les tags, la visibilité et les tirages ne changent pas.

Il part d'une copie de chaque photo en 2 000 px, sans filigrane ni métadonnées, envoyée en même temps que la
photo et gardée dans le stockage privé : aucune page ni aucun lien n'y donne accès. Les photos envoyées avant la
version 1.3.1, ou avec un logo (`--logo`), n'en ont pas. Renvoyez-les une fois avec [`push --replace`](cli.md).
Les images des [livres](#livres-photo) ne sont pas concernées : ajoutez-les à nouveau pour changer leur filigrane.

### Langue

*Réglages > Langue* choisit le français ou l'anglais pour la galerie, l'administration et les
e-mails du portfolio. Sans choix, c'est le français. Vos propres textes (titres, légendes, pages)
ne sont pas traduits. Un visiteur peut garder l'ancienne langue pendant une minute au plus, le
temps qu'une page reste dans le cache du navigateur.

## Sécurité

- Mots de passe hachés en Argon2id (19 Mio, 2 passes), jamais stockés en clair.
- Code TOTP obligatoire ; un code ne sert qu'une fois.
- Après 5 échecs en 15 minutes pour une adresse e-mail depuis un même réseau, ou 20 depuis un même
  réseau quelle que soit l'adresse, la connexion y est refusée pendant 15 minutes, même avec le bon
  mot de passe. Un réseau est une adresse IPv4 ou un /64 IPv6. Les échecs venus d'ailleurs ne vous
  bloquent pas. 20 codes faux pour un même compte, tous réseaux confondus, ferment aussi sa
  connexion pendant 15 minutes : il faut déjà avoir le mot de passe pour en arriver là, changez-le
  donc si cela se produit. Derrière [votre propre serveur web](proxy.md),
  mettre `BEHIND_PROXY=true` pour compter par visiteur.
- Session de 12 heures au plus, fermée après 2 heures d'inactivité, liée au portfolio de
  l'adresse du site. Cookie `HttpOnly`, `Secure`, `SameSite=Lax` (préfixe `__Host-` en https).
- Chaque formulaire porte un jeton propre à la session, et toute requête venue d'un autre site
  est refusée (en-têtes `Sec-Fetch-Site` et `Origin`).
- Changer de mot de passe ferme les autres sessions du compte.

Le secret TOTP est chiffré dans la base avec `SECRETS_KEY` ; sans ce réglage, il est stocké en clair. Protégez
les sauvegardes de la base comme les mots de passe.
