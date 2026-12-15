# AGENTS.md

`board` is a Go terminal kanban app, with a local HTTP API (`board serve`), that stores its data in a SQLite database at `data/board.db` inside this repo (gitignored). **`SPEC.md` is the source of truth.** Read the relevant sections before you change anything. This file only covers how to work in this repo.

## Follow the spec; ask before deviating
- Implement what `SPEC.md` says. Do not add features, screens, flags or dependencies it doesn't describe, and do not skip the "Not in scope" list (section 1).
- If the spec looks wrong, incomplete or impractical, **stop and propose the deviation to the user** (what, why, alternative). Wait for approval before writing code that differs from it.
- If the spec is ambiguous, ask. Don't guess silently.

## Hard rules (from the spec)
- All Go code lives under `src/`. Module is `board`; `go.mod` is in `src/`.
- Dependency direction is `tui → tracker ← sqlitestore`, and `httpapi → tracker`.
  - `tracker` imports no other package from this module. It knows nothing about SQL, files, the terminal or HTTP.
  - `main` (`src/cmd/board`) is the only place that wires packages together.
  - Another UI must be able to use `tracker.Service` exactly as the TUI and `httpapi` do. Keep business logic out of `tui` and `httpapi`.
- Use only the libraries in SPEC section 4.2 (Bubble Tea v2 / Bubbles v2 / Lip Gloss v2 under `charm.land/...`, bubblezone v2, `modernc.org/sqlite`, `x/mod/semver`) plus the standard library. The HTTP API uses the standard library only. Don't use the old `github.com/charmbracelet/...` v1 import paths.
- Types in `tracker` carry no struct tags (no JSON tags; `httpapi` has its own JSON types).
- `Service` caches nothing. Every change is one short `Store.Update` transaction. Never keep a transaction open while waiting on the user.
- Changes apply fully or not at all. Invalid stored data is an error that names the table and row. Never skip data silently.
- Nothing is written outside the data folder (`data/` in the repo by default), including temp files.
- Migrations are append-only (SPEC 3.4). Never edit, reorder or remove a released step; add a new one.
- Key bindings are defined once and the help is generated from them.

## Code style
- Keep it straightforward and readable, but design for testability first. Interfaces and small abstractions are welcome wherever they let code be tested in isolation (stores, clocks, the filesystem, the user lookup, the HTTP client, the editor launcher, and so on).
- Define an interface in the package that uses it, and inject dependencies through constructors or struct fields instead of reaching for globals, `time.Now`, `os.*` or the network directly. The spec already does this with `tracker.Store` and `tracker.Clock`.
- Don't add abstractions that make nothing easier to test or understand.
- Comment where the code isn't clear on its own, and explain *why*, not *what*.
- Wrap errors with context and use the sentinel errors from SPEC 4.3 (`ErrNotFound`, `ErrInvalid`, `ErrExists`, `ErrConflict`, `ErrCycle`, `ErrCorrupt`).
- `gofmt` is the only formatter. Don't hand-wrap or fight it.

## Commands
Run from the repo root; every target runs inside `src/`.

| Command | Does |
|---|---|
| `make build` | builds `bin/board` |
| `make run` | builds and runs |
| `make serve` | builds and runs `board serve` (the HTTP API) |
| `make test` | `go test ./...` |
| `make vet` | `go vet ./...` |
| `make fmt` | `gofmt -w` |
| `make tidy` | `go mod tidy` |
| `make clean` | removes build output (never `data/`) |

`DATA_DIR=<absolute path>` on `make build`, `make run` or `make serve` points the binary at another data folder. `ADDR=<127.0.0.1 or [::1]>:<port>` on `make serve` changes the address (default `127.0.0.1:7878`).

## Testing
- Write tests together with the code, at the level described in SPEC section 11. Each new behavior gets a test; each bug fix gets a regression test.
- `tracker` is tested against the in-memory store and settable clock in `tracker/trackertest`, never against a real database.
- `sqlitestore` tests use a database file in `t.TempDir()`.
- **Never touch the real `data/` folder.** Tests never open it. To run the app, build it against a scratch folder: `make run DATA_DIR=<scratch>`.

## Definition of done
A task is finished only when:
1. `make tidy fmt vet test` passes. If anything fails or was skipped, say so with the output. Don't claim success.
2. New or changed behavior has tests.
3. `SPEC.md` matches the code. If behavior changed, update the spec in the same change. Spec changes are deviations, so they need the user's approval first.

For UI work, also run the app against a scratch `DATA_DIR` and check the screen you changed, keyboard and mouse. Say so if you couldn't.

## Plan
- `PLAN.md` splits the build into milestones M0–M17. Before working on a milestone, read its section: files, tests and "done when".
- `SPEC.md` wins if the two disagree. The plan's decisions (D1–D24) and assumptions (A1–A17) are already in the spec.
- Do one milestone at a time, and don't start the next one unless asked.
- When a milestone is finished (see Definition of done above), add `(done)` to its heading in `PLAN.md`, for example `### M0 — Scaffold (done)`.

## Git
- Do not commit, push, create branches or tags, or rewrite history unless the user asks.
- When asked for a commit message, use Conventional Commits.
- Don't commit `bin/`, `data/` or other build output.
