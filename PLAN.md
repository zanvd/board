# board — Implementation plan

This plan sets the order of work for building `board` as described in `SPEC.md`. The spec stays the source of truth. **The plan was approved on 2026-11-26, and its decisions and assumptions are now in `SPEC.md`. Addendum A (section 7, the HTTP API) was approved on 2026-12-08. Milestones marked (done) are implemented.** Coding starts only when you ask, one milestone at a time.

Written 2026-11-26. Toolchain: Go 1.27.1. The local module cache already has `charm.land/bubbletea/v2` v2.0.9, `charm.land/bubbles/v2` v2.2.1 and `charm.land/lipgloss/v2` v2.0.6.

## 1. Decisions from the planning Q&A

These change or sharpen the spec. All of them are now in `SPEC.md`.

| # | Decision | SPEC sections |
|---|---|---|
| D1 | `updated_at` changes only when the summary, description or status changes. That covers `UpdateTask` and a `MoveTask` into another column. Rank-only moves, links and comments never change it. The rule "refresh the draft's base `updated_at` after each link/comment change" is dropped: with D1 it isn't needed, and it would hide an edit made in another window. The "changed in another window" note then means that a draft field changed elsewhere. | 2 (Task), 4.3 (`UpdateTask`, `MoveTask`), 5, 8.1 (Saving) |
| D2 | `?` toggles help only when no text field has focus, like `q` and `s`. In a dialog's multi-line field, `enter` inserts a newline and `ctrl+s` submits the dialog. `enter` still submits from single-line fields, choice fields and the [OK] button. | 8.3 |
| D3 | `shift+←/→` (`H`/`L`) moves the card to the **end** of the neighbouring column, and the selection follows it. | 8.3 |
| D4 | A new test-support package, `src/tracker/trackertest`, holds the in-memory `Store` and a settable clock. tracker's tests are in `package tracker_test` and pass a `trackertest.Clock` to `NewService`. The tui tests use the same store. | 4.1, 11 |
| D5 | The dialog component takes custom buttons, with [OK] [Cancel] as the default. The save-conflict dialog has [Overwrite] [Reload] [Cancel]. Cancel closes it and keeps the draft unsaved, so the next `ctrl+s` asks again. | 5, 8.1 (Dialogs) |
| D6 | If a task draft has unsaved changes, `q` and `ctrl+c` ask "Discard unsaved changes and quit?". Pressing `ctrl+c` again in that dialog quits anyway. | 8.1, 8.3 |
| D7 | Before comparing versions, the update check strips a `git describe` suffix (`-<n>-g<hash>`, `-dirty`) from the current version. If what's left still isn't valid semver (`dev`, a bare commit hash), it's treated like `dev`: the latest version is reported but never marked as newer. A `tag_name` without a leading `v` gets one added. | 7 |
| D8 | An existing task opens with focus on the right pane (links and comments), so the letter keys work right away. A task just created from the board opens with focus in Description. | 8.1 (Task) |
| D9 | A comment's ID is an `INTEGER PRIMARY KEY AUTOINCREMENT` assigned by SQLite. It's unique across all comments, never reused, and not shown in the UI. `task_id` is only a foreign key, with an index. Comments are written one row at a time through new `Tx` methods (`AddComment`, `UpdateComment`, `DeleteComment`), and `SaveTask` no longer touches them. | 2 (Comment), 3.2, 3.3, 4.3, 4.4, 8.1, 11 |

## 2. Assumptions (gaps filled)

These fill places where the spec said nothing. They're approved and now in `SPEC.md`.

**Domain**
- **A1** Ranks stay dense (0…n-1). Every operation that changes which tasks are in a column renumbers the affected columns: create, move, a status change through `UpdateTask`, and delete. Only tasks whose rank changed are saved. Loading tolerates gaps and ties (sorted by rank, then number). A negative rank is an invalid row.
- **A2** In `MoveTask(id, status, position)`, `position` is the task's final index in the target column, counted without the task itself and clamped to `[0, n]`. The same status means a reorder. Dropping a card "before card X" uses the index of X once the dragged card is removed.
- **A3** Links:
  - "A parent B" replaces any parent A already had, mirroring the `child` rule.
  - Duplicate `related` links are checked in both directions.
  - Blocking cycles (A blocks B, B blocks A) are allowed, because the spec only rejects parent cycles.
  - Errors: a link to the task itself or to another project gives `ErrInvalid`, an unknown ID gives `ErrNotFound`, and a parent cycle gives `ErrCycle`.
  - `RemoveLink` accepts all five kinds, and returns `ErrNotFound` when no such link exists.
- **A4** Text: project names and summaries are trimmed and must not be empty. Comment bodies lose trailing whitespace and must not be empty. Descriptions are stored as typed.
- **A5** `ParseID` accepts `^[A-Z][A-Z0-9]{1,9}-[1-9][0-9]*$`. The TUI uppercases project keys and task IDs as they're typed, and `tracker` still validates them.
- **A6** Ordering: projects by key, comments by ID. Resolved links are grouped as Parent, Children, Blocks, Blocked by, Related, each sorted by task number.
- **A7** Load validation runs in `sqlitestore` with `tracker`'s validators:
  - projects: key format, name, `next_task_number ≥ 1`
  - tasks: `id == FormatID(project_key, number)`, number ≥ 1, summary, status, rank ≥ 0, timestamps
  - links: stored kind, target in the same project, not the task itself, at most one parent per task
  - comments: id ≥ 1, body, timestamps

  Errors read like `tasks row "PROJ-3": invalid status "doing"` and wrap `ErrInvalid`. The parent-cycle walk keeps a visited set, so a cycle written by hand is reported instead of looping forever.

**UI**
- **A8** Navigation is a stack.
  - `esc` goes back one screen, and does nothing on Projects.
  - Opening a linked task adds it on top.
  - [Projects] goes back to the start.
  - [Board] returns to the current project's board, and is dimmed when no project is open.
  - [Settings] or `s` opens Settings on top.
  - Every way of leaving a task view with unsaved changes asks first.
