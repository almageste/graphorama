# Architecture

[Français](fr/architecture.md)

Graphorama is one Go program and one PostgreSQL database. It renders its pages on the server, keeps its
files on the disk or in S3 storage, and talks to outside services only if they are set up.

## The three layers

![The three layers: the entry points call the use cases, which contain the business rules and reach outside services only through ports. One adapter plugs each service into its port.](images/layers.svg)

- **Business rules** (`internal/domain`): photos, artists, series, tags, products, limited editions, books,
  shipping costs, orders, sites. This package only imports the standard library.
- **Use cases** (`internal/app`): publish a photo, place an order, accept a suggested tag… One file each.
  They only know the business rules and the **ports**: Go interfaces, all in
  [`internal/app/ports.go`](../internal/app/ports.go) and the files next to it.
- **Adapters** (`internal/adapters`): one package per outside service. Each one implements a port, and is
  the only place that imports the library of its service.

The entry points (`internal/web` and `cmd/graphorama`) turn a request into a use case call, and its result
into a page, a JSON answer or a line in the terminal. The choice of the adapters, from the configuration, is
made in one place: `cmd/server`.

This is the *hexagonal architecture*. It is not only a convention: `internal/archtest` reads the imports of
each package, and the tests fail if a layer reaches where it should not.

## Every integration is optional

| Port | Adapters | Without it |
| --- | --- | --- |
| Database | PostgreSQL | required |
| `PublicFileStore`, `PrivateFileStore` | local disk, S3 | local disk |
| `PaymentProvider` | Stripe | no purchase button |
| `PrintProvider` | Gelato | the photographer orders the prints |
| `Mailer` | SMTP | the messages go to the log |
| `TagSuggester` | any OpenAI-compatible service, Ollama | tags typed by hand |
| `ArchiveStore` | folder, S3 | no archive of the originals |

A half-configured integration, such as a key without its secret, stops the server on startup with a message
that says what to fix.

## What happens when a photo is published

1. The browser, or the `graphorama` command, prepares the files on the photographer's computer: three web
   sizes with the watermark, without metadata, a private copy without a watermark (to change it later), and a print file if the photo is for sale.
2. It asks the server for upload addresses. They are signed, valid for 15 minutes, and only write to a
   waiting area.
3. It sends the files straight to the storage.
4. It asks the server to publish. The server reads each web file from start to end and refuses those that
   carry metadata or are too large. It then moves the files to their final place and records the photo.

The server never resizes an image: this is what lets it run on the smallest machine.

## What happens when a print or a book is ordered

1. The server computes the amount from its own catalog, shipping costs included, and opens a payment page at
   Stripe. A print of a limited edition is reserved until this page expires.
2. Stripe calls the webhook. The server checks the signature and records the order. The same call received
   twice gives a single order. A limited print gets its number at this moment, the lowest free one: the
   database refuses to give the same number twice.
3. If Gelato is connected, the order is sent to it with a signed address of the print file or of the PDF of the book, as a draft to
   confirm unless the photographer chose otherwise. Its notifications then move the order forward. A limited
   print goes to the author of the photo, who signs it and ships it.

## Rules that protect the photos

- **Two storage areas.** `web` is public: reduced, watermarked files without metadata. `print` is private
  and only read through a signed address, valid for 15 minutes at most.
- **One site never sees another.** Every business table has a `portfolio_id`, every query filters by it,
  and foreign keys include it: a reference to a photo of another site is refused by the database itself.
- **Themes cannot reach the data.** Templates receive values ready to display, never a database access.
  Custom CSS is parsed and rewritten before it is served.
- **No secret in clear.** Passwords are hashed with Argon2id, API tokens are stored as hashes. With
  `SECRETS_KEY` set, as the installer does, the keys kept in the database are encrypted.

## Find your way in the code

```
cmd/server/             server: configuration, choice of the adapters, commands (user, token…)
cmd/graphorama/         command that publishes from the photographer's computer
internal/domain/        business rules
internal/app/           use cases and ports
internal/app/memory/    in-memory version of each adapter, for the tests
internal/adapters/      one package per outside service
internal/contracttest/  tests that every adapter of a port must pass
internal/web/           pages, administration, HTTP API, webhooks
internal/config/        environment variables
themes/default/         templates, styles and translations of the default theme
docs/, site/            this documentation, and what turns it into graphorama.app
```

To follow a feature from end to end, start from its route in `internal/web`, then open the use case it
calls. Publishing, for example, goes from `api.go` to `internal/app/publish_photo.go`.

## Add an adapter

To support another payment provider, for example:

1. write a package in `internal/adapters/` that implements `PaymentProvider`;
2. run the shared tests of this port, from `internal/contracttest`, against it: they say what the rest of
   the code expects;
3. add its import rule to `internal/archtest`;
4. read its settings in `internal/config`, document them in `.env.example`, and choose it in `cmd/server`.

Use cases and templates do not change. For a new port, also write the in-memory version in
`internal/app/memory`.

## Go further

The [specification](../SPEC.md) lists every requirement, with the identifiers (`F-22`, `S-01`…) quoted in the
code and in the commits. The [API reference](api.md) describes the routes open to other programs.
