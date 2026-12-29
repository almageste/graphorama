# Graphorama

[Français](README.fr.md)

**Free, multi-portfolio photo gallery.** Graphorama puts your photos online without redeploying and lets you sell prints, photo books and objects made on demand. It is designed for a photographer first, then for associations that want to show their work simply.

> Status: version 1.2. The gallery, the administration and the installation are ready to use. Selling prints and photo books works, but has not printed a real order yet: try it with a test payment first. The changes of each version are in the [list of versions](https://github.com/almageste/graphorama/releases).

![Home page of a gallery made with Graphorama](docs/images/home.webp)

**[Watch the video tour](https://graphorama.app/tour/)** (a little over two minutes). Documentation: <https://graphorama.app>, or in [docs/](docs/index.md).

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
- an administration in the browser, protected by a password and a one-time code ([accounts and security](docs/admin.md)): photos, tags, series, photo books, formats and prices, shipping costs, orders, settings, a visual appearance editor with a live preview and 19 fonts, review of the suggested tags;
- print sales by card with Stripe, with a cart that needs no account: the order is recorded on payment, the photographer and the buyer receive an email ([selling prints](docs/sales.md));
- numbered prints in [limited editions](docs/sales.md#limited-editions): never the same number twice, a register of the prints and a certificate of authenticity to sign;
- your [photo books](docs/sales.md#photo-books), with a few pages to look through, offered on the page of their series and bought in the same cart as the prints;
- [shipping costs](docs/sales.md#shipping-costs) by group of products, one per lab for example, shown to the buyer before payment;
- several artists on the same site: each photo shows its author;
- automatic printing and shipping with Gelato, and a page where the buyer follows the order;
- 20 demo photos to try it without publishing anything;
- a server that starts with a PostgreSQL database (version 15 or later) and storage on disk or S3-compatible;
- a gallery at the root of a domain or [in a subfolder of an existing site](docs/proxy.md) (`https://example.com/gallery`), behind Caddy or nginx;
- an installation on a server with one command: database, automatic HTTPS, nightly backups and updates included;
- [several sites on one installation](docs/portfolios.md), each with its own domain and accounts;
- a documentation site, in English and in French, with a guide to [install a gallery](docs/install.md) without programming;
- a Docker image and a local environment in one command.

## Install on a server

On a Debian or Ubuntu server whose domain name already points to it:

```sh
curl -fsSL https://graphorama.app/install.sh | sudo bash
```

The command asks for the language, the domain name, the name of the site and your email address, then shows your password and a QR code for the sign-in codes. Run it again to update. `sudo graphorama-server help` lists the commands: backup, restoration, update, accounts.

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

The code follows a hexagonal architecture: the business rules depend on nothing, and each outside service (database, storage, payment…) plugs in through an interchangeable adapter.

- [Work on the code](docs/contributing.md): run it, test it, propose a change.
- [Architecture](docs/architecture.md): the layers, the path of a photo and of an order, the folders.
- [API reference](docs/api.md): publish and manage the photos from a program.
- The full [specification](SPEC.md).

## Configuration

Everything goes through environment variables, documented in [.env.example](.env.example). The minimum: `DATABASE_URL` and `FILE_SIGNING_SECRET`. A half-configured integration prevents the server from starting, with a message that says what to fix.

## License

[GNU Affero General Public License v3.0 or later](LICENSE).
