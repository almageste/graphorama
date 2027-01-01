# Référence de l'API

[English](../api.md)

Une API JSON sur HTTP pour publier et gérer les photos d'un site depuis un programme : un module d'export, un
script, une synchronisation avec un autre outil. La [commande `graphorama`](cli.md) n'utilise rien d'autre.

Elle couvre les photos, l'emplacement de leurs originaux, les tags et les copies du serveur. Les commandes, les éditions limitées, les
livres photo, les frais de port, les artistes, l'apparence et les réglages ne sont que dans l'administration.

:::caution[Attention]
L'API n'a pas encore de numéro de version. Une nouvelle version de Graphorama peut la changer ; les notes de
version le diront.
:::

## Authentification

Créez un jeton dans l'administration, page *Jetons*. Il commence par `gra_` et n'est affiché qu'une fois.
Envoyez-le avec chaque requête :

```sh
export GRAPHORAMA=https://photos.example.com
export TOKEN=gra_…

curl -H "Authorization: Bearer $TOKEN" $GRAPHORAMA/api/portfolio
```

Un jeton ouvre **un seul site**, celui où il a été créé, par l'adresse de ce site. Il donne le droit de
publier et de supprimer : gardez-le comme un mot de passe. Si la galerie vit dans un sous-dossier, l'API
aussi : `https://example.com/gallery/api/portfolio`.

## Conventions

- Les corps sont en JSON, 1 Mio au plus. Un champ inconnu est une erreur, pour qu'une faute de frappe ne
  passe pas inaperçue.
- Les dates suivent la RFC 3339 : `2026-09-12T06:30:00Z`.
- `{ref}` est l'identifiant d'une photo ou son `slug`, la fin de son adresse.
- Une erreur est un statut et un message en anglais : `{"error": "photo not found"}`.

