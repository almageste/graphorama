# Sort and move your photos

[Français](fr/disks.md)

Your photos are on one or several disks. Graphorama remembers where each image online comes from: you can change disks, sort everything differently, or rebuild the gallery.

| Command | What it does |
| --- | --- |
| `graphorama master add` | Declares a folder where you keep your photos: a “master folder” |
| `graphorama sync` | Finds your photos after you moved them, and records their new place |
| `graphorama where` | Tells where the original of a photo online is |

These three commands change neither your gallery nor your photos. With `-n`, `sync` shows what it would do, without recording it. To install the command, see [Publish from your computer](cli.md#install).

## Start

Declare each disk once, then publish as usual:

```sh
graphorama master add "Disk 1" /media/lou/Disk1
graphorama push /media/lou/Disk1/Alps/export
```

Later, ask where the original is, even if the disk is not plugged in:

```sh
graphorama where lake-annecy
```

```
“Lake Annecy” (lake-annecy), pushed on 1 January 2027 at 11:10
Original
  Disk 1: Alps/P1010234.RW2
    here: /media/lou/Disk1/Alps/P1010234.RW2
```

## Recipes

### Go from two disks to a NAS

Folder `A` is on disk 1, folder `B` on disk 2. You want both on the NAS.

Copy the photos:

```sh
cp -r /media/lou/Disk1/A /mnt/nas/
cp -r /media/lou/Disk2/B /mnt/nas/
```

Declare the NAS and look at what is found:

```sh
graphorama master add "NAS" /mnt/nas
graphorama sync -n
```

The end of the message counts the photos online on each disk:

```
Photos online on each disk:
  Disk 1: 120 photo(s), all with another copy
  Disk 2: 80 photo(s), all with another copy
  NAS: 200 photo(s), all with another copy
```

Without a warning, and with `all with another copy` for both disks, record it:

```sh
graphorama sync
```

Then forget the former disks:

```sh
graphorama master remove "Disk 1"
graphorama master remove "Disk 2"
```

#### If there is a conflict

Two disks sometimes have a file of the same name. If one replaced the other during the copy, `sync` tells you:

```
“Harbor” (harbor)
  ⚠ conflict: NAS: A/0001.jpg is not the same file as Disk 1: A/0001.jpg
```

Copy the lost file again, under another name, then run `sync` again:

```sh
cp /media/lou/Disk1/A/0001.jpg /mnt/nas/A/0001-harbor.jpg
graphorama sync
```

`sync` also lists the photos that are missing on the NAS. Keep a former disk as long as there is a warning, or as long as it has photos `without another copy`.

Only the photos online are checked. To compare every file, use the tool that copies them.

### Replace a disk with a larger one

Copy the whole disk, unplug the former one, then give the new path:

```sh
graphorama master add "Disk 1" /media/lou/LargeDisk --moved
graphorama sync
```

### Keep a backup copy

Copy the whole disk, then declare the copy under another name. `where` will give both places.

```sh
graphorama master add "Backup" /media/lou/Copy --copy
graphorama sync
```

### Sort your folders differently

Move what you want, then run `graphorama sync`:

```
“Lake Annecy” (lake-annecy)
  + export: Disk 1: 2026/05/Annecy/export/P1010234.jpg
  + original: Disk 1: 2026/05/Annecy/P1010234.RW2
  - export: Disk 1: Alps/export/P1010234.jpg
  - original: Disk 1: Alps/P1010234.RW2

1 photo(s) checked, 1 corrected
```

### Rebuild the gallery after the loss of the server

Each disk keeps a copy of the titles, captions, tags and series. Install a new server, plug your disks in, then:

```sh
graphorama push --missing -n   # shows what will be published
graphorama push --missing      # publishes, after confirmation
```

If the site changed its address, add the former one: `--from https://former-address.com`.

The orders, the accounts and the settings are not on your disks: they come back with the [backup of the server](maintain.md#back-up).

## Understand the messages

| Message | What to do |
| --- | --- |
| `not plugged in` | The disk is unplugged. This is not an error: its places are kept |
| `is in its place` | A whole disk was copied onto this folder, over its identifier: run the command given by the message |
| `conflict` | Another file took the place of this photo in the copy: see [If there is a conflict](#if-there-is-a-conflict) |
| `not found there` | The photo is missing in the copy: copy it, then run `sync` again |
| `without another copy` | The image or its original is on this disk only: keep the disk |
| `found nowhere` | The file is on no disk plugged in. Plug the others in and run `sync` again |
| `To send again` | You changed a photo or its description. Send it with `graphorama push --changed` |

Every detail is in the [manual of the command](cli.md#find-where-the-originals-are).
