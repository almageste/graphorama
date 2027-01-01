# Publier depuis votre ordinateur : la commande `graphorama`

[English](../cli.md)

La commande `graphorama` prépare vos photos sur votre ordinateur, les envoie directement au stockage et les publie. Le serveur ne traite aucune image : la photo est en ligne dès la fin de l'envoi, sans redéploiement. Ses messages sont en anglais.

## Installer

Téléchargez le programme de la [dernière version](https://github.com/almageste/graphorama/releases/latest), ici sur un Mac récent :

```sh
curl -fsSLo graphorama https://github.com/almageste/graphorama/releases/latest/download/graphorama-darwin-arm64
chmod +x graphorama
sudo mv graphorama /usr/local/bin/
```

Remplacez `darwin-arm64` par `darwin-amd64` sur un Mac Intel, `linux-amd64` ou `linux-arm64` sous Linux. Sous Windows, téléchargez `graphorama-windows-amd64.exe`.

Ou, avec Go installé :

```sh
go install github.com/almageste/graphorama/cmd/graphorama@latest
```

## Configurer

Créez un jeton d'API sur le serveur, une fois :

```sh
graphorama-server token create mon-portable   # affiche le jeton une seule fois : gra_…
```

Puis renseignez l'adresse de la galerie et le jeton, dans l'environnement ou dans le fichier `~/.config/graphorama/env` (sous macOS : `~/Library/Application Support/graphorama/env`) :

```sh
GRAPHORAMA_URL=https://photos.example.fr
GRAPHORAMA_TOKEN=gra_…
```

Le jeton ne vaut que pour un portfolio. Il circule uniquement en https (http est accepté pour `localhost`). Réservez le fichier à votre compte (`chmod 600 ~/.config/graphorama/env`) : la commande prévient s'il est lisible par d'autres.

## Publier

```sh
graphorama push P1010234.jpg                 # une photo
graphorama push darktable_exported/          # toutes les images d'un dossier
graphorama push --hidden P1010234.jpg        # publiée masquée
graphorama push --logo logo.png P1010234.jpg # filigrane en image au lieu du texte
graphorama push --replace P1010234.jpg       # remplace l'image d'une photo existante, voir plus bas
graphorama push --new P1010234-nb.jpg        # deuxième version d'une photo déjà en ligne, voir plus bas
graphorama push -n darktable_exported/       # montre ce qui serait fait, sans rien changer
graphorama push --overwrite P1010234.jpg     # remplace sans demander les retouches faites dans l'admin
```

Pour chaque fichier (JPEG, TIFF 8 ou 16 bits, PNG, **en sRGB**), la commande :

1. lit les données de prise de vue (boîtier, objectif, focale, ouverture, vitesse, ISO, date) ;
2. redresse l'image selon son orientation et produit trois tailles web (480, 1 200 et 2 000 px) avec le filigrane du portfolio ;
3. produit le fichier d'impression pleine définition, sans filigrane, si la photo est en vente, et une copie privée en 2 000 px sans filigrane, pour [changer de filigrane](admin.md#filigrane) plus tard (sauf avec `--logo`) ;
4. retire **toutes** les métadonnées des fichiers produits : EXIF, coordonnées GPS, XMP ;
5. envoie les fichiers directement au stockage, puis crée ou met à jour la photo.

Avant de publier, le serveur relit l'en-tête de chaque fichier web, sans traiter l'image : un fichier plus grand que sa taille, ou qui porte encore des métadonnées, empêche la publication. Un original envoyé par erreur dans un emplacement web n'est donc jamais mis en ligne.

Relancer `push` sur la même photo la met à jour, sans doublon : l'identité de la photo est l'empreinte du fichier, ou le champ `id` du fichier de description. Avec un `id`, un nouvel export de la même photo met à jour la même fiche, et la commande l'indique : `(updated, new image)`. Si rien n'a changé, rien n'est envoyé.

Si l'`id` désigne déjà une photo dont la **date de prise de vue** ou les **proportions** diffèrent (fichier de description copié d'une autre photo, par exemple), rien n'est envoyé et la commande s'arrête sur cette photo, avec un message qui finit ainsi :

```
    nothing was sent; check the id in the description file, or run again with --replace to replace its image
```

Corrigez l'`id`, ou relancez avec `--replace` si vous voulez vraiment remplacer l'image (un recadrage en portrait, par exemple).

### Une photo déjà en ligne

