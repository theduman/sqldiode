# AGENTS.md

Guide for AI coding agents (and humans) working on this repository.

sqldiode is a read-only terminal browser for MySQL 8+ with a built-in MCP server (`sqldiode mcp`) that lets AI agents read the same connections. **It must never be able to change a database.** Every change is judged against that first.

## Layout

| Path | What it is |
|------|------------|
| `cmd/sqldiode` | CLI entry point: TUI, `passwd`, `mcp`, `-version` |
| `internal/readonly` | The ONLY package that talks to MySQL. `guard.go` (CheckSQL / CheckFragment) and `readonly.go` (read-only sessions, KILL QUERY on cancel) |
| `internal/query` | Builds the SELECTs the TUI sends; user-typed WHERE / ORDER BY go through `readonly.CheckFragment` |
| `internal/schema` | Table, column, index and FK metadata from information_schema |
| `internal/mcpserver` | MCP tools: `list_connections`, `list_tables`, `describe_table`, `query` |
| `internal/ui/app` | Bubble Tea model: buffers, sidebar, popups, keys, mouse |
| `internal/tuikit` | Reusable UI pieces: grid, picker, keys, textinput, style |
| `internal/config` | `~/.config/sqldiode/connections.yaml`; passwords live in the OS keyring, never in the file. `keysfile.go`: `keys.yaml`, the keys the user changed |
| `internal/testdb` | Test-only helpers: throw-away `apptest_*` databases, attack lists, snapshots |
| `docs/`, `mkdocs.yml` | User documentation (MkDocs Material, published to GitHub Pages by `.github/workflows/docs.yml`). `docs/keys.md` is generated from the help screen: `UPDATE_DOCS=1 go test ./internal/ui/app -run TestKeysDoc` |

## Read-only rules (do not break)

1. Only `internal/readonly` (and test-only `internal/testdb`) may import `database/sql` or the MySQL driver. `imports_test.go` enforces it.
2. Every statement goes through `DB.Query` / `DB.QueryLimit`, which run `CheckSQL` first. The only other statements are `SELECT CONNECTION_ID()` and `KILL QUERY <own id>`; an AST test enforces this.
3. Every connection is opened with `transaction_read_only = 1` and without `ANSI_QUOTES` / `NO_BACKSLASH_ESCAPES`. Do not remove these session params.
4. Never loosen the guard (allowed statement forms, forbidden words, comment / `;` / backslash-quote rules) without new tests in `guard_test.go` and `attack_test.go`.
5. A new way to reach the database (tool, command, feature) must be added to the attack tests: run `Env.Attacks()` through it and compare `Env.Snapshot()` before and after.

## Build and test

```sh
go build ./...
go vet ./...
go test ./...            # add -race before a PR
gofmt -l .               # must print nothing
staticcheck ./...        # honnef.co/go/tools/cmd/staticcheck
govulncheck ./...        # golang.org/x/vuln/cmd/govulncheck
```

Database tests need a local MySQL 8.4 on `127.0.0.1:3306` with a passwordless `root` (they skip when it is not reachable; with `SQLDIODE_REQUIRE_DB=1`, as in CI, they fail instead):

```sh
docker run -d --name mysql -p 127.0.0.1:3306:3306 -e MYSQL_ALLOW_EMPTY_PASSWORD=yes mysql:8.4
```

Tests only touch databases and users named `apptest_*` and drop them afterwards. Never point tests at a non-local server.

## Conventions

- Go version and toolchain are pinned in `go.mod`; keep `go mod tidy` clean.
- Errors and UI text are short and say what to do next. No panics in non-test code.
- Keep the TUI keys vim-like and consistent with the sister project mongodiode; the help screen (`?`) is generated from `internal/ui/app/keymap.go`.
- The action names in `keys.yaml` (`actionNames` in `keymap.go`, else the action itself) are in users' files: do not rename them, and use the same name in both apps. Hints on the screen take the key from `keymap.Hint(name)`, never a fixed one.
- Update `README.md`, the pages in `docs/` and `CHANGELOG.md` with every user-visible change. Check the docs with `mkdocs build --strict`.

## Pull requests

- One topic per PR, with tests. CI (vet, race tests on Linux + MySQL, Windows build, gofmt, staticcheck, govulncheck) must pass; the separate macOS workflow should pass too, unless GitHub cancelled it for lack of runners.
- Describe how you verified the change. If it touches `internal/readonly`, `internal/query` or `internal/mcpserver`, say which attack tests cover it.
