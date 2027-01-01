# Architecture

[English](../architecture.md)

Graphorama est un seul programme en Go et une base PostgreSQL. Il produit ses pages sur le serveur, garde ses
fichiers sur le disque ou dans un stockage S3, et ne parle à des services extérieurs que s'ils sont
configurés.

## Les trois couches

![Les trois couches : les entrées appellent les cas d'usage, qui contiennent les règles métier et ne joignent les services extérieurs que par des ports. Un adaptateur branche chaque service sur son port.](images/layers.svg)

- **Règles métier** (`internal/domain`) : photos, artistes, séries, tags, produits, éditions limitées,
  livres, frais de port, commandes, sites. Ce paquet n'importe que la bibliothèque standard.
- **Cas d'usage** (`internal/app`) : publier une photo, passer une commande, accepter un tag suggéré… Un
  fichier chacun. Ils ne connaissent que les règles métier et les **ports** : des interfaces Go, toutes dans
  [`internal/app/ports.go`](../../internal/app/ports.go) et les fichiers voisins.
- **Adaptateurs** (`internal/adapters`) : un paquet par service extérieur. Chacun réalise un port, et reste
  le seul endroit qui importe la bibliothèque de son service.

Les entrées (`internal/web` et `cmd/graphorama`) traduisent une demande en appel d'un cas d'usage, et son
résultat en page, en réponse JSON ou en ligne dans le terminal. Le choix des adaptateurs, d'après la
configuration, se fait à un seul endroit : `cmd/server`.

C'est l'*architecture hexagonale*. Ce n'est pas qu'une convention : `internal/archtest` lit les imports de
chaque paquet, et les tests échouent si une couche va chercher là où elle ne doit pas.

## Chaque intégration est facultative

| Port | Adaptateurs | Sans lui |
| --- | --- | --- |
| Base de données | PostgreSQL | obligatoire |
| `PublicFileStore`, `PrivateFileStore` | disque local, S3 | disque local |
| `PaymentProvider` | Stripe | pas de bouton d'achat |
| `PrintProvider` | Gelato | le photographe commande les tirages |
| `Mailer` | SMTP | les messages vont dans le journal |
| `TagSuggester` | tout service compatible OpenAI, Ollama | tags saisis à la main |
| `ArchiveStore` | dossier, S3 | pas d'archive des originaux |

Une intégration à moitié configurée, comme une clé sans son secret, arrête le serveur au démarrage avec un
message qui dit quoi corriger.

## Ce qui se passe quand une photo est publiée

1. Le navigateur, ou la commande `graphorama`, prépare les fichiers sur l'ordinateur du photographe : trois
   tailles web avec le filigrane, sans métadonnées, une copie privée sans filigrane (pour en changer plus tard) et un fichier d'impression si la photo est en vente.
2. Il demande au serveur des adresses d'envoi. Elles sont signées, valables 15 minutes, et n'écrivent que
   dans une zone d'attente.
3. Il envoie les fichiers directement au stockage.
4. Il demande au serveur de publier. Le serveur lit chaque fichier web du début à la fin et refuse ceux qui
   portent des métadonnées ou qui sont trop grands. Il déplace ensuite les fichiers à leur place définitive
   et enregistre la photo.

Le serveur ne redimensionne jamais une image : c'est ce qui lui permet de tourner sur la plus petite machine.

## Ce qui se passe quand un tirage ou un livre est commandé

1. Le serveur calcule le montant d'après son propre catalogue, frais de port compris, et ouvre une page de
   paiement chez Stripe. Un tirage en édition limitée est réservé jusqu'à l'expiration de cette page.
2. Stripe appelle le webhook. Le serveur vérifie la signature et enregistre la commande. Le même appel reçu
   deux fois ne donne qu'une commande. Un tirage limité reçoit son numéro à ce moment, le plus petit
   disponible : la base refuse de donner deux fois le même.
3. Si Gelato est connecté, la commande lui est envoyée avec une adresse signée du fichier d'impression, ou
   du PDF du livre, comme brouillon à confirmer, sauf si le photographe en a décidé autrement. Ses notifications font ensuite
   avancer la commande. Un tirage limité part chez l'auteur de la photo, qui le signe et l'expédie.

## Les règles qui protègent les photos

- **Deux zones de stockage.** `web` est publique : des fichiers réduits, avec filigrane, sans métadonnées.
  `print` est privée et ne se lit que par une adresse signée, valable 15 minutes au plus.
- **Un site n'en voit jamais un autre.** Chaque table métier a un `portfolio_id`, chaque requête filtre
  dessus, et les clés étrangères l'incluent : la base elle-même refuse une référence à une photo d'un autre
  site.
- **Les thèmes n'atteignent pas les données.** Les gabarits reçoivent des valeurs prêtes à afficher, jamais
  un accès à la base. Le CSS personnalisé est analysé et réécrit avant d'être servi.
- **Aucun secret en clair.** Les mots de passe sont hachés avec Argon2id, les jetons d'API sont stockés sous
  forme d'empreintes. Avec `SECRETS_KEY`, que l'installateur renseigne, les clés gardées en base sont
  chiffrées.

## Se repérer dans le code

```
cmd/server/             serveur : configuration, choix des adaptateurs, commandes (user, token…)
cmd/graphorama/         commande qui publie depuis l'ordinateur du photographe
internal/domain/        règles métier
internal/app/           cas d'usage et ports
internal/app/memory/    version en mémoire de chaque adaptateur, pour les tests
internal/adapters/      un paquet par service extérieur
internal/contracttest/  tests que tout adaptateur d'un port doit passer
internal/web/           pages, administration, API HTTP, webhooks
internal/config/        variables d'environnement
themes/default/         gabarits, styles et traductions du thème par défaut
docs/, site/            cette documentation, et ce qui en fait graphorama.app
```

Pour suivre une fonction de bout en bout, partez de sa route dans `internal/web`, puis ouvrez le cas d'usage
qu'elle appelle. La publication, par exemple, va de `api.go` à `internal/app/publish_photo.go`.

## Ajouter un adaptateur

Pour prendre en charge un autre service de paiement, par exemple :

1. écrivez dans `internal/adapters/` un paquet qui réalise `PaymentProvider` ;
2. passez-lui les tests communs de ce port, dans `internal/contracttest` : ils disent ce qu'en attend le
   reste du code ;
3. ajoutez sa règle d'import à `internal/archtest` ;
4. lisez ses réglages dans `internal/config`, documentez-les dans `.env.example`, et choisissez-le dans
   `cmd/server`.

Les cas d'usage et les gabarits ne changent pas. Pour un nouveau port, écrivez aussi la version en mémoire
dans `internal/app/memory`.

## Aller plus loin

Le [cahier des charges](../../SPEC.md) (en anglais) liste chaque exigence, avec les identifiants (`F-22`,
`S-01`…) cités dans le code et les commits. La [référence de l'API](api.md) décrit les routes ouvertes à
d'autres programmes.
