# CLAUDE.md

Graphorama: a free (AGPL-3.0), multi-portfolio photo gallery: dynamic showcase and sale of prints on demand. Written in Go. Runs on an ordinary server: container, or binary alone.

**Read `SPEC.md` before any task.** It is authoritative for the scope, the requirements (F-xx, S-xx, P-xx, Q-xx), the architecture and the milestones. Quote the requirement identifiers in commits and PRs.

## Rules never to break

- Never make a print file or an original public. The `print` bucket is private, only read through signed URLs (≤ 15 min).
- Web files contain no metadata (EXIF, GPS, XMP). A test checks it: do not disable it.
- Every business query filters by `portfolio_id`. Every new business table carries `portfolio_id`, and its references go through a composite foreign key `(id, portfolio_id)`.
- **Hexagonal architecture** (SPEC §6): `internal/domain` only imports the standard library; `internal/app` only knows the domain and its ports (`internal/app/ports.go`); a provider's module (AWS SDK, pgx, Stripe…) is only imported in its package under `internal/adapters/`. Only the `cmd/*` packages (composition roots) import adapters. `internal/archtest` checks it: do not loosen it.
- **Every integration is optional**: payment, printing, AI, email, S3, archive. The app must start with only a database and a local disk. Every new adapter provides an in-memory version (`internal/app/memory`) and passes the contract test suite of its port (`internal/contracttest`).
- **Themes**: no hard-coded style outside `themes/`. Templates only receive view models and capabilities (`CanSell`…), never a repository or an adapter. Custom CSS goes through the sanitizer (S-10).
- No secret in the repository. Use environment variables, documented in `.env.example`.
- The AI only receives web sizes without metadata, and its failure never blocks a publication. No AI tag is published without human approval.
- No sale of digital files, no trackers, no private galleries: out of scope (SPEC §3).
- Do not settle an open question of SPEC §13 on your own: report it.

## Conventions

- Go, latest stable version, a single module. Standard library first (`net/http`, `html/template`, `log/slog`, `embed`); an external dependency is justified in the PR.
- PostgreSQL with pgx, handwritten SQL. One numbered `.sql` migration per schema change in `internal/adapters/postgres/migrations/`, never an edit of a migration already merged.
- Errors: `fmt.Errorf("…: %w", err)`, exported business errors (`ErrDuplicatePortfolio`…) tested with `errors.Is`.
- Tests with `go test`, tables of cases when readable. Integration tests use a real PostgreSQL and a real S3 server (testcontainers-go); `go test -short` skips them.
- Everything in English: code, comments, log and error messages, CLI output, scripts. `internal/archtest` fails on French text. Only the installer also speaks French (F-56): its translations are in the table at the top of `tools/install/install.sh`.
- Interface in French and in English (F-55). In a template or in `internal/web`, the English text is the key (`{{t "Cart"}}`) and its French translation goes in `themes/default/locales/fr.json`; a test checks that none is missing. Emails have one file per language.
- Public documentation in both languages: `README.md` and `README.fr.md`, `docs/` and `docs/fr/`. Update both in the same PR.
- Commit messages in English, imperative, with the requirement identifier: `F-22: add the watermark to the CLI`. No link to a Claude session in commits, PRs or files.

## Commands

```
docker compose up --build        # app + PostgreSQL, on http://localhost:8080
go run ./cmd/server              # local server (reads .env if present; database through docker compose up db)
go test ./...                    # all the tests (integration through Docker)
go test -short ./...             # unit tests only
gofmt -l . && go vet ./...       # format and analysis
go run honnef.co/go/tools/cmd/staticcheck@2026.2.2 ./...
docker build -t graphorama .
```

## GitHub

- Repository `almageste/graphorama`, protected `main` branch. One branch and one PR per task, green GitHub Actions CI before merging.
- PRs quote the requirement identifiers and the milestone concerned.

## Order of work

Follow the milestones in the order of the table of SPEC §12 (after J5: translation, J8, J6, then the public opening, JO). A milestone is done when its acceptance criteria are checked by tests or a demonstration.
