# Update, back up and restore

[Français](fr/maintain.md)

These commands are for a gallery [installed with one command](install.md). Type them on the server,
once connected with `ssh`. Everything lives in the `/opt/graphorama` folder.

## Update

```sh
sudo graphorama-server update
```

The database is backed up first, then the latest version is downloaded and started. Your photos, texts,
accounts and settings do not change. The site stops for a few seconds. If the file downloaded does not match
its published checksum, the update stops and nothing changes.

To stay on a given version, write its number in `/opt/graphorama/.env`
(`GRAPHORAMA_VERSION=1.2.0`), then run the update.

### Go back to the previous version

If the site no longer works after an update, find the number of the version you had on the
[list of versions](https://github.com/almageste/graphorama/releases), write it in
`/opt/graphorama/.env`, for example `GRAPHORAMA_VERSION=1.2.0`, then run the update again. Your photos
stay in place. The database keeps the changes made by the newer version: if the former one refuses to
start with it, put back a **full backup** made before the update.

So, before a big update, make a full backup. When the problem is solved, write `latest` again.

## Back up

The **database** (texts, accounts, orders, appearance) is saved every night in
`/opt/graphorama/backups`, and kept for 14 days. The **photos** are not in this nightly copy, nor is the
key `SECRETS_KEY` of `/opt/graphorama/settings.env`, which encrypts the secrets of the authenticator apps and the Stripe keys in
the database. A full backup contains both.

A **full backup**, with the photos, takes one command:

```sh
sudo graphorama-server backup
```

It writes a file such as `graphorama-20270115-101500.tar` in the same folder. Full backups are never
deleted for you, and each one takes as much room as all your photos: once copied, delete the old ones
from the server (`sudo rm`, with the name of the file).

:::caution
A backup that stays on the server is lost with it. Copy it to your computer, in two steps.

On the server, move it to your own folder:

```sh
sudo mv /opt/graphorama/backups/graphorama-20270115-101500.tar ~/graphorama.tar
sudo chown "$USER" ~/graphorama.tar
```

Then, from a terminal **on your computer**, on Windows, macOS or Linux:

```sh
scp ubuntu@203.0.113.10:graphorama.tar .
```

This file contains your accounts and your orders: keep it private.
:::

Check that both files have the same size, then delete the one on the server: `rm ~/graphorama.tar`.

## Restore, or move to another server

1. On a new server, [install Graphorama](install.md) with the same domain name.
2. Copy the backup to it: `scp graphorama.tar ubuntu@203.0.113.20:`
3. Restore it:

```sh
sudo graphorama-server restore graphorama.tar
```

The command replaces everything on the site, after a confirmation. If the file is damaged, nothing
changes. Sign in with the accounts of the backup.

## Optional settings

Emails, sales and [tags suggested by AI](admin.md#tags-suggested-by-ai) are set in
`/opt/graphorama/settings.env`, one `NAME=value` per line. The whole list is in
[.env.example](../.env.example). Apply a change with:

```sh
sudo graphorama-server restart
```

:::caution
Never change nor delete the line `SECRETS_KEY`: the codes of the authenticator apps would stop working,
and orders would be suspended. If it is lost, `sudo graphorama-server user reset` followed by your email address
opens your account again; then enter your Stripe key again in the *Payment* page.
:::

## All the commands

| Command | Effect |
| --- | --- |
| `status` | state of the site |
| `logs` | latest messages (Ctrl+C to stop) |
| `start`, `stop`, `restart` | start or stop the site |
| `update` | install the latest version |
| `backup`, `backup --database` | full backup, or database only |
| `restore <file>` | put a full backup back |
| `portfolio …` | [several sites](portfolios.md) on this server |
| `user …`, `token …` | [accounts](admin.md#create-an-account) and [access tokens](cli.md) |

The server also needs its own updates: on Debian and Ubuntu, `sudo apt update && sudo apt upgrade`
from time to time.