| Statut | Sens |
| --- | --- |
| `400` | Le corps n'est pas du JSON valide, ou a un champ inconnu |
| `401` | Le jeton est absent, inconnu, révoqué, expiré, ou celui d'un autre site |
| `404` | La photo ou la route n'existe pas |
| `409` | La demande contredit ce qui est déjà là : voir [Conflits](#conflits) |
| `422` | Les valeurs sont refusées : titre vide, état inconnu, fichier manquant… |

## Publier une photo

Une publication se fait en trois étapes. Le serveur ne redimensionne jamais une image : vous envoyez des
fichiers prêts.

### 1. Préparer les fichiers

Faites un JPEG par largeur de `web_widths` (480, 1200 et 2000 pixels), sans celles qui dépassent votre photo.
En dessous de 480 pixels, envoyez un seul fichier, à la largeur 480. Chacun doit être :

- en sRGB, et **sans aucune métadonnée** : ni EXIF, ni XMP, ni profil de couleur ;
- aux mêmes proportions que la photo, et de 12 Mo au plus ;
- marqué du filigrane par vos soins, si vous en voulez un : `GET /api/portfolio` donne le texte, la position,
  l'opacité et la taille réglés pour le site (`size` est un multiple de la taille normale, de 0.5 à 5). La
  position `repeated` couvre toute l'image.

Pour vendre des tirages de la photo, ajoutez un JPEG en pleine définition, sans filigrane. Il reste privé.

Pour que le site puisse changer le filigrane plus tard, ajoutez aussi une copie sans filigrane, aussi large que
le plus grand fichier web, sans métadonnées et de 32 Mo au plus. Elle reste privée elle aussi.

### 2. Les envoyer

`POST /api/uploads/presign`

```sh
curl -H "Authorization: Bearer $TOKEN" $GRAPHORAMA/api/uploads/presign \
  -d '{"widths": [480, 1200, 2000], "print": false}'
```

```json
{
  "web_key_prefix": "uploads/5fb1ca97…/0a7a74c0…",
  "web": {
    "480": {
      "url": "/uploads/web/uploads/5fb1ca97…/0a7a74c0…/480.jpg?expires=1798379954&signature=VjCO…",
      "method": "PUT",
      "headers": {"Content-Type": "image/jpeg"}
    }
  },
  "print_key": "",
  "print": null,
  "expires_in": 900
}
```

`web` a une entrée par largeur demandée. Envoyez chaque fichier à son `url`, avec cette méthode et exactement
ces en-têtes, sans votre jeton. Si le serveur range lui-même les fichiers, comme ici, l'adresse est relative
au site ; avec un stockage S3, c'est une adresse complète. Elle est valable `expires_in` secondes.

```sh
curl -X PUT -H "Content-Type: image/jpeg" --data-binary @480.jpg "$GRAPHORAMA/uploads/web/…"
```

Avec `"print": true`, la réponse contient aussi `print_key` et `print`, pour le fichier d'impression.
Avec `"clean": true`, elle contient `clean_key` et `clean`, pour la copie sans filigrane (serveurs qui annoncent
`"keeps_clean": true` dans `GET /api/portfolio`).

Deux champs facultatifs vérifient, avant tout envoi, que vous n'allez pas remplacer une autre photo : `image`
(`source_hash`, `source_digest`, `taken_at`, `width`, `height`) et `replace`. Ils ont le même sens que plus
bas.

### 3. Publier

`POST /api/photos`

```sh
curl -H "Authorization: Bearer $TOKEN" $GRAPHORAMA/api/photos -d '{
  "source_hash": "jetee-2026",
  "title": "La jetée à midi",
  "width": 2000, "height": 1125,
  "web_key_prefix": "uploads/5fb1ca97…/0a7a74c0…",
  "tags": ["mer"],
  "series": ["Au bord"]
}'
```

La photo est en ligne dès la réponse : `201` si elle est nouvelle, `200` si elle a été mise à jour.

```json
{"created": true, "replaced": false, "photo": {"slug": "la-jetee-a-midi", "status": "published", "…": "…"}}
```

| Champ | | |
| --- | --- | --- |
| `source_hash` | obligatoire | Identité de la photo, choisie par vous, 200 caractères au plus. La même valeur met la photo à jour |
| `title` | obligatoire | 200 caractères au plus |
| `width`, `height` | obligatoires | Taille de l'original en pixels, une fois redressé |
| `web_key_prefix` | obligatoire | Donné à l'étape 2 |
| `print_key` | | Donné à l'étape 2, pour une photo en vente |
| `clean_key` | | Donné à l'étape 2, pour la copie sans filigrane. Sans lui, la photo perd celle qu'elle avait |
| `products` | | Formats proposés, par leur nom dans le catalogue. Demande un fichier d'impression. Un tirage d'art numéroté n'apparaît sur le site qu'une fois son [édition](sales.md#éditions-limitées) créée dans l'administration |
| `slug` | | Fin de l'adresse. Par défaut, tirée du titre puis conservée |
| `caption_md` | | Légende, en Markdown |
| `taken_at` | | Date de la prise de vue |
| `technical` | | `camera`, `lens`, `focal_mm`, `aperture`, `shutter`, `iso` |
| `tags`, `series` | | Des noms. Ceux qui n'existent pas sont créés |
| `featured` | | `true` pour la montrer à l'accueil |
| `status` | | `published` (par défaut pour une nouvelle photo), `hidden` ou `draft` |
| `source_digest` | | Empreinte du fichier source, pour remarquer que l'image a changé |
| `replace` | | `true` pour accepter une image qui ressemble à une autre photo |
| `overwrite` | | `true` pour remplacer des modifications faites ailleurs |
| `photo_id` | | Photo à mettre à jour, quand `source_hash` n'est pas son identité : voir [Reconnaître une photo](#reconnaître-une-photo). Elle prend cette nouvelle identité |
| `keep_texts` | | `true` pour garder le titre, la légende, les tags, les séries et les produits d'une photo existante |

Lors d'une mise à jour, la requête décrit toute la photo : sans `tags`, `series`, `products` ou `caption_md`,
ils sont vidés. Pour changer une seule valeur, utilisez [`PATCH`](#modifier-une-photo).

### Conflits

`POST /api/photos` répond `409` plutôt que de perdre quelque chose :

- **La photo a été modifiée depuis votre dernière publication**, dans l'administration par exemple, et la
  vôtre effacerait ce changement. La réponse liste les `changes`. Renvoyez avec `"overwrite": true` pour
  confirmer.
- **L'image ressemble à une autre photo** : même `source_hash`, mais une autre date de prise de vue ou
  d'autres proportions. Renvoyez avec `"replace": true` si c'est voulu.

Pour connaître les changements en jeu sans rien envoyer :

`POST /api/photos/conflicts`, avec le même corps, répond

```json
{"changes": [{"field": "Title", "current": "La jetée à midi", "new": "Vieille jetée"}]}
```

### Reconnaître une photo

Pour éviter un doublon quand l'identité a changé, demandez avant d'envoyer quoi que ce soit :

`POST /api/photos/matches`, avec le même corps qu'une publication et, si vous les connaissez, `original_digest`,
`names` (noms de l'export et de son original), `master` et `path` (emplacement de l'export, voir
[Où sont les originaux](#où-sont-les-originaux)), répond

```json
{"matches": [{"reason": "original", "certain": true, "unchanged": false, "photo": {"slug": "la-jetee-a-midi", "…": "…"}}]}
```

`reason` vaut `identity` (même `source_hash`), `file` (même `source_digest`), `original`, `shot` (même boîtier,
même seconde) ou `place`. `certain` vaut `false` s'il peut s'agir d'une autre vue de la même rafale. `unchanged` dit
que publier ne changerait rien. Pour mettre la photo à jour, publiez avec son `id` dans `photo_id`.

## Lire

### Le site

`GET /api/portfolio`

```json
{
  "slug": "portfolio", "name": "Lou Martin · Photographies", "url": "https://photos.example.com",
  "locale": "fr", "web_widths": [480, 1200, 2000],
  "watermark": {"text": "© Lou Martin · Photographies", "position": "bottom-right", "opacity": 0.5, "size": 1}, "keeps_clean": true,
  "products": ["30 × 45 cm", "A4"]
}
```

### Les photos

`GET /api/photos` liste toutes les photos, même masquées, les plus récentes d'abord : `{"photos": […]}`.

`GET /api/photos/{ref}` donne une photo :

```json
{
  "id": "7ac15a88-eac0-4613-b379-8155f33b4689",
  "slug": "lac-immobile", "title": "Lac immobile", "caption_md": "Quatre minutes avant le retour du vent.",
  "status": "published", "featured": true, "for_sale": true,
  "source_hash": "lac-immobile-2026", "taken_at": "2026-09-12T00:00:00Z",
  "width": 2000, "height": 1250,
  "technical": {"camera": "Camera One", "lens": "24-200 mm f/4", "focal_mm": 24, "aperture": 11, "shutter": "2", "iso": 100},
  "tags": ["lac", "montagne"], "series": ["Haut pays"],
  "url": "https://photos.example.com/photos/lac-immobile",
  "image_url": "https://photos.example.com/media/…/1200.jpg",
  "web_key_prefix": "…",
  "created_at": "2026-12-27T13:42:45Z", "updated_at": "2026-12-27T13:43:45Z"
}
```

Les valeurs facultatives vides sont omises. `for_sale` dit que la photo a un fichier d'impression. Aucune
route ne donne accès à ce fichier.

### Les tags

`GET /api/tags` liste les tags du site : `{"tags": [{"slug": "foret", "label": "Forêt"}]}`.

## Modifier une photo

`PATCH /api/photos/{ref}` ne change que les champs envoyés, parmi `title`, `caption_md`, `status`,
`featured`, `tags` et `series`, et répond avec la photo. Une liste remplace la précédente.

```sh
curl -X PATCH -H "Authorization: Bearer $TOKEN" $GRAPHORAMA/api/photos/la-jetee-a-midi \
  -d '{"status": "hidden", "tags": ["mer", "hiver"]}'
```

Aucune confirmation n'est demandée : le dernier changement l'emporte.

## Supprimer une photo

`DELETE /api/photos/{ref}` supprime la photo et ses fichiers, et répond `204`. C'est définitif. Une photo déjà
commandée ne peut pas être supprimée (`409`) : masquez-la plutôt.

## Où sont les originaux

Les disques et les dossiers d'où viennent les photos, pour le photographe seulement : rien n'en paraît sur le
site.

`PUT /api/photos/{ref}/source` note les emplacements d'une photo, et répond `204` :

```json
{
  "export_digest": "sha256:9f2c…", "original_digest": "sha256:41d7…",
  "locations": [
    {"kind": "original", "master": "0b0c6c1e-…", "path": "2026-10 Alpes/P1010234.RW2"},
    {"kind": "export", "path": "/home/lou/exports/P1010234.jpg"}
  ]
}
```

`kind` vaut `original` ou `export`. `path` est relatif au dossier maître, ou absolu sans `master`. Si le fichier
envoyé est l'original, les deux empreintes sont les mêmes. `spec_digest`, facultatif, est celle de son fichier de description. Les autres emplacements déjà connus des mêmes
fichiers sont gardés. Un emplacement est noté comme vu maintenant, sauf si vous donnez son
`checked_at`, et la photo comme envoyée maintenant, sauf si vous donnez `pushed_at`.

`GET /api/photos/{ref}/source` donne la `photo` et sa `source`, avec la date de l'envoi et, pour chaque
emplacement, `master_name` et `checked_at`. Elle répond `404` si rien n'a été noté.

`GET /api/sources` liste toutes les photos avec leur `source` (ou `null`) et leurs `products`. Avec `?files=1`, plus
long, `files_missing` dit si une image manque sur le serveur.

`PUT /api/sources/locations` remplace les emplacements de plusieurs photos après une vérification des disques. Le
corps est `{"photos": [{"photo": "<id>", …}]}`, chacune avec les mêmes champs que ci-dessus. Mettez
`"checked": true` sur les emplacements que vous venez de voir ; les autres gardent leur date. La réponse donne la
raison pour chaque photo qui n'a pas été corrigée, par exemple parce qu'elle a été publiée de nouveau entre-temps :
`{"errors": {"<id>": "…"}}`.

Un dossier maître est un disque ou un dossier où sont gardés des originaux :

- `GET /api/masters` les liste, avec le nombre de `photos` dans chacun.
- `PUT /api/masters/{id}` avec `{"name": "Disque 2"}` en crée un, sous un identifiant que vous choisissez, ou le
  renomme.
- `DELETE /api/masters/{id}` l'oublie avec les emplacements qu'il contient, et répond `204`.

## Suggérer des tags

Pour un programme qui reconnaît ce que montre une photo. Une suggestion n'est pas visible sur le site avant
que le photographe l'accepte dans l'administration.

`POST /api/photos/{ref}/suggestions`

```json
{"provider": "mon-outil", "model": "v1", "suggestions": [{"label": "Horizon", "confidence": 0.9}]}
```

`confidence` va de 0 à 1. La réponse, `201`, donne le nombre `saved` et les `suggestions`. Un tag que le
photographe a déjà refusé pour cette photo n'est plus suggéré.

`GET /api/photos/{ref}/suggestions` les liste, avec leur `status` : `pending`, `accepted` ou `rejected`.

## Copier le serveur

Ces deux routes n'existent que si la personne qui tient le serveur a mis en place des copies à l'extérieur
(sinon `404`).

- `GET /api/backup` donne la dernière copie : `{"state": "done", "at": "…", "last_success": "…"}`. `state`
  vaut `requested`, `running`, `done` ou `failed`.
- `POST /api/backup` demande une copie maintenant et répond `202`, ou `409` juste après une autre.

## Webhooks

`/webhooks/stripe` et `/webhooks/gelato` reçoivent les notifications de ces services et vérifient leur
signature. Ils ne sont pas destinés à d'autres programmes, et Graphorama n'envoie aucun webhook de son côté.