- **A9** Settings keys, which 8.3 doesn't list: `↑/↓` or `j/k` move between the two active rows, and `enter` or `space` toggles the setting or runs the check. The Database row is display-only.
- **A10** Confirmations: deleting a task (`d`) or a comment (`x`) asks y/n. Removing a link (`x`) doesn't ask, since it's easy to add again. Discarding unsaved changes asks y/n. Deleting a project requires typing its key.
- **A11** Task view focus order: Summary → Status → Description → right pane. `tab` moves forward and `shift+tab` back, in dialogs too.
  - The right pane is one list (links, then comments) with a cursor. `enter` opens the selected link, `e` edits the selected comment and `x` removes the selected item.
  - `a` and `c` work whenever no text field has focus.
  - `ctrl+s` and `ctrl+e` work whatever has focus.
- **A12** Sizes:
  - The board needs at least 60 columns, and shows "terminal too small" below that.
  - The task view stacks its panes below 100 columns.
  - Status messages clear after 4 s.
  - A card shows an ID line plus the summary wrapped to 2 lines, cut off with `…`.
- **A13** The mouse wheel scrolls the column or pane under the cursor without moving the selection. The next key press that moves the selection scrolls back to it.
- **A14** Comment times are shown in local time as `2006-01-02 15:04`.
- **A15** External editor:
  - The command is `$VISUAL`, then `$EDITOR`, then `vi`, split with `strings.Fields` so `code --wait` works.
  - The temp file is `data/description-*.md`, and it's removed afterwards even if something fails.
  - If the editor exits with an error, an error is shown and the draft stays as it was.
  - Trailing newlines added by the editor are trimmed.
- **A16** The update check at startup stays silent unless it finds a newer release, so being offline shows nothing. "Check now" shows every outcome.
- **A17** After a reload, the selection stays on the same project key or task ID. If that item is gone, the selection keeps its index, clamped to the list.

## 3. Implementation notes and pitfalls

1. **Never use `INSERT OR REPLACE`.** With foreign keys on, REPLACE deletes the old row first, so `ON DELETE CASCADE` would wipe a project's tasks, or the links other tasks have to this task. `SaveProject` and `SaveTask` use `INSERT … ON CONFLICT(…) DO UPDATE`. Regression tests: saving a project keeps its tasks, and saving a task keeps its comments and the links other tasks declare to it.
2. **`BEGIN IMMEDIATE` through `database/sql`.** `BeginTx` sends a deferred `BEGIN`.
   - `Update` and the migration run on a pinned `*sql.Conn` with explicit `BEGIN IMMEDIATE`, `COMMIT` and `ROLLBACK` (a deferred rollback covers errors and panics).
   - The `Tx` implementation works through a small `querier` interface that both `*sql.Conn` and `*sql.Tx` satisfy.
   - `View` uses `BeginTx` with `ReadOnly`. In WAL mode its snapshot stays consistent from its first read.
   - Fallback: modernc's `_txlock=immediate` DSN option.
   - Migrations need a pinned connection in any case, because `PRAGMA foreign_keys=OFF` applies per connection.
3. **Connection pragmas** go in the DSN (`_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)`), so every connection in the pool gets them. Build the DSN as a `file:` URI with an escaped path, so a data folder containing spaces, `?` or `#` still works. Check the parameter names against the pinned modernc version.
4. **`PRAGMA data_version` is per connection.**
   - `Watch` keeps its own `*sql.Conn` for as long as it runs, and never writes on it.
   - Its channel has a buffer of 1 and sends never block, so signals coalesce.
   - The channel is closed when `ctx` is cancelled or a query fails.
   - The poll interval is an unexported field, so tests can shorten it.
5. **`PRAGMA user_version`** doesn't accept bound parameters, so the integer is formatted into the statement.
6. **Time.**
   - The service stores `clock.Now().UTC().Round(0)`. `Round(0)` drops Go's monotonic clock reading.
   - Timestamps are compared with `Equal`.
   - With a fixed clock every save gets the same `updated_at`, so conflict tests must move the clock forward (`trackertest.Clock.Advance`).
7. **Cleanup on delete.**
   - `DeleteTask` removes references from the other tasks itself and saves them, so it behaves the same on the memory store.
   - In SQLite, `ON DELETE CASCADE` is the backstop.
   - The memory store mimics the constraints the service relies on: the project must exist, IDs are unique, and deletes cascade.
8. **Comment IDs (D9).**
   - `Tx.AddComment` takes the new ID from `LastInsertId`.
   - `AUTOINCREMENT` keeps the highest ID ever used in `sqlite_sequence`, so even the newest comment's ID isn't reused after it's deleted. A plain `INTEGER PRIMARY KEY` could reuse it.
   - The memory store keeps a comment counter that only goes up. The counter is part of the copied state, so a rolled-back `Update` rolls it back too, as SQLite does.
   - The service checks that a comment belongs to the given task before editing or deleting it. A stale window then gets `ErrNotFound`, never another task's comment.
9. **Mouse.**
   - Screens turn bubblezone hits into semantic messages such as `cardPressed{id}`, `cardDropped{id, before}`, `columnDropped{id, status}` and `rowClicked{…}`. The logic and the tests work on those messages, so model tests don't need real screen positions.
   - Zone IDs follow the pattern `card:<id>`, `col:<status>`, `add:<status>`, `tab:<name>`, `chip:<status>`, `link:<id>`, `btn:<label>`.
   - The root model owns one `*zone.Manager` instead of using the global one.
10. **Bubble Tea v2 API**, checked against v2.0.9 in the module cache:
    - `View() tea.View`, with `AltScreen` and `MouseMode = tea.MouseModeCellMotion`
    - `tea.KeyPressMsg`
    - `tea.MouseClickMsg`, `MouseReleaseMsg`, `MouseMotionMsg`, `MouseWheelMsg`
    - `tea.RequestBackgroundColor`, answered by `tea.BackgroundColorMsg` with `IsDark()`
    - `lipgloss.LightDark`
    - `tea.ExecProcess`

    **bubblezone v2 and `modernc.org/sqlite` aren't in the cache.** M0 confirms that bubblezone v2 targets Bubble Tea v2 and pins both versions.
11. **`go mod tidy` drops modules nothing imports yet**, so each dependency is added in the milestone that first imports it.

## 4. Package design

