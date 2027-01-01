# API reference

[Français](fr/api.md)

A JSON API over HTTP to publish and manage the photos of a site from a program: an export plugin, a script,
a sync with another tool. The [`graphorama` command](cli.md) uses nothing else.

It covers photos, where their originals are, tags and copies of the server. Orders, limited editions, photo books, shipping costs, artists,
appearance and settings are only in the administration.

:::caution
The API has no version number yet. A release may change it; the release notes will say so.
:::

## Authentication

Create a token in the administration, under *Tokens*. It starts with `gra_` and is shown only once. Send it
with each request:

```sh
export GRAPHORAMA=https://photos.example.com
export TOKEN=gra_…

curl -H "Authorization: Bearer $TOKEN" $GRAPHORAMA/api/portfolio
```

A token opens **one site**, the one it was created on, through the address of that site. It gives the right
to publish and to delete: keep it like a password. If the gallery lives in a subfolder, the API does too:
`https://example.com/gallery/api/portfolio`.

## Conventions

- Bodies are JSON, 1 MiB at most. An unknown field is an error, so that a typo does not go unnoticed.
- Dates follow RFC 3339: `2026-09-12T06:30:00Z`.
- `{ref}` is the identifier of a photo or its `slug`, the last part of its address.
- An error is a status and a message in English: `{"error": "photo not found"}`.

