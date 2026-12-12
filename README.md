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

- a server that starts with a PostgreSQL database and storage on disk or S3-compatible;
- a gallery at the root of a domain or in a subfolder of an existing site (`https://example.com/gallery`);
- a Docker image and a local environment in one command.

## Try it locally

All you need is Docker:

```sh
git clone https://github.com/almageste/graphorama
cd graphorama
docker compose up --build
```

Graphorama answers on <http://localhost:8080>, with a local PostgreSQL database and storage on disk. `GET /healthz` reports the state of the dependencies.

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
internal/domain/       entities and business rules
internal/app/          use cases and ports (interfaces)
internal/adapters/     postgres, s3store, localfs, system…
internal/web/          HTTP routes
internal/config/       reads and validates the configuration
themes/default/        templates, CSS tokens, styles and translations of the default theme
```

The full specification is in [SPEC.md](SPEC.md).

## Configuration

Everything goes through environment variables, documented in [.env.example](.env.example). The minimum: `DATABASE_URL` and `FILE_SIGNING_SECRET`. A half-configured integration prevents the server from starting, with a message that says what to fix.

## License

[GNU Affero General Public License v3.0 or later](LICENSE).