### `tracker`
| File | Contents |
|---|---|
| `status.go` | `Status` and its 4 constants, `Statuses`, `Label()`, `Valid()` |
| `ids.go` | `FormatID`, `ParseID`, `ValidateKey` |
| `model.go` | `Project{Key, Name; NextTaskNumber}`, `Task{ID, ProjectKey; Number; Summary, Description; Status; Rank; CreatedAt, UpdatedAt; Links; Comments}`, `Links`, `Comment{ID int64; Author; CreatedAt, UpdatedAt; Body}` with `Edited()`. Each of `Project`, `Task` and `Comment` has a `Validate() error` method, used by the service before saving and by `sqlitestore` on load. `ValidateSummary` and `ValidateCommentBody` check text the service has before it has a whole `Task` or `Comment`. |
| `links.go` | `LinkKind` (`parent`, `child`, `blocks`, `blocked_by`, `related`) with `Valid()` and `Label()`, the mapping to the declaring side, the parent-cycle walk |
| `errors.go` | `ErrNotFound`, `ErrInvalid`, `ErrExists`, `ErrConflict`, `ErrCycle` |
| `store.go` | `Store` and `Tx`, exactly as in SPEC 4.3 |
| `service*.go` | `Service`, `Clock`, `SystemClock`, `NewService(store, clock)` and the operations below, split by area |

Service API. The spec names the operations but not their return types, so the types below are my proposal:
```go
ListProjects() ([]ProjectSummary, error)          // ProjectSummary{Project; Counts map[Status]int}
CreateProject(key, name string) (Project, error)
RenameProject(key, name string) error
DeleteProject(key string) error
Board(key string) (Board, error)                  // Board{Project; Columns []Column}; Column{Status; Tasks []Task}
Task(id string) (TaskDetail, error)               // TaskDetail{Task; Links []LinkedTask}; LinkedTask{Kind; ID, Summary; Status}
CreateTask(key string, t NewTask) (Task, error)   // NewTask{Summary, Description; Status}
UpdateTask(id string, u TaskUpdate) (Task, error) // TaskUpdate{Summary, Description; Status; BaseUpdatedAt}
MoveTask(id string, status Status, position int) error
DeleteTask(id string) error
AddComment(id, author, body string) (Comment, error) // Comment.ID comes from the store
EditComment(id string, commentID int64, body string) error
DeleteComment(id string, commentID int64) error
AddLink(id string, kind LinkKind, otherID string) error
RemoveLink(id string, kind LinkKind, otherID string) error
```
Internal helpers:
- `loadProject(tx, key)`
- `loadTask(tx, id)`, which returns the task and all its project's tasks, because links and ranks need the other tasks
- `placeInColumn(tasks, id, status, pos)`, which returns only the tasks it changed
- `resolveLinks(task, siblings)`

### `tracker/trackertest` (D4)
- `NewStore() *Store`. `View` gets a snapshot `Tx` whose writes fail. `Update` works on a deep copy and keeps it only if `fn` returns nil.
- Comment IDs come from a counter that only goes up and is part of the copied state (note 8).
- `Store.FailOn(func(op, arg string) error)` injects failures for the "no partial change" tests, for example failing the second `SaveTask`.
- `Clock`, with `Now()`, `Set(t)` and `Advance(d)`.

### `sqlitestore`
| File | Contents |
|---|---|
| `store.go` | `Open`, plus `open(path, steps)` for tests, `Close`, `View`, `Update` |
| `migrations.go` | `var migrations []string`, `migrate(conn, steps)` |
| `tx.go` | the `Tx` writes, including the single-row comment writes |
| `load.go` | row scanning and the A7 validation |
| `settings.go` | `GetSetting`, `SetSetting` |
| `watch.go` | `Watch` |

### `config`
`Settings{CheckUpdatesOnStartup bool}`, `Default()`, the `Store` interface from SPEC 6, `Load`, `Save`, and a constant for the `check_updates_on_startup` key. Only `"true"` and `"false"` parse.

### `update`
- `Doer interface{ Do(*http.Request) (*http.Response, error) }`
- `Checker{Client Doer; Repo, Current string}`
- `Result{Latest, URL string; Newer bool}`
- `ErrNotConfigured`
- `Check(ctx)`:
  - sets a 5 s timeout
  - sends `Accept: application/vnd.github+json` and `User-Agent: board/<version>`
  - returns an error naming the status code on any non-200 response

Tests send requests to an `httptest` server through a custom transport, so the struct stays as specified and needs no base-URL field.

### `version`
`var Version = "dev"`, `var Repo = ""`.

### `tui`
| File | Contents |
|---|---|
| `app.go` | the root `Model`: screen stack, dialog, size, styles, status message, update banner. `Init` asks for the background colour, starts the watch and the startup check. `View` uses `zone.Scan`, the alt screen and cell-motion mouse mode. |
| `deps.go` | `Deps{Service *tracker.Service; Settings config.Store; Checker UpdateChecker; Changes <-chan struct{}; Author, DBPath, DataDir, Version string; Editor EditorLauncher}`, and `Run(Deps) error` |
| `screen.go` | the `screen` interface: `Update`, `View(w, h)`, `Reload() error`, `TextFocused() bool`, `Crumb()`, `Keys() help.KeyMap` |
| `keys.go` | every `key.Binding`, defined once; the help is generated from them |
| `styles.go` | `Styles`, built from `isDark` |
| `dialog.go` | the modal: single-line, multi-line and choice fields, custom buttons, inline validation, mouse |
| `projects.go`, `board.go`, `task.go`, `settings.go` | the screens |
| `editor.go` | the `EditorLauncher` interface and its implementation, with environment lookup injected |
| `msgs.go` | `dataChangedMsg`, `statusMsg` and `clearStatusMsg{seq}`, `updateResultMsg`, `editorDoneMsg`, the semantic mouse messages |

### `cmd/board`
`main.go` declares `var dataDir string`. `run(args, stdout, stderr) int` follows steps 1–7 of SPEC 9. The helpers `checkDataDir(dir) error` and `author(lookup, getenv) string` take their dependencies as arguments, so they can be tested.

## 5. Milestones

Every milestone ends with `make tidy fmt vet test` passing, and its tests are written together with the code. M5 and M6 depend only on M0, so they can be done at any point after it. In the test lists, **bold** items come from SPEC 11.

**Model and effort.** Each milestone names the model and effort I propose for the session that implements it:
- **Opus 5.5** where correctness is subtle, or where the milestone sets patterns that later ones copy. `xhigh` for the two hardest (M4, M10), `high` for the rest.
- **Sonnet 5.5** for code the spec pins down well, and for screens that follow an existing pattern.
- **Haiku 5.5** for M5, a tiny package the spec defines completely.