Même sans `id`, `push` reconnaît une photo déjà en ligne :

- **le même fichier**, renommé ou déplacé : rien n'est envoyé. Sans fichier de description, la photo garde son titre, sa légende, ses tags, ses séries et ses formats en vente ;
- **le même fichier, avec un `id` ajouté** dans son fichier de description : l'`id` est rattaché à la photo en ligne ;
- **un nouvel export** : même original, ou même boîtier à la même seconde avec le même numéro de fichier, ou un autre contenu au même endroit d'un [dossier maître](#dossiers-maîtres). La commande demande quoi faire avant d'envoyer quoi que ce soit :

```
  ⚠ This photo seems to be online already:
    1. “Lac d'automne” (lac-d-automne): same original
  r: replace its image, n: publish a second version, s: skip (ra or na: same answer for the rest)
  Answer:
```

Répondez `r` pour remplacer l'image, `n` pour publier une deuxième version, `s` pour passer cette photo ; `ra` ou `na` valent pour tout le reste du lot.

Une deuxième version est une photo à part entière, par exemple un noir et blanc à côté de la version en couleur. Quand vous l'exportez de nouveau dans le même fichier, `push` propose de remplacer cette version seulement.

Pour une photo publiée avant l'[enregistrement des emplacements](#retrouver-où-sont-les-originaux), le numéro de fichier n'est pas connu. La commande prévient alors qu'il peut s'agir d'une autre vue de la même rafale, et pose la question à chaque fois, même après `ra` ou `na`. Il en va de même pour les noms qui contiennent plusieurs nombres, comme `IMG_1234-2048.jpg`.

Sans terminal, un nouvel export n'est pas envoyé : relancez avec `--replace` ou `--new`. `--replace` renvoie aussi une photo inchangée, après un changement de logo par exemple. Quand rien ne dit de quelle photo il s'agit, même `--replace` pose la question.

### Modifications faites dans l'admin

Le CLI et l'admin modifient la même photo, et aucun des deux n'a priorité. Si la photo a été modifiée dans l'admin depuis votre dernier envoi, et que le nouvel envoi remplacerait ces modifications (titre, légende, tags, séries, produits, mise en avant, visibilité), la commande les liste avant d'envoyer le moindre fichier et demande confirmation :

```
  ⚠ “Lac gelé” was changed in the admin since the last push. This push would replace:
    Title: “Lac de Gaube” → “Lac gelé”
    Tags: “Eau, Montagne” → “Eau, Hiver”
  Replace these values? [y/N]
```

Répondez `y` pour remplacer, ou reportez ces valeurs dans le fichier de description et relancez. Sans terminal (script, tâche planifiée), rien n'est remplacé : relancez avec `--overwrite`. Un envoi qui ne change rien de ce qui a été modifié dans l'admin passe sans question. Dans l'admin, l'avertissement est le même si un envoi du CLI a eu lieu pendant que la fiche était ouverte.

### Profils couleur

Les fichiers publiés sont lus comme du sRGB, l'espace des écrans et des labos en ligne. Une source munie d'un autre profil couleur (Adobe RGB, ProPhoto RGB, Display P3, CMJN) est refusée, car ses couleurs seraient fausses sur le site comme au tirage :

```
  ✗ P1010234.jpg: unsupported color profile: profile “Adobe RGB (1998)”; export the photo in sRGB
```

Dans darktable, choisissez « sRGB (web-safe) » comme profil de sortie dans le module d'export. Une source sans profil est supposée en sRGB ; les images en niveaux de gris sont acceptées.

## Décrire une photo

Un fichier YAML facultatif, à côté de l'export, donne le titre, la légende et le classement. Il s'appelle `P1010234.yaml` ou `P1010234.jpg.yaml` :

```yaml
id: lac-automne-2026          # identité stable, conseillée
title: Lac d'automne
caption: Brume du matin sur le **lac**.   # Markdown
tags: [lac, automne, brume]
series: [Alpes, Forêts]       # une photo peut figurer dans plusieurs séries
products: [Tirage A4]         # formats en vente, par leur nom dans le catalogue
featured: true                # mise en avant sur l'accueil
hidden: false
original: ../P1010234.RW2     # facultatif, voir « Archiver les originaux »
```

Une clé inconnue est une erreur, pour qu'une faute de frappe ne passe pas inaperçue. Sans fichier de description, le titre est tiré du nom du fichier. Les tags et les séries qui n'existent pas encore sont créés. Une série renommée dans l'admin est reconnue par son nouveau titre ou par son adresse.

