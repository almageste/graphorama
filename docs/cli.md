# Publish from your computer: the `graphorama` command

[Français](fr/cli.md)

The `graphorama` command prepares your photos on your computer, sends them straight to the storage and publishes them. The server processes no image: the photo is online as soon as the upload ends, without redeploying.

## Install

Download the program of the [latest version](https://github.com/almageste/graphorama/releases/latest), here on a recent Mac:

```sh
curl -fsSLo graphorama https://github.com/almageste/graphorama/releases/latest/download/graphorama-darwin-arm64
chmod +x graphorama
sudo mv graphorama /usr/local/bin/
```

Replace `darwin-arm64` with `darwin-amd64` on an Intel Mac, `linux-amd64` or `linux-arm64` on Linux. On Windows, download `graphorama-windows-amd64.exe`.

Or, with Go installed:

```sh
go install github.com/almageste/graphorama/cmd/graphorama@latest
```

## Configure

Create an API token on the server, once:

```sh
graphorama-server token create my-laptop   # shows the token only once: gra_…
```

Then set the address of the gallery and the token, in the environment or in the file `~/.config/graphorama/env` (on macOS: `~/Library/Application Support/graphorama/env`):

```sh
GRAPHORAMA_URL=https://photos.example.com
GRAPHORAMA_TOKEN=gra_…
```

The token is only valid for one portfolio. It only travels over https (http is accepted for `localhost`). Keep the file to your own account (`chmod 600 ~/.config/graphorama/env`): the command warns you if others can read it.

## Publish

```sh
graphorama push P1010234.jpg                 # one photo
graphorama push darktable_exported/          # every image of a folder
graphorama push --hidden P1010234.jpg        # published as hidden
graphorama push --logo logo.png P1010234.jpg # image watermark instead of the text
graphorama push --replace P1010234.jpg       # replaces the image of an existing photo, see below
graphorama push --new P1010234-bw.jpg        # second version of a photo already online, see below
graphorama push -n darktable_exported/       # shows what would be done, changes nothing
graphorama push --overwrite P1010234.jpg     # replaces changes made in the admin without asking
```

For each file (JPEG, 8 or 16-bit TIFF, PNG, **in sRGB**), the command:

1. reads the shooting data (camera, lens, focal length, aperture, shutter speed, ISO, date);
2. rotates the image according to its orientation and produces three web sizes (480, 1,200 and 2,000 px) with the watermark of the portfolio;
3. produces the full-definition print file, without a watermark, if the photo is for sale, and a private copy at 2,000 px without a watermark, to [change the watermark](admin.md#watermark) later (not with `--logo`);
4. removes **all** metadata from the files it produces: EXIF, GPS coordinates, XMP;
5. sends the files straight to the storage, then creates or updates the photo.

Before publishing, the server reads the header of each web file again, without processing the image: a file larger than its size, or that still carries metadata, prevents the publication. An original sent by mistake to a web location therefore never goes online.

Running `push` again on the same photo updates it, without a duplicate: the identity of the photo is the digest of the file, or the `id` field of the description file. With an `id`, a new export of the same photo updates the same page, and the command says so: `(updated, new image)`. If nothing changed, nothing is sent.

If the `id` already designates a photo with a different **shooting date** or different **proportions** (a description file copied from another photo, for example), nothing is sent and the command stops on that photo, with a message that ends with:

```
    nothing was sent; check the id in the description file, or run again with --replace to replace its image
```

Fix the `id`, or run again with `--replace` if you really want to replace the image (a portrait crop, for example).

### A photo already online

Even without an `id`, `push` recognizes a photo that is already online:

- **the same file**, renamed or moved: nothing is sent. Without a description file, the photo keeps its title, its caption, its tags, its series and its formats for sale;
- **the same file, with an `id` added** to its description file: the `id` is attached to the photo online;
- **a new export**: same original, or same camera at the same second with the same file number, or another content at the same place of a [master folder](#master-folders). The command asks what to do before sending anything:

```
  ⚠ This photo seems to be online already:
    1. “Autumn lake” (autumn-lake): same original
  r: replace its image, n: publish a second version, s: skip (ra or na: same answer for the rest)
  Answer:
```

A second version is a photo of its own, for a black and white next to the color one for example. When you export it again to the same file, `push` offers to replace that version only.

For a photo published before the [places were recorded](#find-where-the-originals-are), the file number is not known. The command then says that it could be another shot of the same burst, and asks each time, even after `ra` or `na`. The same goes for names that hold several numbers, such as `IMG_1234-2048.jpg`.

Without a terminal, a new export is not sent: run again with `--replace` or `--new`. `--replace` also sends an unchanged photo again, for example after a change of logo. When nothing tells which photo it is, even `--replace` asks.

### Changes made in the admin

The CLI and the admin change the same photo, and neither has priority. If the photo was changed in the admin since your last push, and the new push would replace those changes (title, caption, tags, series, products, featured, visibility), the command lists them before sending any file and asks for confirmation:

```
  ⚠ “Frozen lake” was changed in the admin since the last push. This push would replace:
    Title: “Lake Gaube” → “Frozen lake”
    Tags: “Water, Mountain” → “Water, Winter”
  Replace these values? [y/N]
```

Answer `y` to replace, or copy these values into the description file and run again. Without a terminal (script, scheduled task), nothing is replaced: run again with `--overwrite`. A push that changes nothing of what was changed in the admin goes through without a question. In the admin, the warning is the same if a CLI push took place while the page was open.

### Color profiles

Published files are read as sRGB, the color space of screens and online labs. A source with another color profile (Adobe RGB, ProPhoto RGB, Display P3, CMYK) is refused, because its colors would be wrong on the site as well as in print:

```
  ✗ P1010234.jpg: unsupported color profile: profile “Adobe RGB (1998)”; export the photo in sRGB
```

In darktable, choose "sRGB (web-safe)" as the output profile in the export module. A source without a profile is assumed to be in sRGB; grayscale images are accepted.

## Describe a photo

An optional YAML file, next to the export, gives the title, the caption and the classification. It is called `P1010234.yaml` or `P1010234.jpg.yaml`:

```yaml
id: autumn-lake-2026          # stable identity, recommended
title: Autumn lake
caption: Morning mist over the **lake**.   # Markdown
tags: [lake, autumn, mist]
series: [Alps, Forests]       # a photo can belong to several series
products: [A4 print]          # formats for sale, by their name in the catalog
featured: true                # featured on the home page
hidden: false
original: ../P1010234.RW2     # optional, see "Archive the originals"
```

An unknown key is an error, so that a typo does not go unnoticed. Without a description file, the title comes from the file name. Tags and series that do not exist yet are created. A series renamed in the admin is found by its new title or by its address.

## Tags suggested by AI

With an AI provider configured, `push` asks a vision model to suggest 3 to 10 tags for each photo. The model receives a 1,200 px copy **without metadata or watermark**, never the original nor the print file, along with the list of tags of the portfolio: it must reuse them whenever they fit.

```sh
GRAPHORAMA_AI_KEY=…        # Scaleway Generative APIs key (hosted in France), Mistral Small 3.2 model
# a key limited to one Scaleway project also needs the address of that project:
# GRAPHORAMA_AI_URL=https://api.scaleway.ai/<project ID>/v1
# or a local model with Ollama, without sending anything off the machine:
GRAPHORAMA_AI_URL=http://localhost:11434/v1
GRAPHORAMA_AI_MODEL=qwen2.5vl
GRAPHORAMA_AI_TIMEOUT=20s  # beyond this, the photo goes without suggestions
```

- By default, suggestions are saved as **pending**: the photo is published with only the tags of the description file. No tag suggested by AI is visible before you approve it.
- `graphorama push --review` shows the suggestions before publication. Answer with the numbers to keep (`1 3`), `all`, or Enter for none, and add your own tags with `+` (`1 3 +Reflection`). Discarded suggestions will not be offered again for this photo. An invalid answer asks the question again (three attempts); when no answer is possible (no terminal, script, three invalid answers), nothing is decided: the suggestions stay pending, as without `--review`, and the photo is published.
- `graphorama push --no-ai` publishes without asking for suggestions; `GRAPHORAMA_AI=off` turns them off everywhere.
- `graphorama suggest <slug>…` or `graphorama suggest --all` runs the suggestions again on photos already online, from the 1,200 px web size (watermarked, since the source is no longer available).
- An outage, a refused key or a slow answer from the provider never prevents the publication: the command reports it and carries on.

To measure the quality of the suggestions on your own photos (20 at most, vocabulary in `vocabulary.txt`, one tag per line):

```sh
GRAPHORAMA_AI_KEY=… GRAPHORAMA_AI_EVAL_DIR=~/Photos/selection go test -run TestLiveEval -v ./cmd/graphorama
```

## Archive the originals

`--archive` also sends the original (RAW) and its XMP files to a cold archive, sorted by portfolio and by shooting month (`lou/2026/10/P1010234.RW2`). A file already archived as is (same SHA-256 digest) is not sent again; an edited XMP is archived again, even if its size has not changed. In a bucket, the digest is kept in the `x-amz-meta-sha256` metadata; a file put there without it is sent again once. The gallery never reads the archive, and an archiving failure does not prevent the publication.

Without `original:` in the description file, the command looks for a RAW of the same name (without the `_01` duplicate suffix of darktable) in the folder of the export, then in its parent folder: this is the default layout of darktable (`darktable_exported/`).

The archive is a folder (external disk, NAS) or an S3 bucket in the Glacier class, with credentials of the command's own, never those of the server:

```sh
GRAPHORAMA_ARCHIVE_DIR=/media/disk/archive
# or
GRAPHORAMA_ARCHIVE_BUCKET=my-originals
GRAPHORAMA_ARCHIVE_ACCESS_KEY_ID=…
GRAPHORAMA_ARCHIVE_SECRET_ACCESS_KEY=…
GRAPHORAMA_ARCHIVE_REGION=fr-par                  # default; Scaleway endpoint derived from it
GRAPHORAMA_ARCHIVE_ENDPOINT=https://s3.fr-par.scw.cloud
GRAPHORAMA_ARCHIVE_STORAGE_CLASS=GLACIER          # default
```

## Find where the originals are

At each `push`, the gallery records where the export and its original are. Months later, even with the disk unplugged:

```sh
graphorama where autumn-lake   # by slug or identifier
```

```
“Autumn lake” (autumn-lake), pushed on 4 October 2026 at 18:12
Original
  Disk 2: 2026-10 Alps/P1010234.RW2
    here: /media/lou/T5/2026-10 Alps/P1010234.RW2
    checked on 2026-10-04
Export
  Disk 2: 2026-10 Alps/darktable_exported/P1010234.jpg
    here: /media/lou/T5/2026-10 Alps/darktable_exported/P1010234.jpg
    checked on 2026-10-04
```

The same places are in the admin, on the page of the photo. They are never on the site.

The original is, in this order:

1. the file named by `original:` in the description file;
2. a RAW of the same name, in the folder of the export or in its parent folder;
3. an image of the same name in the parent folder, taken with the same camera at the same second: for those who shoot in JPEG;
4. otherwise the pushed file itself. The command says so: if the original is elsewhere, name it with `original:` and push again.

### Master folders

Declare the folders where you keep your photos, one per disk for example. A place is then the name of the folder and a path inside it, instead of a path that changes with each computer:

```sh
graphorama master add "Disk 2" /media/lou/T5   # as many as you need
graphorama master list                         # photos in each one, plugged in or not
graphorama master remove "Disk 2"              # forgets it; its files are left alone
```

`master add` creates a small hidden folder, `.graphorama`, with an identifier: a disk is recognized under another name or on another computer. The commands also keep there a copy of the texts and places of your photos online, to [rebuild the gallery](#rebuild-the-gallery) one day. Nothing else is written, and your photos are never moved, changed or deleted.

- **The disk is now at another path**: run `master add` again with the new path.
- **The new folder is a copy** (a second disk, a NAS): `master add` finds the identifier copied with the photos and asks whether the folder moved or is a copy. A copy becomes a master folder of its own. Without a terminal, answer with `--moved` or `--copy`.
- **“…” is in its place**: a whole disk was copied onto a folder already declared, and replaced its identifier. Run `master add` again with the name and the path of that folder, and `--copy`.
- **To rename a master folder**: `master add` with the new name and the same folder.

A file pushed from anywhere else is recorded with its full path. Photos published before this record existed have none: [`sync`](#after-sorting-or-moving-your-photos) or a new push creates it.

### After sorting or moving your photos

```sh
graphorama sync      # looks at the disks plugged in and corrects the places
graphorama sync -n   # shows what it would correct, changes nothing
```

`sync` compares the photos online with the master folders plugged in. It follows a photo moved or renamed on its disk, adds a second place when it finds a copy, and removes a place where the file is no longer. It also gives a record to photos published before the places were recorded, when it finds the very file that was published. A disk that is not plugged in is left out, and its places are kept.

After a move to a NAS: copy the photos, declare the new folder with `master add`, then run `sync`. `where` gives the new place, and the old one as long as the files are still there. One or several disks can be gathered this way, each in its folder or all together.

At the end, `sync` counts the photos online that each disk holds:

```
Photos online on each disk:
  Disk 1: 10 photo(s), 7 without another copy
  NAS: 3 photo(s), all with another copy
```

“Without another copy” means that the export or the original is known on no other disk: do not give this disk up yet.

Once a new disk, declared after a former one, holds more than half of its exports or of its originals, `sync` takes it for its copy and names the photos concerned by:

- **a conflict**: another file is where the copy of a photo should be, for example because two disks had a file of the same path and one replaced the other;
- **a photo that was not found** on the new disk;
- **a description file** that is now next to the image of another photo: its texts are not sent.

It compares with the record, so the former disks can be unplugged. It only knows the photos online: compare the other files with the tool that copies them. `master remove` also warns before it forgets the only known place of a photo.

It never changes the gallery nor your files. At the end, it lists the photos whose export or description file changed since the last push, and those whose images are missing on the server: send them with `push`, or all at once:

```sh
graphorama push --changed      # sends the changed photos again
graphorama push --changed -n   # shows them first
```

What was [changed in the admin](#changes-made-in-the-admin) is still only replaced after confirmation. For an image without a shooting date, such as a scan, the command asks before it replaces the image, as `push` does. If a photo was exported again on one disk and its description file edited on another, both are sent.

The first run can take a while on a large disk. The next ones only read the files that changed.

### Rebuild the gallery

After the loss of the server, or a deletion by mistake, the master folders are enough to put the photos back:

```sh
graphorama push --missing -n   # lists the photos that are no longer online
graphorama push --missing      # publishes them again, after confirmation
```

Each `push` and each `sync` keeps a copy of the record on the disks plugged in: title, caption, tags, series, formats for sale, visibility and address of each photo. `push --missing` finds the exports and publishes them with these texts, not those of the description files.

- A photo whose export is on a disk that is not plugged in is listed with the name of the disk. Plug it in, then run the command again.
- A photo with only its original left is listed too: export it again to the same place. Graphorama does not develop RAW files.
- When another picture has taken the name of the file, nothing is published in its place: the photo is listed with the path.
- A format that is no longer in the catalog is left out, and named: create the catalog first if you sell prints.
- A photo you deleted on purpose is offered as well. Answer `f` to forget all those that are no longer online.
- On a new server with another address, give the former one: `graphorama push --missing --from https://old.example.com`. The next runs no longer need it.

Orders, the register of limited editions, artists and accounts are not on the disks. They come back with a [copy of the server](maintain.md#back-up), which remains the best way to recover everything.

## Manage the photos online

```sh
graphorama list                     # slug, state, title, tags, series, identifier
graphorama hide autumn-lake         # hides (by slug or identifier)
graphorama show autumn-lake         # publishes again
graphorama delete autumn-lake       # deletes the photo and its files, after confirmation
graphorama delete --yes autumn-lake # without confirmation
```

A photo tied to orders cannot be deleted: hide it.

Hiding removes the photo from the pages, the lists and the feed, but not its images: someone who kept their address can still open them, and browsers keep them in their cache. These are watermarked web sizes, never the print file. To remove the images, delete the photo.

## Copy the server outside it

If the person who runs the server has set up encrypted copies outside it:

```sh
graphorama backup            # makes a copy now and waits for the end
graphorama backup --status   # date and result of the last copy
```

The copy holds the whole server: photos, texts, accounts, orders and settings. The same button is in the admin, in *Settings*. Otherwise the command answers `no copy outside the server is set up`: see [Back up](maintain.md#back-up).