### M0 — Scaffold (done)
- **Model:** Sonnet 5.5, `medium`. Mostly boilerplate. The one judgment call is checking that bubblezone v2 targets Bubble Tea v2.
- **Files:**
  - `bin/` and `data/` added to the existing `.gitignore`, which only has `.idea` so far
  - `Makefile` per SPEC 10, with `git describe … 2>/dev/null || echo dev` as the version fallback and a check that `DATA_DIR` is absolute
  - `README.md`
  - `src/go.mod` with `module board` and `go 1.27`
  - `src/version`
  - a minimal `src/cmd/board`: the `-version` flag, the data-folder check and its exit message
- **Versions:** confirm and pin bubblezone v2 and modernc (note 10).
- **Tests:** `checkDataDir` with an empty, a relative and an absolute path.
- **Done when:**
  - `make build` produces `bin/board`, and `bin/board -version` prints the version.
  - A binary from a plain `go build` exits with the "build with make" message (acceptance check 8).

### M1 — `tracker` types and validation (done)
- **Model:** Sonnet 5.5, `medium`. Types and validators come straight from the spec.
- **Files:** `status.go`, `ids.go`, `model.go`, `links.go`, `errors.go`, `store.go`.
- **Tests:**
  - **key validation**: valid, too short, too long, lowercase, leading digit
  - `FormatID`/`ParseID` round trip and rejected IDs
  - validity and labels of `Status` and `LinkKind`
  - the validators

### M2 — `tracker/trackertest` (done)
- **Model:** Sonnet 5.5, `high`. Small, but every tracker test relies on its copies and rollback being exact.
- **Contents:** the memory store, the clock, failure injection.
- **Tests:**
  - `Update` rolls back when `fn` returns an error.
  - Copies are isolated: changing a loaded task doesn't change the store.
  - `View` refuses writes.
  - Deletes cascade.
  - Comment IDs keep going up after the newest comment is deleted, and a rolled-back `Update` doesn't use one up.

### M3 — `tracker.Service` (done)
- **Model:** Opus 5.5, `high`. All the business rules live here: ranks, link rules, parent cycles, all-or-nothing changes.
- **Order:** projects → create, board and task → ranks and moves → update and conflict → delete → comments → links.
- **Tests:**
  - Projects: **a duplicate key gives `ErrExists`**.
  - Numbering: **new IDs skip deleted ones**; a new task goes to the end of its column.
  - **Ranks** stay dense after a move, a reorder, a status change and a delete (A1, A2). Only changed tasks are saved, counted through the memory store.
  - **`ErrConflict`** from `UpdateTask`, using a clock that moves forward.
  - `updated_at` doesn't change on rank moves, links or comments, and does change on a move to another column (D1).
  - **Inverse links** resolve (children, blocked by, symmetric related). **Links can be added by inverse kind** (`blocked_by`; `child` replaces the old parent). Duplicates are ignored.
  - Links to the task itself, **to another project**, to unknown IDs and **parent cycles** are rejected.
  - **Deleting a task removes references to it**, and its children lose their parent.
  - **Comments can be added, edited and deleted**; `Edited()` works; `AddComment` returns the ID the store assigned; editing or deleting a comment that isn't on the given task gives `ErrNotFound`.
  - **A failed operation leaves no partial change**: a failure injected partway through `MoveTask`, `DeleteTask` or `AddLink` leaves the store unchanged.

### M4 — `sqlitestore` (done)
- **Model:** Opus 5.5, `xhigh`. The subtlest code in the project: transactions on pinned connections, migrations with foreign keys off, concurrent writers, `data_version`.
- **Order:** open, pragmas and migration → `Tx` writes and loads → load validation → settings → `Watch`.
- **Migration:** v1 is the schema from SPEC 3.2.
- **Tests** (database file in a temp dir):
  - **projects, tasks, links and comments round-trip**
  - **the first open creates the latest version, and reopening changes nothing**
  - **an older database migrates and keeps its rows**, via `open(path, steps)` with a made-up v2 step
  - **a newer version is refused** with the message from the spec
  - **a failing step leaves the version and schema unchanged**
  - **deleting a project removes its tasks, links and comments**
  - **comment IDs aren't reused after the newest comment is deleted, and saving a task leaves its comments unchanged**
  - **`Update` rolls back** on error
  - **two `Store`s create tasks concurrently** (e.g. 2 × 50 goroutines): all IDs are unique and none are lost
  - **`Watch` signals when another store commits**, and stops on cancel
  - **invalid rows** (bad status, bad link kind, malformed ID) **give an error naming the table and row**
  - **timestamps round-trip exactly**
  - deleting or updating a missing project, task or comment gives `ErrNotFound` (`RowsAffected` is 0), like the memory store
  - the REPLACE regression tests (note 1)
  - settings: get, set, missing key

### M5 — `config` (done)
- **Model:** Haiku 5.5, `medium`. Two functions and three tests.
- **Tests** against a map-backed fake: **missing keys give the defaults**, **settings round-trip**, **an invalid value gives an error naming the key**.

### M6 — `update` (done)
- **Model:** Sonnet 5.5, `medium`. A small HTTP client. The version cleanup (D7) needs care.
- **Tests** against `httptest`:
  - **newer, same, older, `dev`, not configured, HTTP error** (404 and 500)
  - malformed JSON
  - a `git describe` suffix (D7)
  - a tag without a `v`

### M7 — TUI foundation and wiring (done)
- **Model:** Opus 5.5, `high`. Sets the screen, dialog, key and mouse patterns that every later screen copies, on Bubble Tea v2 APIs.
- **Root model:**
  - the screen stack (A8)
  - a header with the app name, breadcrumb and clickable tabs
  - a footer with short help, full help on `?`, status messages that clear themselves, and the update banner
- **Shared parts:** light and dark styles, the keymap, the dialog component (D2, D5), the watch loop, the startup check (A16).
- **Wiring:** the complete `main` from SPEC 9, with an empty placeholder Projects screen.
- **Tests:**
  - dialogs: `tab`/`shift+tab` between fields, `enter` vs `ctrl+s` in multi-line fields, inline validation, custom buttons and their mouse messages
  - `?` is ignored while a text field has focus
  - the help lists every binding of the active screen
  - a status message is cleared only by its own `seq`
  - `dataChangedMsg` triggers `Reload` and starts waiting for the next signal