## Tags suggérés par l'IA

Avec un fournisseur d'IA configuré, `push` demande à un modèle de vision de proposer 3 à 10 tags pour chaque photo. Le modèle reçoit une copie de 1 200 px **sans métadonnées ni filigrane**, jamais l'original ni le fichier d'impression, ainsi que la liste des tags du portfolio : il doit les réutiliser dès qu'ils conviennent.

```sh
GRAPHORAMA_AI_KEY=…        # clé Scaleway Generative APIs (hébergé en France), modèle Mistral Small 3.2
# une clé limitée à un projet Scaleway demande aussi l'adresse de ce projet :
# GRAPHORAMA_AI_URL=https://api.scaleway.ai/<identifiant du projet>/v1
# ou un modèle local avec Ollama, sans rien envoyer hors de la machine :
GRAPHORAMA_AI_URL=http://localhost:11434/v1
GRAPHORAMA_AI_MODEL=qwen2.5vl
GRAPHORAMA_AI_TIMEOUT=20s  # au-delà, la photo part sans suggestions
```

- Par défaut, les suggestions sont enregistrées **en attente** : la photo est publiée avec les seuls tags du fichier de description. Aucun tag proposé par l'IA n'est visible avant votre validation.
- `graphorama push --review` montre les suggestions avant publication. Répondez par les numéros à garder (`1 3`), `all`, ou Entrée pour aucun, et ajoutez vos propres tags avec `+` (`1 3 +Reflet`). Les suggestions écartées ne seront plus proposées pour cette photo. Une réponse invalide fait reposer la question (trois essais) ; sans réponse possible (pas de terminal, script, trois réponses invalides), rien n'est jugé : les suggestions restent en attente, comme sans `--review`, et la photo est publiée.
- `graphorama push --no-ai` publie sans demander de suggestions ; `GRAPHORAMA_AI=off` les coupe partout.
- `graphorama suggest <slug>…` ou `graphorama suggest --all` relance les suggestions sur des photos déjà en ligne, à partir de la taille web de 1 200 px (filigranée, car la source n'est plus disponible).
- Une panne, une clé refusée ou une réponse trop lente du fournisseur n'empêchent jamais la publication : la commande l'indique et continue.

Pour mesurer la qualité des suggestions sur vos propres photos (20 au plus, vocabulaire dans `vocabulary.txt`, un tag par ligne) :

```sh
GRAPHORAMA_AI_KEY=… GRAPHORAMA_AI_EVAL_DIR=~/Photos/selection go test -run TestLiveEval -v ./cmd/graphorama
```

## Archiver les originaux

`--archive` envoie aussi l'original (RAW) et ses fichiers XMP dans une archive froide, rangée par portfolio et par mois de prise de vue (`lou/2026/10/P1010234.RW2`). Un fichier déjà archivé à l'identique (même empreinte SHA-256) n'est pas renvoyé ; un XMP retouché est réarchivé, même si sa taille n'a pas changé. Dans un bucket, l'empreinte est gardée dans la métadonnée `x-amz-meta-sha256` ; un fichier déposé sans elle est renvoyé une fois. L'archive n'est jamais lue par la galerie, et un échec d'archivage n'empêche pas la publication.

Sans `original:` dans le fichier de description, la commande cherche un RAW du même nom (sans le suffixe de duplicata `_01` de darktable) dans le dossier de l'export, puis dans son dossier parent : c'est l'organisation par défaut de darktable (`darktable_exported/`).

L'archive est un dossier (disque externe, NAS) ou un bucket S3 en classe Glacier, avec des identifiants propres à la commande, jamais ceux du serveur :

```sh
GRAPHORAMA_ARCHIVE_DIR=/media/disque/archive
# ou bien
GRAPHORAMA_ARCHIVE_BUCKET=mes-originaux
GRAPHORAMA_ARCHIVE_ACCESS_KEY_ID=…
GRAPHORAMA_ARCHIVE_SECRET_ACCESS_KEY=…
GRAPHORAMA_ARCHIVE_REGION=fr-par                  # par défaut ; point d'accès Scaleway déduit
GRAPHORAMA_ARCHIVE_ENDPOINT=https://s3.fr-par.scw.cloud
GRAPHORAMA_ARCHIVE_STORAGE_CLASS=GLACIER          # par défaut
```

## Retrouver où sont les originaux

À chaque `push`, la galerie note où sont l'export et son original. Des mois plus tard, même avec le disque débranché :

```sh
graphorama where lac-d-automne   # par slug ou identifiant
```

```
“Lac d'automne” (lac-d-automne), pushed on 4 October 2026 at 18:12
Original
  Disque 2: 2026-10 Alpes/P1010234.RW2
    here: /media/lou/T5/2026-10 Alpes/P1010234.RW2
    checked on 2026-10-04
Export
  Disque 2: 2026-10 Alpes/darktable_exported/P1010234.jpg
    here: /media/lou/T5/2026-10 Alpes/darktable_exported/P1010234.jpg
    checked on 2026-10-04
```

Les mêmes emplacements sont dans l'administration, sur la page de la photo. Ils ne sont jamais sur le site.

L'original est, dans cet ordre :

1. le fichier indiqué par `original:` dans le fichier de description ;
2. un RAW du même nom, dans le dossier de l'export ou dans son dossier parent ;
3. une image du même nom dans le dossier parent, prise avec le même boîtier à la même seconde : pour qui photographie en JPEG ;
4. sinon, le fichier envoyé lui-même. La commande le dit : si l'original est ailleurs, indiquez-le avec `original:` et relancez `push`.

### Dossiers maîtres

Déclarez les dossiers où vous gardez vos photos, un par disque par exemple. Un emplacement est alors le nom du dossier et un chemin à l'intérieur, au lieu d'un chemin qui change d'un ordinateur à l'autre :

```sh
graphorama master add "Disque 2" /media/lou/T5   # autant que nécessaire
graphorama master list                           # photos dans chacun, branché ou non
graphorama master remove "Disque 2"              # l'oublie ; ses fichiers restent en place
```

`master add` crée un petit dossier caché, `.graphorama`, avec un identifiant : un disque est reconnu sous un autre nom ou sur un autre ordinateur. Les commandes y gardent aussi une copie des textes et des emplacements de vos photos en ligne, pour pouvoir [reconstruire la galerie](#reconstruire-la-galerie) un jour. Rien d'autre n'y est écrit, et vos photos ne sont jamais déplacées, modifiées ni supprimées.

- **Le disque est maintenant à un autre chemin** : relancez `master add` avec le nouveau chemin.
- **Le nouveau dossier est une copie** (un deuxième disque, un NAS) : `master add` trouve l'identifiant copié avec les photos et demande si le dossier a été déplacé (`m`) ou si c'est une copie (`c`). Une copie devient un dossier maître à part entière. Sans terminal, répondez avec `--moved` ou `--copy`.
- **« … is in its place »** : tout un disque a été copié sur un dossier déjà déclaré et a remplacé son identifiant. Relancez `master add` avec le nom et le chemin de ce dossier, et `--copy`.
- **Pour renommer un dossier maître** : `master add` avec le nouveau nom et le même dossier.

Un fichier envoyé depuis un autre endroit est noté avec son chemin complet. Les photos publiées avant l'existence de cette trace n'en ont pas : [`sync`](#après-un-tri-ou-un-déménagement) ou un nouvel envoi la crée.

### Après un tri ou un déménagement

```sh
graphorama sync      # regarde les disques branchés et corrige les emplacements
graphorama sync -n   # montre ce qui serait corrigé, sans rien changer
```

`sync` compare les photos en ligne aux dossiers maîtres branchés. La commande suit une photo déplacée ou renommée sur son disque, ajoute un deuxième emplacement quand elle trouve une copie, et retire un emplacement où le fichier n'est plus. Elle crée aussi la trace des photos publiées avant l'enregistrement des emplacements, quand elle retrouve exactement le fichier publié. Un disque débranché est laissé de côté, et ses emplacements sont gardés.

Après un déménagement vers un NAS : copiez les photos, déclarez le nouveau dossier avec `master add`, puis lancez `sync`. `where` donne le nouvel emplacement, et l'ancien tant que les fichiers y sont. Vous pouvez regrouper ainsi un ou plusieurs disques, chacun dans son dossier ou tous ensemble.

À la fin, `sync` compte les photos en ligne que contient chaque disque :

```
Photos online on each disk:
  Disque 1: 10 photo(s), 7 without another copy
  NAS: 3 photo(s), all with another copy
```

« Without another copy » veut dire que l'export ou l'original n'est connu sur aucun autre disque : ne vous séparez pas encore de celui-ci.

Dès qu'un nouveau disque, déclaré après un ancien, contient plus de la moitié de ses exports ou de ses originaux, `sync` le considère comme sa copie et nomme les photos concernées en cas de :

- **conflit** : un autre fichier est là où devrait être la copie d'une photo, par exemple parce que deux disques avaient un fichier au même chemin et que l'un a remplacé l'autre ;
- **photo introuvable** sur le nouveau disque ;
- **fichier de description** qui se retrouve à côté de l'image d'une autre photo : ses textes ne sont pas envoyés.

La comparaison se fait avec la trace : les anciens disques peuvent être débranchés. Elle ne connaît que les photos en ligne : comparez les autres fichiers avec votre outil de copie. `master remove` avertit aussi avant d'oublier le seul emplacement connu d'une photo.

La commande ne change jamais la galerie ni vos fichiers. À la fin, elle liste les photos dont l'export ou le fichier de description a changé depuis le dernier envoi, et celles dont les images manquent sur le serveur : envoyez-les avec `push`, ou toutes à la fois :

```sh
graphorama push --changed      # renvoie les photos modifiées
graphorama push --changed -n   # les montre d'abord
```

Ce qui a été [modifié dans l'admin](#modifications-faites-dans-ladmin) n'est toujours remplacé qu'après confirmation. Pour une image sans date de prise de vue, comme un scan, la commande demande avant de remplacer l'image, comme `push`. Si une photo a été exportée de nouveau sur un disque et son fichier de description modifié sur un autre, les deux sont envoyés.

Le premier passage peut être long sur un gros disque. Les suivants ne relisent que les fichiers qui ont changé.

### Reconstruire la galerie

Après la perte du serveur, ou une suppression par erreur, les dossiers maîtres suffisent pour remettre les photos en ligne :

```sh
graphorama push --missing -n   # liste les photos qui ne sont plus en ligne
graphorama push --missing      # les republie, après confirmation
```

Chaque `push` et chaque `sync` garde une copie de la trace sur les disques branchés : titre, légende, tags, séries, formats en vente, visibilité et adresse de chaque photo. `push --missing` retrouve les exports et les publie avec ces textes, pas avec ceux des fichiers de description.

- Une photo dont l'export est sur un disque débranché est listée avec le nom du disque. Branchez-le, puis relancez la commande.
- Une photo dont il ne reste que l'original est listée aussi : exportez-la de nouveau au même endroit. Graphorama ne développe pas les RAW.
- Si une autre image a pris le nom du fichier, rien n'est publié à sa place : la photo est listée avec le chemin.
- Un format qui n'est plus au catalogue est laissé de côté, et nommé : recréez d'abord le catalogue si vous vendez des tirages.
- Une photo supprimée volontairement est proposée aussi. Répondez `f` pour oublier toutes celles qui ne sont plus en ligne.
- Sur un nouveau serveur à une autre adresse, donnez l'ancienne : `graphorama push --missing --from https://ancien.example.com`. Les lancements suivants n'en ont plus besoin.

Les commandes des clients, le registre des éditions limitées, les artistes et les comptes ne sont pas sur les disques. Ils reviennent avec une [copie du serveur](maintain.md#sauvegarder), qui reste le meilleur moyen de tout récupérer.

## Gérer les photos en ligne

```sh
graphorama list                       # slug, état, titre, tags, séries, identifiant
graphorama hide lac-d-automne         # masque (par slug ou identifiant)
graphorama show lac-d-automne         # republie
graphorama delete lac-d-automne       # supprime la photo et ses fichiers, après confirmation
graphorama delete --yes lac-d-automne # sans confirmation
```

Une photo liée à des commandes ne peut pas être supprimée : masquez-la.

Masquer retire la photo des pages, des listes et du flux, mais pas ses images : quelqu'un qui a gardé leur adresse peut encore les ouvrir, et les navigateurs les gardent en cache. Ce sont des tailles web filigranées, jamais le fichier d'impression. Pour retirer les images, supprimez la photo.

## Copier le serveur ailleurs

Si la personne qui gère le serveur a mis en place des copies chiffrées hors du serveur :

```sh
graphorama backup            # fait une copie tout de suite et attend la fin
graphorama backup --status   # date et résultat de la dernière copie
```

La copie contient tout le serveur : photos, textes, comptes, commandes et réglages. Le même bouton est dans l'administration, dans *Réglages*. Sinon, la commande répond `no copy outside the server is set up` : voir [Sauvegarder](maintain.md#sauvegarder).
