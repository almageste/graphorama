# Graphorama

[Français](README.fr.md)

**Free, multi-portfolio photo gallery.** Graphorama puts your photos online without redeploying and lets you sell prints and objects made on demand. It is designed for a photographer first, then for associations that want to show their work simply.

> Status: in development. Nothing is ready for production use yet.

## Why Graphorama

- **Free software**: AGPL-3.0 license. A modified instance that is put online must share its code.
- **Your originals stay with you**: the public only sees compressed, watermarked JPEGs without metadata. Print files stay private and are only read when an order comes in.
- **Publish without redeploying**: a photo is online as soon as its upload ends.
- **Several portfolios** on one installation, each with its own domain and look.
- **Light**: small pages, no tracker, no cookie banner. The smallest server of a hosting provider is enough.
- **Nothing is mandatory**: payment, printing, AI and email are options. The minimum is a PostgreSQL database and a disk.

## What it does

- a public gallery: home page, series, photo page with the shooting data and the formats for sale, filter by combined tags, keyboard navigation;
- a gallery and an administration in English or in French, chosen for each portfolio;
- a plain, accessible default theme, as a grid or a mosaic, with a full-screen photo page and dark mode;
- a look you can change without touching the code: colors, fonts and spacing are CSS variables, to override in a theme folder;
- "About" and "Contact" pages, sharing previews for social networks, an Atom feed and a sitemap;
- a `graphorama` command to publish from your computer: web sizes, watermark, removal of metadata and GPS coordinates, immediate publication, archiving of the originals ([manual](docs/cli.md));
- uploading a batch of photos straight from the administration, with no tool to install: the browser prepares the images and the originals stay on the computer;
- tags suggested by AI during the upload (an online service, or a local model with Ollama), which reuse your vocabulary and are only published once you approve them;
- a photo can belong to several series;
- an administration in the browser, protected by a password and a one-time code ([accounts and security](docs/admin.md)): photos, tags, series, formats and prices, orders, settings, a visual appearance editor with a live preview, review of the suggested tags;
- print sales by card with Stripe, with a cart that needs no account: the order is recorded on payment, the photographer and the buyer receive an email ([selling prints](docs/sales.md));
- automatic printing and shipping with Gelato, and a page where the buyer follows the order;
- 20 demo photos to try it without publishing anything;
- a server that starts with a PostgreSQL database and storage on disk or S3-compatible;
- a gallery at the root of a domain or [in a subfolder of an existing site](docs/proxy.md) (`https://example.com/gallery`), behind Caddy or nginx;
- an installation on a server with one command: database, automatic HTTPS, nightly backups and updates included;
- [several sites on one installation](docs/portfolios.md), each with its own domain and accounts;
- a documentation site, in English and in French, with a guide to [install a gallery](docs/install.md) without programming;
- a Docker image and a local environment in one command.

## Install on a server

Available with the first published version. On a Debian or Ubuntu server whose domain name already points to it:

```sh
curl -fsSL https://graphorama.app/install.sh | sudo bash
```

The command asks for the domain name, the name of the site, your email address and the language, then shows your password and a QR code for the sign-in codes. Run it again to update. `sudo graphorama-server help` lists the commands: backup, restoration, update, accounts.

The [installation guide](docs/install.md) takes it step by step, from renting the server to the first photos. Then: [updates and backups](docs/maintain.md), [a server that already runs a site](docs/proxy.md).

## Try it locally

All you need is Docker:

```sh
git clone https://github.com/almageste/graphorama
cd graphorama
docker compose up --build
```

Graphorama answers on <http://localhost:8080>, with a local PostgreSQL database, storage on disk and 20 demo photos (turn them off with `DEMO_CONTENT=false`). `GET /healthz` reports the state of the dependencies.

To change the look, copy `themes/default/static/tokens.css` to a `my-theme/static/` folder, change the colors or the fonts, and set `THEME_DIR` to `my-theme`: the page follows on the next reload.

## Develop

Requirements: [Go](https://go.dev/dl/) (latest stable version) and Docker.

```sh
cp .env.example .env               # fill in FILE_SIGNING_SECRET (openssl rand -hex 32)
docker compose up -d db            # local PostgreSQL
go run ./cmd/server                # server on http://localhost:3000
go test ./...                      # every test; -short skips those that start Docker
```

The code follows a hexagonal architecture: the domain depends on nothing, and each outside service (database, storage, payment…) plugs in through an interchangeable adapter.

```
cmd/server/            server: reads the configuration and plugs in the adapters
cmd/graphorama/        publishing command for the photographer's computer
internal/domain/       entities and business rules
internal/app/          use cases and ports (interfaces)
internal/adapters/     postgres, s3store, localfs, system…
internal/web/          HTTP routes
internal/config/       reads and validates the configuration
internal/demo/         demo photos
docs/                  documentation, in English and in French; site/ turns it into graphorama.app
themes/default/        templates, CSS tokens, styles and translations of the default theme
```

The full specification is in [SPEC.md](SPEC.md).

## Configuration

Everything goes through environment variables, documented in [.env.example](.env.example). The minimum: `DATABASE_URL` and `FILE_SIGNING_SECRET`. A half-configured integration prevents the server from starting, with a message that says what to fix.

## License

[GNU Affero General Public License v3.0 or later](LICENSE).