### M8 — Projects and Settings screens (done)
- **Model:** Sonnet 5.5, `high`. Two simple screens that follow the M7 patterns.
- **Projects:** the list with counts, the empty-list hint, the `n`, `r` and `d` dialogs (delete needs the key typed), open with `enter`, click to select and click again to open.
- **Settings:** version, database path, the startup-check toggle, "Check now" (A9).
- **Tests:**
  - opening a project with `enter` and with two clicks
  - create, rename and delete, including validation errors
  - **toggling the startup check saves it**
  - each "Check now" outcome, with a fake checker
  - a reload keeps the selection (A17)

### M9 — Board (done)
- **Model:** Opus 5.5, `high`. Column layout, per-column scrolling, and drag and drop.
- **Layout:** column headers (label, count, `+`), cards, per-column scrolling, the "terminal too small" message (A12).
- **Keys:** those in SPEC 8.3 with D3 applied, plus `n`, `d` and `r`.
- **Mouse:** click to select and open, drag and drop (A2), wheel (A13).
- **Deleted elsewhere:** if the project is deleted elsewhere, a message is shown and the app goes back.
- **Tests:**
  - **navigation** across and within columns, including empty columns
  - **`shift+→` moves the card** to the end of the next column, and the selection follows (D3)
  - `K`/`J` reorder, including at the top and bottom
  - dropping before a card, on a column, and on itself (which counts as a click)
  - the delete confirmation
  - a reload keeps the selection

### M10 — Task view (done)
- **Model:** Opus 5.5, `xhigh`. The most state in one place: draft, conflicts, live refresh, the external editor, focus.
- **Layout and focus:** two panes, stacked when narrow. Summary input, status chips, Description textarea, the right-pane list (A11), initial focus (D8).
- **Saving:** the draft and its unsaved-changes flag, `ctrl+s`, the conflict dialog (D5).
- **Links and comments:** their dialogs, and `ctrl+e` for the external editor (A15). Comments show author, time and "(edited)", with no ID (D9).
- **Live refresh:** the "changed in another window" note; if the task is deleted elsewhere, a message is shown and the app goes back.
- **Confirmations:** for leaving and quitting with unsaved changes (D6).
- **Tests:**
  - **opening a task from the board**
  - saving
  - the conflict dialog: Overwrite saves over the newer version, Reload drops the draft, Cancel keeps it
  - a link or comment change keeps the draft, and the next save doesn't conflict
  - the confirmations for leaving and quitting with unsaved changes
  - opening a linked task adds it on top, and `esc` returns
  - the editor flow with a fake launcher: the temp file is in the data folder and is removed afterwards

### M11 — Acceptance and docs (done)
- **Model:** Opus 5.5, `high`. Driving two terminals and spotting what's wrong takes judgment more than code.
- Go through SPEC 12 by hand with `make run DATA_DIR=<scratch>`. That includes two terminals on the same scratch database (live refresh, creating tasks at the same moment, the stale-edit conflict) and a build with `REPO=charmbracelet/bubbletea VERSION=v0.0.1`.
- Check every screen with both the keyboard and the mouse.
- Bring `SPEC.md` and `README.md` up to date with anything that drifted.

### M12 — Linked tasks replace the task view (done)
- **Model:** Opus 5.5, `medium`. A small change to navigation in the task view.
- **Problem:** following links stacked one task view per task, so `esc` had to go back through every task visited.
- **Change:** opening a linked task replaces the current task view instead of adding it on top, so `esc` from any task returns to the board. The root gets a `replace` next to `push` in the `host` interface.
- **Unsaved changes:** opening a link from a task with unsaved changes asks "Save changes to PROJ-1?" with [Save] [Discard] [Cancel], and [Cancel] has focus. Save saves as `ctrl+s` does and then opens the linked task. If the save doesn't happen (empty summary, or the conflict dialog), the current task stays open.
- **Spec:** SPEC 8 navigation and the Task section describe the new behavior.
- **Supersedes** (those entries are left as written):
  - A8: "Opening a linked task adds it on top." It now replaces the task view.
  - A10: "Discarding unsaved changes asks y/n." That still holds for leaving and quitting, but opening a linked task asks [Save] [Discard] [Cancel].
  - M10 test: "opening a linked task adds it on top, and `esc` returns." It is replaced by the first test below.
- **Tests:**
  - following links keeps one task view, and `esc` returns to the board, with keys and the mouse
  - the save question: Save saves and opens the linked task, Discard drops the draft and opens it, Cancel stays with the draft
  - Save with an empty summary or a conflict stays on the current task
  - Save or Discard after the linked task was deleted elsewhere stays on the current task and says why
  - the current task deleted elsewhere while the question is open closes the question and returns to the board
  - if the task can't be read back right after Save because it is gone, the app returns to the board and the linked task doesn't replace it

## 6. Acceptance checks (SPEC 12)

| # | How it's checked | Notes |
|---|---|---|
| 1 | `make tidy fmt vet test` | after every milestone |
| 2 | `make build DATA_DIR=<scratch>`, then the first run creates `<scratch>/board.db` and opens Projects; after a plain `make run`, `git status` shows nothing from `data/` | `data/` goes into `.gitignore` in M0 |
| 3 | create, edit, move (keys and drag), reorder and delete; inspect the rows with `sqlite3` on the scratch database | M9, M10 |
| 4 | add a link and check its inverse; try a link to another project | M10 |
| 5 | two terminals on one scratch database: live refresh, unique IDs, conflict dialog | M11 |
| 6 | ~~a build with `REPO=charmbracelet/bubbletea VERSION=v0.0.1` shows the banner at startup and from "Check now"; a build without `REPO` stays silent~~ | ~~needs network access~~ see 8 |
| 7 | the database path appears in Settings; turning the startup check off survives a restart | M8 |
| 8 | a plain `go build` binary exits with the "build with make" message | M0 |

## 7. Addendum A: HTTP API

> **Status: approved 2026-12-08.** This section plans SPEC section 13. Its decisions are in `SPEC.md`, and the edits in SPEC 13.14 have been made to the earlier spec sections and `AGENTS.md`. Nothing in it is built until you ask for a milestone.

