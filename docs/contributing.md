# Work on the code

[Français](fr/contributing.md)

A bug report, a translation, a clearer sentence in this documentation or a new adapter: all are welcome.

## Before a large change

Open an [issue](https://github.com/almageste/graphorama/issues) first, to agree on the need. The
[specification](../SPEC.md) says what Graphorama does and what it leaves out on purpose: selling digital
files, private galleries, visitor tracking.

## Run it from the source

You need the latest stable version of [Go](https://go.dev/dl/), and Docker for the database.

```sh
git clone https://github.com/almageste/graphorama
cd graphorama
cp .env.example .env               # fill in FILE_SIGNING_SECRET (openssl rand -hex 32)
docker compose up -d db            # local PostgreSQL
go run ./cmd/server                # http://localhost:3000
```

For 20 sample photos, set `DEMO_CONTENT=true` in `.env` before the first start. For an account of the
administration:

```sh
go run ./cmd/server user create you@example.com
```

To see a change in a template or a style sheet without restarting, set `THEME_DIR=themes/default`.
To try sales without a Stripe account, start the [fake Stripe](sales.md#try-it-without-a-stripe-account).

## Check your change

```sh
go test -short ./...               # quick tests, without Docker
go test ./...                      # all of them, with a real PostgreSQL and a real S3 server
gofmt -l . && go vet ./...         # format and analysis
go run honnef.co/go/tools/cmd/staticcheck@2026.2.2 ./...
```

The same checks run on each pull request.

## What a change must respect

- **The layers.** See [Architecture](architecture.md). A test fails if an import goes the wrong way.
- **One site never sees another.** A new table carries `portfolio_id`, and each query filters by it.
- **The photos stay protected.** No public address for a print file, no metadata in a web file.
- **Nothing becomes mandatory.** The server must still start with a database and a disk only.
- **The database moves forward.** Add a numbered file to `internal/adapters/postgres/migrations/`; never
  edit one that is already merged.
- **Few dependencies.** The standard library first; explain a new one in the pull request.
- **Two languages.** The code, its comments and the commits are in English. A text of the interface is
  written in English in the template, and its French translation goes in
  `themes/default/locales/fr.json`. A page of `docs/` has its translation in `docs/fr/`.

## Propose it

One subject per pull request, with a test that fails without the change. Commit messages are in English and
start with a verb; quote the requirement of the specification when there is one:
`F-22: add the watermark to the CLI`.

By contributing, you publish your work under the license of the project,
[AGPL-3.0 or later](../LICENSE).

## Change this site

The pages are the Markdown files of `docs/`. To preview them, with Node.js:

```sh
cd site
npm ci
npm run dev                        # http://localhost:4321
npm run build                      # also checks the links and the two languages
```