| Status | Meaning |
| --- | --- |
| `400` | The body is not valid JSON, or has an unknown field |
| `401` | The token is missing, unknown, revoked, expired, or of another site |
| `404` | The photo or the route does not exist |
| `409` | The request conflicts with what is already there: see [Conflicts](#conflicts) |
| `422` | The values are refused: empty title, unknown status, missing file… |

## Publish a photo

A publication takes three steps. The server never resizes an image: you send files that are ready.

### 1. Prepare the files

Make one JPEG per width listed in `web_widths` (480, 1200 and 2000 pixels), leaving out those wider than your
photo. Below 480 pixels, send a single file, under the width 480. Each one must be:

- in sRGB, and **without any metadata**: no EXIF, no XMP, no color profile;
- of the same proportions as the photo, and 12 MB at most;
- watermarked by you, if you want it to be: `GET /api/portfolio` gives the text, the position, the
  opacity and the size set for the site (`size` is a multiple of the normal size, from 0.5 to 5). The position
  `repeated` covers the whole image.

To sell prints of the photo, add a JPEG in full definition, without a watermark. It stays private.

To let the site change the watermark later, also add a copy without a watermark, as wide as the largest web
file, without metadata and 32 MB at most. It stays private too.

### 2. Send them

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

`web` has one entry per width requested. Send each file to its `url`, with this method and exactly these
headers, and without your token. If the server stores the files itself, as here, the address is relative to
the site; with S3 storage, it is a full address. It is valid for `expires_in` seconds.

```sh
curl -X PUT -H "Content-Type: image/jpeg" --data-binary @480.jpg "$GRAPHORAMA/uploads/web/…"
```

With `"print": true`, the answer also holds `print_key` and `print`, for the print file. With `"clean": true`, it holds
`clean_key` and `clean`, for the copy without a watermark (servers that announce `"keeps_clean": true` in
`GET /api/portfolio`).

Two optional fields check, before anything is sent, that you are not about to replace another photo:
`image` (`source_hash`, `source_digest`, `taken_at`, `width`, `height`) and `replace`. They have the same
meaning as below.

### 3. Publish

`POST /api/photos`

```sh
curl -H "Authorization: Bearer $TOKEN" $GRAPHORAMA/api/photos -d '{
  "source_hash": "pier-2026",
  "title": "Pier at noon",
  "width": 2000, "height": 1125,
  "web_key_prefix": "uploads/5fb1ca97…/0a7a74c0…",
  "tags": ["sea"],
  "series": ["At the edge"]
}'
```

The photo is online as soon as the answer arrives: `201` if it is new, `200` if it was updated.

```json
{"created": true, "replaced": false, "photo": {"slug": "pier-at-noon", "status": "published", "…": "…"}}
```

| Field | | |
| --- | --- | --- |
| `source_hash` | required | Identity of the photo, chosen by you, 200 characters at most. The same value again updates the photo |
| `title` | required | 200 characters at most |
| `width`, `height` | required | Size of the original in pixels, once upright |
| `web_key_prefix` | required | Given in step 2 |
| `print_key` | | Given in step 2, for a photo on sale |
| `clean_key` | | Given in step 2, for the copy without a watermark. Without it, the photo loses the one it had |
| `products` | | Print sizes on offer, by their name in the catalog. Requires a print file. A numbered art print only shows on the site once its [edition](sales.md#limited-editions) is created in the administration |
| `slug` | | End of the address. By default, made from the title and then kept |
| `caption_md` | | Caption, in Markdown |
| `taken_at` | | Date of the shot |
| `technical` | | `camera`, `lens`, `focal_mm`, `aperture`, `shutter`, `iso` |
| `tags`, `series` | | Names. Those that do not exist are created |
| `featured` | | `true` to show it on the home page |
| `status` | | `published` (default for a new photo), `hidden` or `draft` |
| `source_digest` | | Digest of the source file, to notice that the image changed |
| `replace` | | `true` to accept an image that looks like another photo |
| `overwrite` | | `true` to replace changes made elsewhere |
| `photo_id` | | Photo to update, when `source_hash` is not its identity: see [Recognize a photo](#recognize-a-photo). It takes this new identity |
| `keep_texts` | | `true` to keep the title, the caption, the tags, the series and the products of an existing photo |

On an update, the request describes the whole photo: without `tags`, `series`, `products` or `caption_md`,
they are emptied. To change a single value, use [`PATCH`](#change-a-photo).

### Conflicts

`POST /api/photos` answers `409` rather than lose something:

- **The photo was changed since your last publication**, in the administration for example, and yours would
  undo it. The answer lists the `changes`. Send again with `"overwrite": true` to confirm.
- **The image looks like another photo**: same `source_hash`, but another shooting date or other proportions.
  Send again with `"replace": true` if it is what you want.

To know the changes at stake without sending anything:

`POST /api/photos/conflicts`, with the same body, answers

```json
{"changes": [{"field": "Title", "current": "Pier at noon", "new": "Old pier"}]}
```

### Recognize a photo

To avoid a duplicate when the identity changed, ask before sending anything:

`POST /api/photos/matches`, with the same body as a publication and, if you know them, `original_digest`, `names`
(names of the export and of its original), `master` and `path` (place of the export, see
[Where the originals are](#where-the-originals-are)), answers

```json
{"matches": [{"reason": "original", "certain": true, "unchanged": false, "photo": {"slug": "pier-at-noon", "…": "…"}}]}
```

`reason` is `identity` (same `source_hash`), `file` (same `source_digest`), `original`, `shot` (same camera, same
second) or `place`. `certain` is `false` if it could be another shot of the same burst. `unchanged` says that
publishing would change nothing. To update the photo, publish with its `id` in `photo_id`.

## Read

### The site

`GET /api/portfolio`

```json
{
  "slug": "portfolio", "name": "Lou Martin · Photographs", "url": "https://photos.example.com",
  "locale": "en", "web_widths": [480, 1200, 2000],
  "watermark": {"text": "© Lou Martin · Photographs", "position": "bottom-right", "opacity": 0.5, "size": 1}, "keeps_clean": true,
  "products": ["30 × 45 cm", "A4"]
}
```

### Photos

`GET /api/photos` lists every photo, hidden ones included, the most recent first: `{"photos": […]}`.

`GET /api/photos/{ref}` gives one photo:

```json
{
  "id": "7ac15a88-eac0-4613-b379-8155f33b4689",
  "slug": "still-lake", "title": "Still lake", "caption_md": "Four minutes before the wind came back.",
  "status": "published", "featured": true, "for_sale": true,
  "source_hash": "still-lake-2026", "taken_at": "2026-09-12T00:00:00Z",
  "width": 2000, "height": 1250,
  "technical": {"camera": "Camera One", "lens": "24-200 mm f/4", "focal_mm": 24, "aperture": 11, "shutter": "2", "iso": 100},
  "tags": ["lake", "mountain"], "series": ["High country"],
  "url": "https://photos.example.com/photos/still-lake",
  "image_url": "https://photos.example.com/media/…/1200.jpg",
  "web_key_prefix": "…",
  "created_at": "2026-12-27T13:42:45Z", "updated_at": "2026-12-27T13:43:45Z"
}
```

Empty optional values are left out. `for_sale` says that the photo has a print file. No route gives access to
that file.

### Tags

`GET /api/tags` lists the tags of the site: `{"tags": [{"slug": "lake", "label": "lake"}]}`.

## Change a photo

`PATCH /api/photos/{ref}` changes only the fields sent, among `title`, `caption_md`, `status`, `featured`,
`tags` and `series`, and answers with the photo. A list replaces the former one.

```sh
curl -X PATCH -H "Authorization: Bearer $TOKEN" $GRAPHORAMA/api/photos/pier-at-noon \
  -d '{"status": "hidden", "tags": ["sea", "winter"]}'
```

It asks for no confirmation: the last change wins.

## Delete a photo

`DELETE /api/photos/{ref}` deletes the photo and its files, and answers `204`. It cannot be undone. A photo
that was ordered cannot be deleted (`409`): hide it instead.

## Where the originals are

The disks and folders the photos come from, for the photographer only: nothing of it is shown on the site.

`PUT /api/photos/{ref}/source` records the places of a photo, and answers `204`:

```json
{
  "export_digest": "sha256:9f2c…", "original_digest": "sha256:41d7…",
  "locations": [
    {"kind": "original", "master": "0b0c6c1e-…", "path": "2026-10 Alps/P1010234.RW2"},
    {"kind": "export", "path": "/home/lou/exports/P1010234.jpg"}
  ]
}
```

`kind` is `original` or `export`. `path` is relative to the master folder, or absolute without a `master`. If the
pushed file is the original, both digests are the same. The optional `spec_digest` is the one of its description file. The other places already known of the same files are kept.
A place is noted as seen now, unless you give its `checked_at`, and the photo as pushed now, unless you give
`pushed_at`.

`GET /api/photos/{ref}/source` gives the `photo` and its `source`, with the date of the push and, for each
place, `master_name` and `checked_at`. It answers `404` if nothing was recorded.

`GET /api/sources` lists every photo with its `source` (or `null`) and its `products`. With `?files=1`, which takes
longer, `files_missing` tells if an image is missing on the server.

`PUT /api/sources/locations` replaces the places of several photos after a check of the disks. The body is
`{"photos": [{"photo": "<id>", …}]}`, each one with the same fields as above. Set `"checked": true` on the places
that you have just seen; the others keep their date. The answer gives the reason for each photo that was not
corrected, for example because it was published again meanwhile: `{"errors": {"<id>": "…"}}`.

A master folder is a disk or a folder where originals are kept:

- `GET /api/masters` lists them, with the number of `photos` in each one.
- `PUT /api/masters/{id}` with `{"name": "Disk 2"}` creates one, under an identifier chosen by you, or renames it.
- `DELETE /api/masters/{id}` forgets it with the places in it, and answers `204`.

## Suggest tags

For a program that recognizes what is in a photo. A suggestion is not visible on the site before the
photographer accepts it in the administration.

`POST /api/photos/{ref}/suggestions`

```json
{"provider": "my-tool", "model": "v1", "suggestions": [{"label": "Horizon", "confidence": 0.9}]}
```

`confidence` goes from 0 to 1. The answer, `201`, gives the number `saved` and the `suggestions`. A label that
the photographer has already rejected for this photo is not suggested again.

`GET /api/photos/{ref}/suggestions` lists them, with their `status`: `pending`, `accepted` or `rejected`.

## Copy the server

These two routes only exist if the person who runs the server has set up copies outside it (otherwise `404`).

- `GET /api/backup` gives the last copy: `{"state": "done", "at": "…", "last_success": "…"}`. `state` is
  `requested`, `running`, `done` or `failed`.
- `POST /api/backup` asks for a copy now and answers `202`, or `409` right after another one.

## Webhooks

`/webhooks/stripe` and `/webhooks/gelato` receive the notifications of these services and check their
signature. They are not meant for other programs, and Graphorama sends no webhook of its own.