The API is a second client of `tracker.Service`, next to the TUI. It is designed for two clients that come later: a web UI, which is a separate project, and an MCP server layered as MCP → API → service. It runs locally and has no authentication. What keeps that safe is that it listens only on a loopback IP, checks the `Host` and `Origin` headers, and keeps `GET` free of side effects (SPEC 13.3). It does not protect against other users of the same machine.

### 7.1 Decisions

| # | Decision | Why | SPEC |
|---|---|---|---|
| D10 | `board serve` is a subcommand of the same binary. It is a headless process with its own store and `Watch`, like one more terminal. | Section 5 already makes several processes on one database safe. The TUI keeps its current startup. | 13.2, 13.11 |
| D11 | It listens only on `127.0.0.1` or `[::1]`, by default `127.0.0.1:7878`, and checks the bound address after listening. Hostnames, `localhost` included, are refused. | Without authentication, the network must not reach it. A hostname doesn't prove which address gets bound. | 13.2 |
| D12 | Every request has its `Host` checked against loopback names, and its `Origin` (when sent) against loopback origins. Bodies must be `application/json`. `GET` never changes data or calls out, and every response has `nosniff`. | "No auth because it's local" holds only if web pages can't drive it. These checks stop DNS rebinding and cross-site requests. Browsers send no `Origin` on simple `GET`s, so those must be harmless. | 13.3 |
| D13 | CORS allows any loopback origin, with no configuration, and exposes `Location`. | A web UI on a local dev server works out of the box. Local processes can reach the API anyway, so allowing them costs nothing. | 13.4 |
| D14 | Versioned JSON under `/api/v1`, `snake_case`, RFC 3339 timestamps with nanoseconds, arrays never `null`, unknown request fields rejected. A malformed path value is a 404. A handler never reads again after a write. | Typos from people and agents fail loudly. Exact timestamps make `base_updated_at` round-trip. A read after a write can make a successful write look like a failure. | 13.5 |
| D15 | Errors are `{error: {code, message}}`, with a fixed mapping from the tracker sentinels. A new `ErrCorrupt`, and `config.ErrInvalid`, tell bad stored data (500) apart from bad input (422). | An MCP server needs stable codes. Without `ErrCorrupt`, an invalid stored row would look like the caller's mistake. | 13.6, 13.9 |
| D16 | `PATCH /tasks/{id}` takes optional fields plus a required `base_updated_at`, and is backed by a new `PatchTask` in `tracker`, which returns the task with resolved links. A conflict returns a `ConflictError` carrying the current task, which becomes `error.current`. Both are built in the same transaction. | An agent can change one field without resending a long description. Nobody overwrites an edit they haven't seen, and Overwrite and Reload work as in the TUI. One transaction means no read-back race. | 13.6, 13.8, 13.9 |
| D17 | Moving a task is its own action (`POST /tasks/{id}/move`), with an optional `position` that defaults to the end of the column. | It maps one to one onto `MoveTask`, and to a drag in the web UI or a "move to done" tool. | 13.8 |
| D18 | A comment can name its `author`. It defaults to the server's OS username. | Comments written by an agent can be told apart from the user's own. | 13.8, 13.9 |
| D19 | `GET /tasks/{id}` returns everything about a task, including resolved links and comments. A listed link's `kind` and `id` are exactly what removing it takes, and the spec says what each kind means in words. | One call gives an agent the whole picture, and links round-trip without translation. A `parent` link added the wrong way round silently replaces a parent. | 13.7 |
| D20 | Live updates are a Server-Sent Events stream with only `ready` and `changed`, fed by one `Watch`. The web UI keeps one stream per browser and shares it between tabs. | It matches how the TUI refreshes. `EventSource` reconnects by itself and needs no library on either side. Browsers allow only 6 HTTP/1.1 connections to the API, so a stream per tab would block every other request. | 13.10 |
| D21 | `GET /projects/{key}`, `/settings`, `POST /update-check` and `GET /info` exist so the web UI can do everything the TUI does without hard-coding labels. | Parity with the TUI screens. | 13.7, 13.8 |
| D22 | Only the standard library: `ServeMux` patterns, `encoding/json/v2`, `log/slog`. | Go 1.22+ routing covers all of this. AGENTS.md asks for no new dependencies. JSON uses v2 because v1 ignores letter case in field names, keeps the last of two duplicate fields and replaces invalid UTF-8, so it would accept bodies that 13.5 rejects. | 13.11 |
| D23 | When `Watch` stops, `board serve` shuts down and exits with 1. On a signal, it closes a gate that answers new requests with 503 and closes event streams, then shuts down the server, then waits up to 5 s more for every handler to return, then stops `Watch`, then closes the store. It exits with 1 if that wait runs out. | A server that silently stops sending updates is worse than one that stops. Streams never end on their own, so `Shutdown` would otherwise wait out its limit on every exit. When `Shutdown`'s limit runs out, `Close` drops connections but not their handlers, so without the wait a write could still be running when the store closes. The wait gets its own limit, not `Shutdown`'s context, because it only has work once that context has expired. A limit keeps a stuck handler from blocking exit forever, and SQLite rolls back a write cut short. | 13.2, 13.6 |
| D24 | `POST /projects/{key}/tasks` takes optional `links`, created with the task in one transaction by `CreateTask`, which returns the task with resolved links. The link rules move into one helper shared with `AddLink`. A link to an unknown task is 422 there, not 404. | An agent can create a subtask or a blocked task in one call, and a bad link leaves no half-made task behind. One helper keeps the two ways of adding links from drifting apart. A 404 on this path would read as a missing project. | 13.8, 13.9 |

### 7.2 Answered questions (2026-12-03)
- **Q1 Port.** The default is `7878`, chosen on 2026-12-04. It stays clear of common dev-server ports (3000, 5173, 8000, 8080), and `-addr` and `ADDR` override it.
- **Q2 OpenAPI.** Left out. The web UI and the MCP server are the only clients, and SPEC 13 is their contract (SPEC 13.12).
- **Q3 Layering.** MCP server → HTTP API → `tracker.Service`. The MCP server needs `board serve` running.
- **Q4 Web UI.** A separate project, mentioned only so the API takes it into account. It reaches the API from its own origin through CORS (D13), and `board serve` never serves its files.

### 7.3 Notes for the MCP server
These aren't part of this addendum. They record what the API was shaped for.
- One tool per endpoint, more or less: list projects, get board, get task, create task, update task, move task, comment, link. Deletes are marked destructive, and deleting a project may be left out entirely.
- Create task takes the new task's links, so "add a subtask of PROJ-7" is one call that either fully succeeds or creates nothing.
- The MCP server writes comments with its own `author`, such as `claude`.
- An update reads the task first and sends `base_updated_at`. On a 409 `conflict`, the agent looks at `error.current` and decides whether to apply its change again.
- Tool descriptions take their status and link-kind values from `GET /info`, and describe each link kind with the sentences in SPEC 13.7.

### 7.4 Milestones
They follow on from M12 and use the same model guidance as section 5. Each ends with `make tidy fmt vet test` passing.

#### M13 — Service groundwork (done)
- **Model:** Sonnet 5.5, `high`. The changes are small, but `PatchTask` takes over the conflict logic of `UpdateTask`, and the link rules move out of `AddLink`.
- **tracker:**
  - `Project(key)`
  - `TaskPatch`, `PatchTask` returning `TaskDetail`, and `ConflictError`, with `UpdateTask` rewritten to call `PatchTask`
  - `NewTask.Links` and `NewLink`, with `CreateTask` creating the links in its transaction and returning `TaskDetail`. The link rules move out of `AddLink` into one helper that both call. The TUI's one `CreateTask` call takes the result's `Task`.
  - `ValidateAuthor`, used by `AddComment`
  - `ErrCorrupt`, also wrapped by `resolveLinks`' unknown-target error
- **sqlitestore:** load errors wrap `ErrCorrupt` and `ErrInvalid` together (`fmt.Errorf("…: %w: %w", …)`).
- **Tests:** the tracker and sqlitestore items of SPEC 13.13. Every existing `UpdateTask`, `AddLink`, TUI and load-error test passes unchanged.
- **Done when:** the TUI behaves exactly as before, and the new methods are covered.

#### M13.1 — One way to edit a task (done)
> **Status: approved 2026-12-08.** The SPEC edits below have been made. Nothing in it is built until you ask for this milestone.

- **Model:** Sonnet 5.5, `medium`. Most of it is mechanical, and M13's `PatchTask` tests already cover the logic. The one behavior change, dropping the read after a save, is small and spelled out below.
- **Why:** since M13, `UpdateTask` only calls `PatchTask` with all three fields set, taking the addresses of its `TaskUpdate` fields. That makes two exported types and two methods for one job, so a future UI has to pick between them, and four of the six `UpdateTask` tests repeat M13's `PatchTask` tests. M13 kept `UpdateTask` so its unchanged tests could show that moving the conflict logic into `PatchTask` changed nothing. They passed, so that job is done.
- **tracker:** remove `TaskUpdate` and `UpdateTask`.
- **tui:**
  - `taskScreen.update` calls `PatchTask` with summary, description and status all set, and returns the whole `TaskDetail`. The conflict check stays `errors.Is(err, tracker.ErrConflict)`.
  - **No read after a save:** `saved` takes that `TaskDetail`. It resets the draft from it and calls `apply`, which keeps the selection as `Reload` does, so the links and comments come from the transaction that saved. It no longer calls `Reload`, so it can't fail: its `ok` result goes away, and so does the check in `saveThen` and the comment that explains it. Both `saveThen` and `overwrite` use it.
  - **What changes for the user:** before, a task deleted by another window between the save and the read-back sent the user to the board at once, and the next step, such as opening a linked task, was skipped. Now the save shows "Saved" and the next step runs. The deletion arrives with the next `dataChangedMsg`, like any other change made elsewhere, and the root already handles that. If PROJ-1's view is still on top, `reload` closes it with "was deleted in another window". If PROJ-2 has replaced it, PROJ-2's link to PROJ-1 disappears. Nothing else the user sees changes.
- **Pointers:** set `TaskPatch` fields with `new(expr)` (Go 1.26+), for example `Summary: new(summary)` or `Status: new(t.status)`, the way M13's `PatchTask` tests already do. Don't add a `ptr[T]` helper or temporary variables. This is what the `modernize` analyzer's `newexpr` check asks for.
- **Not in this milestone:**
  - **Using `ConflictError.Current`:** Overwrite keeps reading the task when it's clicked. `Current` is the version from when the save failed, and the dialog can stay open long enough for that to be out of date. Overwriting from it would just hit another conflict.
- **Tests:**
  - These two tests become `PatchTask` tests and keep their assertions:
    - `TestUpdateTask`, with all three fields set. It's the only test that sets all three fields at once, which is how the TUI calls it.
    - `TestUpdateTaskWithoutStatusChangeSavesOnlyTheTask`, with only the summary set. It's the only test that checks a save without a status change writes just that task.
  - These four tests are removed, because M13's `PatchTask` tests already cover them:
    - `…WithNoChangeWritesNothing` and `…WithAStaleBaseButNoChangeIsNoConflict`, by `TestPatchTaskWithNoDifferenceWritesNothing`
    - `…Conflict`, by `TestPatchTaskConflictCarriesTheCurrentTask`
    - `…Errors`, by `TestPatchTaskErrors`
  - The atomic test's `UpdateTask` case becomes "`PatchTask` with a status change on its second save".
  - The TUI helper `updateElsewhere` takes a `func(*tracker.TaskPatch)`, starts from an empty patch on the stored `UpdatedAt`, and sets only the field it changes. Its five callers change to match. The direct `UpdateTask` call in `TestTaskLongSummaryStaysOnOneLine` calls `PatchTask` with only the summary set.
  - "this task is gone right after saving" in `TestTaskSaveQuestionWhenATaskIsDeletedElsewhere` tested the read-back, which is gone. It's replaced by "this task is deleted right after saving": Save in the question saves PROJ-1 and opens PROJ-2 in its place. Then PROJ-1 is deleted and `dataChangedMsg` is sent. PROJ-2 stays open, and its pane no longer lists PROJ-1.
  - A new test: after a save, the pane shows the links and comments from the saved `TaskDetail` without another `LoadTasks`. It counts store reads with `FailOn`.
  - Every other TUI test passes unchanged.
- **SPEC edits:**
  - **4.3:** remove the `UpdateTask` row. The `PatchTask` row already states the rules in full.
  - **5:** "On save, `UpdateTask` detects …" becomes `PatchTask`.
  - **13.8 (Patch task):** "The rules are those of `UpdateTask` (4.3)" becomes `PatchTask`.
  - **13.9:** the `UpdateTask` bullets say that M13 kept `UpdateTask` on top of `PatchTask`, and M13.1 removed it. "The rest follows the `UpdateTask` rules" points at the 4.3 `PatchTask` row instead.
  - **13.13:** "The existing `UpdateTask` tests pass unchanged" gets "(M13; in M13.1 they become `PatchTask` tests)".
- **Supersedes** (those entries are left as written): D1, A1, the `tracker` sketch in section 4, and the M3 and M13 test notes all name `UpdateTask`. From here on, read it as `PatchTask`.
- **Done when:** `TaskUpdate` and `UpdateTask` exist nowhere in `src/`, and `SPEC.md` names them only as history in 13.9 and 13.13, a save reads nothing back, and the TUI behaves as before apart from the deleted-right-after-save case above.

#### M14 — `httpapi` foundation, projects and board (done)
- **Model:** Opus 5.5, `high`. It sets the patterns every later endpoint copies, and the safety middleware has to be right.
- **Files:**
  - `httpapi/server.go`: `Deps`, `New`, the route table
  - `guard.go`: the Host and Origin checks, CORS and preflight, Content-Type, the body limit, `nosniff`
  - `router.go`: wraps `ServeMux` so its 404, 405 and redirects come out as JSON errors (SPEC 13.5)
  - `errors.go`: the mapping of SPEC 13.6, written once as a table
  - `paths.go`: path values that can't name anything become 404
  - `jsonio.go`: strict decoding (unknown fields, trailing data, missing required fields) and encoding (`[]` and not `null`)
  - `types.go`: the request and response types and their mapping from `tracker`
  - `log.go`: request logging
  - `info.go`, `projects.go`: info, the project endpoints and the board
- **Tests:** safety, errors, `/info`, the project endpoints and the board (SPEC 13.13), using `httptest` on `trackertest`.
- **Done when:** these endpoints work through `httptest`. Nothing is wired into `main` yet.

#### M15 — Tasks, comments, links, settings, update check (done)
- **Model:** Sonnet 5.5, `high`. Endpoints that follow the M14 pattern. The conflict response needs care.
- **Files:** `tasks.go`, `comments.go`, `links.go`, `settings.go`, `update.go` (`POST /update-check`) in `httpapi`.
- **Body error messages:** `jsonErrorMessage` in `jsonio.go` passes on v2's reason when a value has the right JSON type but doesn't fit the field. For the first time and integer fields that reason isn't fit for a client, so add a case for each:
  - `base_updated_at`: a bad timestamp gives Go's layout (`parsing time "x" as "2006-01-02T15:04:05Z07:00": …`). Say `field "/base_updated_at" must be an RFC 3339 timestamp` instead.
  - `position`: `1.5` or `1e3` gives `invalid syntax`, which reads as broken JSON. Say `field "/position" must be an integer` instead. "value out of range" is fine as it is.
  - Test both messages in full.
- **Tests:** the endpoint items of SPEC 13.13, including the conflict and overwrite round trip, creating a task with links (and a bad entry creating nothing), removing a listed link with its own `kind` and `id`, and author defaults. The update check uses a fake checker for newer, not configured, and an upstream error.
- **Done when:** every endpoint in SPEC 13.8 except `/events` works through `httptest`.

#### M16 — Events and `board serve` (done)
- **Model:** Opus 5.5, `high`. The broadcaster, streaming and shutdown order are concurrency code.
- **Files:**
  - `httpapi/gate.go`: the shutdown gate and request count, `Drain` and `Wait` (SPEC 13.2)
  - `httpapi/events.go`: the broadcaster, closing every stream for `Drain`, and the SSE handler, which subscribes before it sends `ready`. `httpapi/router.go` refuses `HEAD` on it and answers its other 405s with `Allow: GET`. The ping interval is an unexported field, so tests can shorten it.
  - `cmd/board/main.go`:
    - the `serve` subcommand and `-addr`
    - `checkAddr`, which accepts only `127.0.0.1` or `[::1]` and a numeric port, and the same check on the bound address
    - `serve(ctx, store, cfg)`, which returns when `ctx` is cancelled or `Watch` stops
    - `shutdownSignals`, only in `run`, which stops catching signals after the first so a second one kills the process
    - shutdown in this order: `Drain` (through `RegisterOnShutdown`), `Shutdown` with 5 s, `Close` if that runs out, `Wait` with a new 5 s context, `Watch` drained, store closed, exit 1 if `Wait` ran out
  - `cmd/board/conns.go`: closes the connections that haven't sent a whole request when shutdown starts
  - `Makefile`: the `serve` target and the `ADDR` variable
- **Tests:** the events, serve and shutdown gate items of SPEC 13.13, including the end-to-end test in `t.TempDir()`.
- **Done when:** `make serve DATA_DIR=<scratch>` serves the API, a TUI on the same scratch database sees its changes and the other way round, and `ctrl+c` stops it at once, even with an event stream open.

#### M17 — Docs and acceptance
- **Model:** Opus 5.5, `high`. Driving the API, a TUI and a browser together and spotting what's wrong takes judgment more than code, as in M11.
- **README:** an "API" section with how to start `board serve`, a short `curl` walkthrough, and a clear note that the API has no authentication. It listens only on loopback, is unsafe on a machine shared with other users, and must not be exposed through port forwarding, a proxy or a tunnel.
- **Acceptance:** SPEC 13.13 checks 1–5 by hand, against a scratch `DATA_DIR`.
- **Done when:** the acceptance checks pass, and `SPEC.md` and `README.md` match the code.

## 8. Addendum B: default update repository

The Makefile now builds with `REPO=zanvd/board`, so the update check works without passing anything to `make`. It is a small change with no milestone.

| # | Decision | Why | SPEC |
|---|---|---|---|
| D25 | `REPO` defaults to `zanvd/board` in the Makefile. `REPO=` builds without a repository. `version.Repo` stays empty in the code, so a plain `go build` has none. | Releases are published there, so a normal build should report newer ones. | 10, 12 |

- **Changes:** the `REPO` default in `Makefile`, and the update check note in `README.md`.
