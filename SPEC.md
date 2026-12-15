# board — Specification

`board` is a terminal (TUI) application for managing projects and their tasks on a kanban board. It is written in Go, works with both the keyboard and the mouse, and keeps all its data in a SQLite database inside the board repository itself.

## 1. Scope

The application provides:

- a **settings menu**: database location (shown), update check
- a **project selection** screen
- a **board** that shows a project's tasks in columns
- a **task view** for editing a task
- an **HTTP API**, run with `board serve`, for a web UI, an MCP server and scripts (section 13)

Requirements that shape the design:

- Business logic is not tied to the UI. The HTTP API is built on the same core as the TUI, and another UI can be too.
- The app can run in several terminals at the same time on the same data.
- Nothing is stored outside the board repository. The database and every file the app writes live in its gitignored `data/` folder.
- Code is straightforward. Comments are used where the code isn't clear on its own.
- All Go code lives under `src/`.

Not in scope for this version (13.12 lists what the API leaves out):

- Self-update. The app only reports that a newer release exists.
- Links between tasks of different projects.
- Changing a project's key.
- Running a binary outside a board checkout, for example a downloaded release. board is built from the repository it keeps its data in.

## 2. Concepts

### Project
| Field | Rules |
|---|---|
| `key` | Matches `^[A-Z][A-Z0-9]{1,9}$`. Unique. Never changes after creation. |
| `name` | Trimmed. Must not be empty. Can be renamed. |
| `next_task_number` | Internal counter for the next task ID (see 4.3). |

Keys are always uppercase, so two keys can never differ only in case.

### Task
| Field | Rules |
|---|---|
| `id` | `<project key>-<number>`, e.g. `PROJ-1`. The number has no leading zeros, so IDs match `^[A-Z][A-Z0-9]{1,9}-[1-9][0-9]*$`. Assigned on creation, never reused. |
| `summary` | Trimmed. Must not be empty. |
| `description` | Free multi-line text, stored as typed. |
| `status` | One of the four statuses below. |
| `rank` | Position inside its column: 0 to n-1, with no gaps. Every change to which tasks are in a column renumbers it. |
| `created_at`, `updated_at` | Timestamps. `updated_at` changes only when the summary, description or status changes. Rank-only moves, links and comments don't change it. |
| `links` | Parent, blocking and related links (see below). |
| `comments` | List of comments (see below). |

### Status
The board has a fixed set of columns, in this order:

| Value | Label |
|---|---|
| `todo` | To Do |
| `in_progress` | In Progress |
| `in_review` | In Review |
| `done` | Done |

### Links
- **Kinds:** a task has at most one **parent**, can **block** other tasks, and can be **related** to other tasks.
- **Scope:** all links stay inside one project.
- **Storage:** each link is stored once, on the task that declares it (`parent`, `blocks`, `related`).
- **Inverse links:** derived when data is loaded, never stored:
  - **children:** tasks whose `parent` is this task
  - **blocked by:** tasks whose `blocks` contains this task
  - **related:** symmetric; a task shows the tasks it declares and the tasks that declare it
- **Link kinds a user can add:** `parent`, `child`, `blocks`, `blocked_by`, `related`. An inverse kind is written to the declaring side:
  - "A blocked_by B" adds A to B's `blocks`.
  - "A child B" sets B's `parent` to A, replacing any parent B had before.
  - "A parent B" likewise replaces any parent A had before.
- **Rejected:** links to tasks in another project or to a task itself (`ErrInvalid`), links to unknown IDs (`ErrNotFound`), and parent cycles (`ErrCycle`). Cycles are found by walking up the chain of parents. Blocking cycles (A blocks B, B blocks A) are allowed.
- **Duplicates:** a link that already exists is ignored. For `related`, either direction counts as the same link.

### Comment
| Field | Rules |
|---|---|
| `id` | Integer assigned by the database when the comment is added. Unique across all comments and never reused. The TUI doesn't show it. The API exposes it, so a client can edit or delete the comment (13.7). |
| `author` | In the TUI, the OS username of the person who wrote it. An API client may name another author (13.8). |
| `created_at` | Set when the comment is added. |
| `updated_at` | Equals `created_at` until the comment is edited. |
| `body` | Multi-line text. Trailing whitespace is trimmed. Must not be empty. |

## 3. Storage

### 3.1 Location

```
board/                     the repository
  data/                    gitignored, created on first run
    board.db               the SQLite database
    board.db-wal           write-ahead log, managed by SQLite
    board.db-shm           shared-memory index, managed by SQLite
```

- **Data folder:** `<repo>/data/`. Its absolute path is baked into the binary at build time (see 10). There is no setup step and no configuration file anywhere else.
- **Everything the app writes lives here,** including the temp file used to edit a description in an external editor (8.1).
- `data/` is listed in the repository's `.gitignore`.

### 3.2 Schema

```sql
CREATE TABLE projects (
  key              TEXT PRIMARY KEY,
  name             TEXT NOT NULL,
  next_task_number INTEGER NOT NULL
);

CREATE TABLE tasks (
  id          TEXT PRIMARY KEY,            -- PROJ-1
  project_key TEXT NOT NULL REFERENCES projects(key) ON DELETE CASCADE,
  number      INTEGER NOT NULL,            -- the 1 in PROJ-1
  summary     TEXT NOT NULL,
  description TEXT NOT NULL,
  status      TEXT NOT NULL,               -- todo | in_progress | in_review | done
  rank        INTEGER NOT NULL,
  created_at  TEXT NOT NULL,
  updated_at  TEXT NOT NULL,
  UNIQUE (project_key, number)
);

CREATE TABLE links (                       -- stored once, on the declaring task
  task_id   TEXT NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
  kind      TEXT NOT NULL,                 -- parent | blocks | related
  target_id TEXT NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
  PRIMARY KEY (task_id, kind, target_id)
);

CREATE TABLE comments (
  id         INTEGER PRIMARY KEY AUTOINCREMENT,
  task_id    TEXT NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
  author     TEXT NOT NULL,
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL,
  body       TEXT NOT NULL
);

CREATE INDEX comments_task_id ON comments(task_id);

CREATE TABLE settings (
  key   TEXT PRIMARY KEY,                  -- check_updates_on_startup
  value TEXT NOT NULL                      -- "true" | "false"
);
```

### 3.3 Rules
- **Connection:** every connection turns `foreign_keys` on, uses WAL journal mode, sets `busy_timeout` to 5 s and sets `temp_store` to memory. The last keeps SQLite's temporary files (sorts, statement journals, transient indexes) out of the system temp folder, so nothing is written outside the data folder.
- **Transactions:** a write transaction starts with `BEGIN IMMEDIATE`. It takes the write lock up front, so concurrent writers queue instead of failing partway through. A read transaction sees one consistent snapshot. With WAL, readers and the writer never block each other.
- **All or nothing:** every change runs in one transaction, so a crash or an error never leaves part of it behind.
- **Timestamps:** stored as RFC 3339 text in UTC, with nanoseconds (`time.RFC3339Nano`). The `updated_at` conflict check (4.3) then compares exact values after a round trip.
- **Validation:** `tracker` checks the values (status, link kind, key and ID format) and exports its validators. `sqlitestore` runs them on every row it loads. A row that fails is an error that names the table and the row, such as `tasks row "PROJ-3": invalid status "doing"`, and wraps both `ErrCorrupt` and `ErrInvalid` (4.3). Data is never skipped silently. On load:
  - **projects:** key format, non-empty name, `next_task_number` ≥ 1
  - **tasks:** `id` is `<project_key>-<number>`, number ≥ 1, non-empty summary, valid status, rank ≥ 0, timestamps parse
  - **links:** a stored kind, target in the same project, not the task itself, at most one parent per task
  - **comments:** id ≥ 1, non-empty body, timestamps parse

  The parent-cycle walk keeps a set of visited tasks, so a cycle written by hand is reported instead of looping forever.
- **Links:** only the declared kinds (`parent`, `blocks`, `related`) are stored. Inverse kinds are derived (section 2).
- **Comment IDs:** assigned by SQLite when the row is inserted (`INTEGER PRIMARY KEY AUTOINCREMENT`). An ID is unique across all comments and never reused, even after the newest comment is deleted. `task_id` is only a foreign key, indexed so a task's comments load quickly.
- **Comment rows:** written one at a time (`AddComment`, `UpdateComment`, `DeleteComment` in 4.3). Saving a task leaves its comments alone.
- **Settings:** a missing row means the default (section 6).

### 3.4 Migrations
- **Version:** `PRAGMA user_version` holds the schema version, an integer stored in the database file header. A new file starts at 0.
  - There is no migrations table. One local file with a linear history needs only one number, and it stays in sync with the schema.
  - No migration library is used.
- **Steps:** `sqlitestore/migrations.go` holds `var migrations []string`.
  - `migrations[i]` upgrades the schema from version `i` to `i+1`. v1 creates the tables in 3.2.
  - The list is append-only. A released step is never edited, reordered or removed.
- **On open:**
  1. Start a `BEGIN IMMEDIATE` transaction. A second process opening the database at the same moment waits here, then finds nothing left to do.
  2. Read `user_version`.
  3. If it is greater than `len(migrations)`, refuse to open: "schema vN is newer than this build (vM); pull and rebuild". An old binary never writes to a schema it doesn't know.
  4. Run the pending steps in order.
  5. Set `user_version` to `len(migrations)` and commit.

  The version is written in the same transaction as the steps, so a failed step rolls back both the schema and the version.
- **Table rebuilds:** SQLite's `ALTER TABLE` can only add and rename columns. A step that changes a column or a constraint has to rebuild the table: create the new table, copy the rows, drop the old one, rename.
  - Foreign keys can't be switched on or off inside a transaction. Before such a migration transaction, open turns foreign keys off, and it runs `PRAGMA foreign_key_check` before committing.
  - This follows SQLite's documented procedure.

## 4. Architecture

### 4.1 Layout

```
board/
  Makefile
  README.md
  SPEC.md
  AGENTS.md
  .gitignore              bin/ and data/
  data/                   the database (section 3), gitignored
  src/
    go.mod                module board  (renamed once a GitHub repo exists)
    cmd/board/main.go     entry point, wires the packages together
    tracker/              domain types, Store interface, Service: all business logic
    tracker/trackertest/  in-memory Store and settable clock, for tests
    sqlitestore/          tracker.Store and config.Store on the database, plus migrations and watching
    config/               the Settings type and how it maps to settings rows
    update/               GitHub latest-release checker
    version/              Version and Repo, set at build time
    tui/                  Bubble Tea user interface
    httpapi/              HTTP API for `board serve` (section 13)
```

Dependency direction: `tui → tracker ← sqlitestore`, and `httpapi → tracker`.
- `tracker` imports no other package from this module. It knows nothing about SQL, files, the terminal or HTTP.
- `sqlitestore` satisfies `config.Store` with plain string methods, so it doesn't import `config`.
- `httpapi` imports `tracker`, `config` and `update`, like `tui`, and neither imports the other (13.11).
- `main` wires the packages together.
- Any other UI uses `tracker.Service` exactly as the TUI and `httpapi` do. Business logic stays in `tracker`.

### 4.2 Libraries

| Purpose | Module |
|---|---|
| TUI runtime | `charm.land/bubbletea/v2` |
| Widgets (textinput, textarea, viewport, key, help) | `charm.land/bubbles/v2` |
| Styling | `charm.land/lipgloss/v2` |
| Clickable regions | `github.com/lrstanley/bubblezone/v2` |
| SQLite driver, used through `database/sql` | `modernc.org/sqlite` |
| Semver comparison | `golang.org/x/mod/semver` |

`modernc.org/sqlite` is pure Go. It needs no C compiler, so building and cross-compiling work with Go alone.

The HTTP API uses only the standard library: `net/http`, `encoding/json/v2`, `log/slog` and `os/signal` (13.11).

### 4.3 `tracker`

**Types.**
- `Status`: constants, `Statuses` (column order), `Label()`, `Valid()`
- `Project`
- `Task`, `Links{Parent string; Blocks, Related []string}`, `Comment`
- `TaskDetail`: a task with its resolved links
- `NewTask` with `Links []NewLink`, and `NewLink{Kind LinkKind; TaskID string}`
- `TaskPatch{Summary, Description *string; Status *Status; BaseUpdatedAt time.Time}`
- `FormatID(key, n)`, `ParseID(id) (key, n, err)`

Types carry no struct tags. `httpapi` has its own JSON types and maps them (13.5).

**Store interface** (defined in `tracker`, the package that uses it):
```go
type Store interface {
	View(fn func(Tx) error) error   // read-only transaction
	Update(fn func(Tx) error) error // commits if fn returns nil, otherwise rolls back
}

type Tx interface {
	LoadProjects() ([]Project, error)
	SaveProject(Project) error                   // insert or update
	DeleteProject(key string) error              // also removes all its tasks
	LoadTasks(projectKey string) ([]Task, error) // with their links and comments
	SaveTask(Task) error                         // insert or update, replacing its links; comments are left alone
	DeleteTask(id string) error
	AddComment(taskID string, c Comment) (id int64, err error) // inserts; returns the ID the store assigned
	UpdateComment(c Comment) error                              // body and updated_at, by ID
	DeleteComment(id int64) error
}
```

`DeleteProject`, `DeleteTask`, `UpdateComment` and `DeleteComment` return an error wrapping `ErrNotFound` when the row doesn't exist, in every `Store`. The service checks first and doesn't rely on this; the rule keeps the in-memory and SQLite stores identical.

**Errors:** `ErrNotFound`, `ErrInvalid`, `ErrExists`, `ErrConflict`, `ErrCycle`, `ErrCorrupt`, wrapped with context.
- `ErrCorrupt` means invalid stored data, as opposed to invalid input. It is always wrapped together with `ErrInvalid`, so `errors.Is(err, ErrInvalid)` still holds. It is used by the load errors of 3.3 and by the "link to unknown task" error in `Task(id)`, which can only come from stored data (13.9).
- `*ConflictError{Current TaskDetail}` wraps `ErrConflict`. `PatchTask` returns it with the stored task, built in the same transaction that found the conflict.

**Service.** `Service{store Store; clock Clock}`, built with `NewService(store, clock)`.
- `Clock` is an interface with `Now() time.Time`. `SystemClock{}` reads the real time, and tests pass a `trackertest.Clock`.
- A read-only method runs in one `View`.
- A method that changes data runs in one `Update`. It re-reads what it needs, applies the change and writes it. If it fails, it returns the error from inside `Update`, so nothing it wrote is kept.
- Nothing is cached, so changes made elsewhere are always seen.
- No transaction is ever held while the user types.

| Area | Operation | Behavior |
|---|---|---|
| Projects | `ListProjects()` | Projects with task counts per status, sorted by key. |
| | `Project(key)` | One project with its task counts per status. `ErrNotFound` if it doesn't exist. |
| | `CreateProject(key, name)` | `ErrExists` if the key already exists. |
| | `RenameProject(key, name)` | Changes the name only. |
| | `DeleteProject(key)` | Removes the project and all its tasks. |
| Tasks | `Board(key)` | The 4 columns, each sorted by (rank, number). |
| | `Task(id)` | The task plus resolved links (kind, ID, summary and status of the other task), grouped as Parent, Children, Blocks, Blocked by, Related, each sorted by task number. Comments are sorted by ID. A stored link to a task that isn't there wraps `ErrCorrupt`. |
| | `CreateTask(key, NewTask)` | Gets the next ID and is appended to the end of its column. Creates `NewTask.Links` in the same transaction, in order, each with the rules of `AddLink` (13.8). If any link fails, nothing is created and the task number isn't used up. A link to an unknown task wraps `ErrInvalid` here, not `ErrNotFound`, so that `ErrNotFound` always means the project. Returns the `TaskDetail`. |
| | `PatchTask(id, TaskPatch)` | Applies the non-`nil` fields onto the stored copy. If nothing differs, nothing is written and the stored task is returned, even when `BaseUpdatedAt` is out of date, since there is nothing to overwrite. Otherwise a `*ConflictError` if the stored `updated_at` differs from `BaseUpdatedAt`. A status change moves the task to the end of its new column and renumbers the old one. Returns the `TaskDetail`, built in the same transaction. |
| | `MoveTask(id, status, position)` | `position` is the task's final index in the target column, counted without the task and clamped to `[0, n]`. Renumbers the ranks of the affected columns. Only tasks whose rank changed are saved. A move to another column changes the status, so it sets `updated_at`; a reorder within the column doesn't. |
| | `DeleteTask(id)` | Also removes references to the task from the project's other tasks. Children of a deleted task lose their parent. Renumbers the task's column. |
| Comments | `AddComment(id, author, body)` | The store assigns the comment's ID. The author is trimmed and checked with the exported `ValidateAuthor`: it must not be empty or contain a line break (`ErrInvalid`). Loading doesn't check authors. |
| | `EditComment(id, commentID, body)` | Sets the comment's `updated_at`. If the trimmed body is unchanged, nothing is written, so the comment doesn't show as edited. `ErrNotFound` if the task has no comment with that ID. |
| | `DeleteComment(id, commentID)` | `ErrNotFound` if the task has no comment with that ID. |
| Links | `AddLink(id, kind, otherID)` | Applies the rules in section 2. The rules live in one unexported helper that works on the project's loaded tasks, shared with `CreateTask`. |
| | `RemoveLink(id, kind, otherID)` | Removes the link from whichever task declares it. Takes any of the five kinds. `ErrNotFound` if there is no such link. |

**Task numbering:** a new task gets the project's `next_task_number`, and the counter is incremented in the same transaction.
- The counter means IDs are never reused after a delete.
- `UNIQUE (project_key, number)` rejects a duplicate if the counter is ever edited by hand.

### 4.4 `sqlitestore`

- **Opening:** `Open(path, pollInterval) (*Store, error)` opens the database at `path`, creating it if it is missing, and applies the migrations (3.4). `Close()` closes it.
  - `pollInterval` is how often `Watch` polls (below). It is fixed for the store's life. The app passes 500 ms; tests pass a shorter one so they don't wait on polls. A value that isn't positive is `ErrInvalid`, and nothing is opened.
- **Transactions:**
  - `Update` runs a write transaction (`BEGIN IMMEDIATE`).
  - `View` runs a read transaction.
  - Both follow the connection rules in 3.3.
- **`Tx`:**
  - `SaveTask` writes the `tasks` row and replaces the task's rows in `links`. It doesn't touch `comments`.
  - `AddComment` inserts one `comments` row and returns the ID SQLite assigned. `UpdateComment` and `DeleteComment` change or remove one row by ID.
  - `DeleteProject`, `DeleteTask`, `UpdateComment` and `DeleteComment` check `RowsAffected` and return an error wrapping `ErrNotFound` when it is 0.
  - `DeleteProject` and `DeleteTask` rely on `ON DELETE CASCADE` for the dependent rows.
- **Settings:** `GetSetting(key) (value string, ok bool, err error)` and `SetSetting(key, value) error` read and write the `settings` table. They satisfy `config.Store`.
- **`Watch(ctx) (<-chan struct{}, error)`:**
  - Polls `PRAGMA data_version` on its own connection every `pollInterval` (500 ms in the app).
  - Sends a signal when the value changes, which means another connection committed. That can be another terminal, or this process's own writes, because `Watch` polls on a connection of its own.
  - Signalling on its own writes makes the TUI reload once more, which is harmless. `board serve`'s live updates rely on it, so that web UI tabs see each other's changes (13.10).
  - SQLite has no change notifications across processes. `data_version` is its documented way to detect commits made by other connections.
  - Stops when `ctx` is cancelled.

## 5. Running in several terminals

What happens when several copies of the app (or other processes using `tracker`) work on the same database:

- **No lost updates:** every change is one short SQLite write transaction.
  - Writers queue for the write lock (`busy_timeout`). The lock is held only for that operation, never while the user types.
  - Concurrent task creation yields distinct IDs. Comments, links and moves merge with whatever another process just wrote.
- **Edits to the same task:** the task view keeps the user's draft in memory. On save, `PatchTask` detects that the summary, description or status changed elsewhere (the stored `updated_at` differs from the draft's base), and the UI offers [Overwrite] [Reload] [Cancel]:
  - **Overwrite** saves the draft over the newer version.
  - **Reload** drops the draft and loads the stored task.
  - **Cancel** keeps the unsaved draft, so the next save asks again.
- **Live refresh:** the UI listens to `Watch` and reloads the current screen when data changes, keeping the selection on the same project or task ID. If that item is gone, the selection keeps its index, clamped to the list.
  - In the task view, links and comments refresh. A draft with unsaved changes is kept, and a "changed in another window" note appears if the summary, description or status changed elsewhere. Without unsaved changes, the fields show the stored values.
  - If the open task or project was deleted elsewhere, a message is shown and the app goes back one screen. It keeps going back past every screen whose data is gone, so a task view whose whole project was deleted returns to Projects.
- **Settings:** stored in the database, and the last writer wins. The settings screen refreshes on `Watch` like the other screens.
- **Limit:** edits made outside `tracker`, for example in the `sqlite3` shell, can't corrupt the database, because SQLite locks it. They do bypass validation, and invalid rows show up as load errors that name the row.

## 6. Settings (`config`)

- **Type:** `Settings{CheckUpdatesOnStartup bool}`. By default, checking on startup is on.
- **Storage interface** (defined in `config`, the package that uses it):
  ```go
  type Store interface {
  	GetSetting(key string) (value string, ok bool, err error)
  	SetSetting(key, value string) error
  }
  ```
- **Loading:** `Load(s Store) (Settings, error)` returns the default for any missing key. A value that can't be parsed is an error that names the key.
- **Saving:** `Save(s Store, settings Settings) error` writes every key.
- **Keys:** `check_updates_on_startup` (`true` or `false`).
- **No location setting:** the database location is fixed at build time (section 10).

## 7. Update check (`version`, `update`)

- **Build-time values:** `version.Version` (default `dev`) and `version.Repo` (GitHub `owner/name`, default empty) are set with `-ldflags -X`.
- **Check:** `update.Checker{Client, Repo, Current}.Check(ctx)` requests `GET https://api.github.com/repos/{Repo}/releases/latest` with a 5 s timeout. It compares `tag_name` with the current version using semver and returns `Result{Latest, URL, Newer}`.
- **Version cleanup:** before comparing, a `git describe` suffix (`-<n>-g<hash>`, `-dirty`) is stripped from the current version, so a build a few commits past `v0.1.0` compares as `v0.1.0`. A `tag_name` without a leading `v` gets one.
- **No repo set:** `ErrNotConfigured`. The startup check stays silent, and "Check now" explains that no repo is configured.
- **`dev` builds:** the latest version is reported but never marked as newer. The same goes for any current version that still isn't valid semver after cleanup, such as a bare commit hash.
- **When it runs:** on startup if enabled (asynchronously, never blocking the UI), and on demand from settings. The startup check shows only a newer release, and every error stays silent. "Check now" shows every outcome.
- **Newer release:** shown as a banner with the version and release URL. Nothing is downloaded. Because board runs from its checkout, updating means pulling and rebuilding.

## 8. User interface (`tui`)

### 8.1 Screens and flow

```
start ──► Projects ──► Board ──► Task
             ▲  │                 │
             │  └──► Settings     └─ links replace it with another task
```

The app always starts on Projects. There is no setup step.

**Navigation.** Screens form a stack.
- `esc` goes back one screen. On Projects it does nothing.
- Opening a linked task replaces the current task view instead of adding it on top, so `esc` from any task goes back to the board.
- The [Projects] tab returns to the start. [Board] returns to the current project's board, and is dimmed when no project is open. [Settings] or `s` opens Settings on top.
- Every way of leaving a task view with unsaved changes asks first (see Task).

**Projects.**
- A list showing each project's key, name and per-status task counts.
- When the list is empty, a hint suggests creating the first project.
- Deleting a project requires typing its key, because it removes the project and all its tasks permanently.

**Board.**
- 4 equal-width columns. Each header shows the label, the task count and a `+` button. In a narrow column the label is cut off with `…`, never the count.
- Cards show the ID and the summary wrapped to 2 lines, cut off with `…`.
- An empty column shows "No tasks".
- Each column scrolls so the selected card stays visible. When cards are scrolled out of view, a line under the visible cards counts them: `▲ n` above, `▼ n` below.
- Deleting a task asks y/n.
- Below 60 columns, a "terminal too small" message is shown instead.

**Task.** Two panes side by side, stacked below 100 columns.
- **Left pane:**
  - **Summary:** a single-line input.
  - **Status:** 4 clickable chips.
  - **Description:** a multi-line textarea. `ctrl+e` opens it in an external editor (below).
- **Right pane (scrollable):** one list with a cursor, links first, then comments.
  - **Links:** resolved, showing the other task's summary and status. Selecting one opens that task in place of this one. Removing a link doesn't ask.
  - **Comments:** author, local time (`2006-01-02 15:04`), and "(edited)" when `updated_at` differs from `created_at`. The comment ID isn't shown. A click on the selected comment edits it. Removing a comment asks y/n.
- **Focus:** `tab` moves Summary → Status → Description → right pane, and `shift+tab` goes back. An existing task opens with focus on the right pane, so the letter keys work right away. A task just created from the board opens with focus in Description.
- **Saving:**
  - Summary, status and description are a draft, saved with `ctrl+s`.
  - Links and comments are saved straight away. They don't change the task's `updated_at`, so they never make the next save conflict.
  - Opening a linked task with unsaved changes asks "Save changes to PROJ-1?" with [Save] [Discard] [Cancel], and [Cancel] has focus. Save saves as `ctrl+s` does and then opens the linked task. If the save doesn't happen (empty summary, or the conflict dialog), the current task stays open.
  - Leaving with unsaved changes asks "Discard unsaved changes?" (y/n). Quitting does too: `q` and `ctrl+c` ask "Discard unsaved changes and quit?", and another `ctrl+c` in that dialog quits anyway.
- **External editor:**
  - The command is `$VISUAL`, then `$EDITOR`, then `vi`, split on spaces so that `code --wait` works.
  - The description goes through a temp file `description-*.md` in `data/`, which is removed afterwards, even if something fails.
  - If the editor exits with an error, an error is shown and the draft stays as it was.
  - Trailing newlines added by the editor are trimmed.
- A new task is created from the board by entering a summary. Its task view opens right away, so there is never an unsaved new task.

**Settings.** Shows the current version and three rows:
- **Database:** the absolute path of `board.db`, display only.
- **Check for updates on startup:** on/off, saved in the database.
- **Check for updates now:** shows up to date, a newer version with its URL, or an error.

**Dialogs.** One modal component used for:
- confirmations (y/n, or typing the project key)
- forms with single-line, multi-line and choice fields (for example the link kind)

Each dialog has clickable buttons, [OK]/[Cancel] by default, and shows validation messages inline. The save-conflict dialog (section 5) has [Overwrite] [Reload] [Cancel]. Fields for project keys and task IDs uppercase what is typed, and `tracker` still validates them.

### 8.2 Layout
- **Header:** app name, breadcrumb, and clickable tabs [Projects] [Board] [Settings].
- **Body:** the active screen.
- **Footer:** short key help (`?` toggles the full help), status or error messages (which clear after 4 s), and the update banner.
- **Colors:** adapt to a light or dark terminal background.

### 8.3 Keyboard

| Where | Keys |
|---|---|
| Everywhere | `ctrl+c` quit · `esc` back. When no text field has focus: `?` help · `q` quit · `s` settings. |
| Projects | `↑/↓` `j/k` move · `enter` open · `n` new · `r` rename · `d` delete |
| Board | `←/→` `h/l` column · `↑/↓` `j/k` card · `enter` open · `n` new task in column · `shift+←/→` `H/L` move card to the end of the next column (the selection follows) · `shift+↑/↓` `K/J` reorder · `d` delete · `r` reload |
| Task | `tab`/`shift+tab` focus · `←/→` status (when focused) · `ctrl+s` save · `ctrl+e` description in `$EDITOR` (both with any focus) · `a` add link · `c` add comment (when no text field has focus) · in the right pane: `↑/↓` `j/k` move · `enter` open linked task · `e` edit comment · `x` remove link/comment |
| Settings | `↑/↓` `j/k` move · `enter`/`space` toggle or check now |
| Dialogs | `tab`/`shift+tab` next/previous field · `enter` confirm (in a multi-line field it inserts a newline) · `ctrl+s` confirm from any field · `←/→` choose (choice fields) · `y`/`n` answer a y/n question · `esc` cancel |

Key bindings are defined once, and the help is generated from the same definitions.

### 8.4 Mouse
- Every clickable element (tabs, list rows, cards, buttons, status chips, links, settings rows, dialog buttons) has a click region.
- A click selects an item, and a click on an item that is already selected opens it, so a double-click opens it too.
- **Drag and drop:** pressing on a card and releasing over another column or card moves it there. It lands before the card under the cursor, or at the end of the column. Pressing and releasing on the same card counts as a click.
- The mouse wheel scrolls the column or pane under the cursor without moving the selection. The next key that moves the selection scrolls back to it.

### 8.5 Implementation notes
- Service calls run synchronously in the Bubble Tea `Update` method; they only touch the local database.
- These run asynchronously as `tea.Cmd`s: the update check, the external editor (`tea.ExecProcess`) and waiting for `Watch` signals.
- The root `View()` uses the alternate screen and cell-motion mouse mode, and wraps the content in `zone.Scan`.
- The author for comments comes from `os/user`, falling back to `$USER`, then `unknown`.

## 9. Entry point (`cmd/board`)

1. Parse the arguments: `-version` (prints the version and exits), and the `serve` subcommand with its `-addr` flag (13.2). Any other argument, such as an unknown command or an extra argument after `serve`, prints what was not understood and exits with 2.
2. Take the data folder from `main.dataDir`, which is set at build time. If it is empty or not absolute, exit with a message saying to build with `make`.
3. Create the folder if it is missing, and call `sqlitestore.Open(<dataDir>/board.db, 500ms)`, which creates and migrates the database.
4. Load the settings with `config.Load(store)`, create the service with `tracker.NewService(store, tracker.SystemClock{})`, and start `store.Watch(ctx)`.
5. Get the comment author (8.5).
6. Build the update checker from `version.Repo` and `version.Version`.
7. Run the UI. Close the store when it exits.
   - With `serve`, run the HTTP server instead (13.11). It skips the startup update check, and stops in the order of 13.2.

## 10. Build

A root `Makefile`. All targets run inside `src/`.

| Target | Does |
|---|---|
| `build` | builds `bin/board` |
| `run` | builds and runs |
| `serve` | builds and runs `bin/board serve -addr $(ADDR)` |
| `test` | `go test ./...` |
| `vet` | `go vet ./...` |
| `fmt` | `gofmt -w` |
| `tidy` | `go mod tidy` |
| `clean` | removes build output; never touches `data/` |

Variables:
- `VERSION`: defaults to `git describe --tags --always --dirty`, or `dev`.
- `REPO`: GitHub `owner/name`, `zanvd/board` by default.
- `DATA_DIR`: the data folder, `$(CURDIR)/data` by default, so the database stays in the checkout. Override it to run against scratch data, for example `make run DATA_DIR=/tmp/board-scratch`. It must be absolute.
- `ADDR`: the address `make serve` passes to `-addr`, `127.0.0.1:7878` by default. It must be `127.0.0.1` or `[::1]` and a port (13.2).

`VERSION`, `REPO` and `DATA_DIR` are passed to the build via `-ldflags "-X board/version.Version=… -X board/version.Repo=… -X main.dataDir=…"`. The path is baked in, so moving the checkout requires a rebuild.

## 11. Testing

- **tracker:** service tests against the in-memory store and settable clock in `tracker/trackertest`. The in-memory `Update` works on a copy and keeps it only when `fn` returns nil. Like SQLite, it assigns comment IDs that only go up. tracker's tests are in package `tracker_test` and pass a `trackertest.Clock` to `NewService`. The tui tests use the same store. The tests cover:
  - key validation
  - rejecting a duplicate project key
  - task numbering that skips deleted IDs
  - rank renumbering on move and reorder
  - inverse link resolution
  - adding links by inverse kind
  - rejecting cross-project links and parent cycles
  - cleaning up references on task delete
  - `ErrConflict`
  - comment add, edit and delete
  - a failed operation leaves no partial change
- **sqlitestore** (database in `t.TempDir()`):
  - a round trip of projects, tasks, links and comments
  - the first open creates the schema at the latest version, and reopening is a no-op
  - a database at an older version migrates and keeps its rows
  - a database at a newer version is refused
  - a failing migration step leaves the version and schema unchanged
  - deleting a project removes its tasks, links and comments
  - comment IDs aren't reused after the newest comment is deleted, and saving a task leaves its comments unchanged
  - `Update` rolls back when `fn` returns an error
  - two stores on the same file creating tasks concurrently: all IDs are unique and nothing is lost
  - `Watch` sends a signal when another store commits
  - an invalid row gives an error that names the row
  - timestamps round-trip exactly
- **config:** against a map-backed fake store: defaults for missing keys, a round trip, an error for an invalid value.
- **update:** an `httptest` server for the newer / same / older / dev / unconfigured / HTTP error cases.
- **tui:** model-level tests for board navigation, moving a card with `shift+→`, opening a task, and toggling the startup check in settings, which saves it.
- **HTTP API:** the tests in 13.13, for `httpapi` and `board serve`, and for what the API adds to `tracker` and `sqlitestore`.

## 12. Acceptance checks

1. `make tidy fmt vet test` passes.
2. After `make build DATA_DIR=<scratch>`, the first run of `bin/board` creates `<scratch>/board.db` and opens Projects directly. After a normal `make run`, `git status` shows nothing from `data/`.
3. Projects and tasks can be created, edited, moved (keyboard and drag), reordered and deleted. The rows in the database match section 3.
4. Links show their inverse on the other task. A link to another project is refused.
5. Two instances on the same database:
   - Changes in one appear in the other without a manual reload.
   - Creating tasks at the same moment gives unique IDs.
   - Saving a stale edit shows the conflict dialog.
6. A build without `REPO` reports a newer version at startup if it exists and from "Check now". With `REPO=`, the startup check is silent and "Check now" fails.
7. Settings shows the database's absolute path, and turning the startup check off survives a restart.
8. A binary built without `DATA_DIR` (a plain `go build`) exits with a message saying to build with `make`.
9. The API acceptance checks in 13.13 pass.

## 13. Addendum A: HTTP API

> **Status: approved 2026-12-08, built in milestones M13–M17.** Sections 1–12 and `AGENTS.md` have been updated to match (13.14). `PLAN.md` section 7 splits the work into milestones M13–M17.

### 13.1 Purpose
- `board serve` runs a JSON API over HTTP. It is another UI on `tracker.Service` (4.1), like the TUI, and it runs alongside any number of TUIs on the same database (section 5).
- It is built for three kinds of client:
  - a **web UI** in the browser, which needs everything the TUI can do, plus live updates
  - an **MCP server** that turns API calls into tools for agents, which needs stable error codes, one-call reads and safe writes
  - **scripts** such as `curl`
- The layering is MCP server → HTTP API → `tracker.Service`. The MCP server never calls `tracker` or the database directly, so `board serve` must be running for it to work.
- Neither client is part of this addendum. The web UI is a separate project that talks to the API from its own origin (13.4). The MCP server is built later, on top of this API.

### 13.2 Running
- **Command:** `board serve [-addr ip:port]`. The default address is `127.0.0.1:7878`. Port `0` picks a free port.
- **Loopback only:**
  - The host must be exactly `127.0.0.1` or `[::1]`.
  - Other loopback IPs, such as `127.0.0.2`, a zoned `[::1%lo]` or `[::ffff:127.0.0.1]`, are refused: the `Host` check of 13.3 accepts no other IP, so the server would start and then refuse every request.
  - Hostnames, including `localhost`, are refused: Go binds only one of the addresses a name resolves to, and the name proves nothing about that address. So are `0.0.0.0`, an empty host (`:7878`) and LAN addresses.
  - The refusal message is "serve listens only on 127.0.0.1 or [::1] because the API has no authentication".
  - The port must be a number from 0 to 65535, or `serve` refuses with "the port must be a number from 0 to 65535". Service names such as `http` are refused too.
  - Both checks run before the data folder is opened, so a refused address changes nothing. `serve` exits with 2.
  - After listening, `serve` also checks that the bound address is `127.0.0.1` or `::1`.
- **Startup:** the same data folder and steps as the TUI (section 9, steps 2–6). There is no startup update check, since there is nobody to show it to. Clients ask for one with `POST /update-check`. When it is ready it prints `board API listening on http://<ip>:<port>` to stdout, with the real port.
- **Logging:** one line per request (method, path, status, duration) to stderr with `log/slog`. Nothing is written to files.
- **Gate:** a layer just inside the middleware of 13.3, before routing, counts the requests in progress. Under one mutex, it either answers 503 `unavailable` because shutdown has started, or adds the request to the count. The count goes down when the handler returns.
  - It is inside the middleware of 13.3, so its 503 carries `nosniff` and, for a loopback `Origin`, the CORS headers, like any other answer. A page's `fetch` can then read the 503 instead of seeing a CORS error.
  - Request logging is outside both, so the gate's 503s and the refusals of 13.3 are logged too.
  - Neither logging nor the middleware of 13.3 touches the store, so the gate doesn't need to count them. During shutdown, a request the middleware refuses still gets its 403, 413 or 415, and a preflight still gets its 204.
  - Its 503 is rarely seen. Go's `Shutdown` closes the listener before it calls `Drain`, and drops without an answer any request it reads after that, so a client that arrives during shutdown sees a connection error. Only a request that was read just before shutdown started, and reaches the gate after `Drain`, gets the 503.
  - It also makes the count safe to wait on, because no request can join the count once shutdown has started.
- **Stopping:** on `SIGINT` or `SIGTERM`, in this order:
  1. `Drain`: close the gate, then close every event stream. Streams never end on their own, so they are closed first, through the broadcaster. `Drain` is registered with `http.Server.RegisterOnShutdown`.
  2. `http.Server.Shutdown`, which stops accepting connections and waits up to 5 s for the requests in progress.
     - Connections that haven't sent a whole request yet are closed at once, along with any accepted after this point. `Shutdown` would otherwise count each one as busy until it is 5 s old, and browsers keep spare connections open, so stopping would take 5 s instead of happening at once.
  3. If those 5 s run out, `http.Server.Close` drops what is left. Go doesn't stop the handlers behind those connections, so a handler can still be inside its `Store.Update`.
  4. `Wait(ctx)`: wait until no handler is running, with a new 5 s limit that starts after `Close`. It also closes the gate and ends every event stream, in case `Drain` hasn't run yet.
     - It doesn't reuse the `Shutdown` context: `Wait` only has work when `Shutdown` has run out of time, so that context has always expired by then.
     - Handlers rarely need the time, because each is one transaction whose statements wait at most the 5 s `busy_timeout`. The limit guards against a bug that leaves a handler stuck.
     - If the limit runs out, `Wait` returns `ctx.Err()`. The server logs how many handlers are still running and goes on with the next steps.
     - A dropped handler's write still commits or rolls back as a whole, even if the process exits during it (WAL rolls it back on the next open), but its client never hears which.
  5. Stop `Watch` and wait for its channel to close, as the TUI path does (section 9).
  6. Close the store. No poll can still be using it, and no handler either unless `Wait` ran out of time. A handler still running then gets an error from the closed store, or ends with the process.

  It then exits with 0, or with 1 if `Wait` ran out of time. Stopping takes at most about 10 s.

  A second `SIGINT` or `SIGTERM` during these steps kills the process at once, with Go's default handling. The store isn't closed then, but a write in progress still commits or rolls back as a whole (WAL rolls it back on the next open).
- **`Watch` stopping:** `Watch` closes its channel when a poll fails (4.4). Without it, clients would silently stop getting live updates, so the server logs "live updates stopped", shuts down as above and exits with 1. A browser's `EventSource` keeps retrying while the server is down, and an MCP server sees connection errors, so the failure shows up instead of hiding.

### 13.3 Safety without authentication
The API has no authentication, by design. Anything that can reach the port can do anything with the data. Three kinds of caller are considered:

1. **Other machines** are kept out: the server listens only on a loopback IP (13.2).
2. **Other local users** are not kept out. Any account on the machine, or a container sharing the host network, can connect to loopback. `data/` is created with mode `0755`, so other users can at most read the database file. Through the API they can also write. The README says so: run `board serve` only on a machine you don't share.
3. **Web pages in the user's browser** are kept out. Any page can send requests to `127.0.0.1`. A single middleware runs before routing and checks every request:
   - **Host:** the hostname in the `Host` header must be `localhost`, `127.0.0.1` or `[::1]`, or the request gets 403 `forbidden_host`. This stops DNS rebinding, where `evil.example` resolves to `127.0.0.1` and the browser treats the API as the page's own origin.
   - **Origin:** if the request has an `Origin` header, it must be a loopback origin. That means scheme `http` or `https`, a host that is exactly `localhost`, `127.0.0.1` or `[::1]`, and any port. Any other origin, including `null`, `http://localhost.evil.example` and `http://127.0.0.1.nip.io`, gets 403 `forbidden_origin`. Requests without `Origin` (`curl`, the MCP server, other programs) are allowed.
   - **JSON bodies:** a request with a body must have `Content-Type: application/json` (parameters such as `charset=utf-8` are allowed), or it gets 415 `unsupported_media_type`. A browser can't send that type to another origin without a CORS preflight, so a page can't change data with a plain form or a `text/plain` fetch.
   - **No credentials:** the API uses no cookies and never sends `Access-Control-Allow-Credentials`.

   Two more rules close the gap left by `GET`. Browsers send no `Origin` on simple cross-site `GET`s, such as `<img>`, `<script>` or a `no-cors` fetch.
   - **`GET` is safe:** a `GET` never changes data and never reaches outside the machine. That is why the update check, which calls GitHub, is a `POST`. Browsers always send `Origin` on a `POST`.
   - **No sniffing:** every response carries its real `Content-Type` and `X-Content-Type-Options: nosniff`, so a page can't load a response as a script or style.

The README says that the API has no authentication, must not be used on a shared machine, and must never be exposed beyond the machine: no port forwarding, reverse proxy or tunnel.

### 13.4 CORS
- A response to an allowed `Origin` carries:
  - `Access-Control-Allow-Origin: <that origin>`
  - `Access-Control-Expose-Headers: Location`
  - `Vary: Origin`
- A preflight (`OPTIONS` on any path) with an allowed `Origin` gets 204 with:
  - `Access-Control-Allow-Methods: GET, POST, PATCH, DELETE`
  - `Access-Control-Allow-Headers: Content-Type`
  - `Access-Control-Max-Age: 600`
- So the web UI, served from its own local origin (for example a dev server on `http://localhost:5173`), works without configuration. `board serve` serves only the API, never the web UI's files.

### 13.5 Conventions
- **Base path:** `/api/v1`. Within v1, changes are only additive: new endpoints, new response fields, new optional request fields. Clients ignore response fields they don't know. Any other change needs `/api/v2`.
- **JSON:** UTF-8. Field names are `snake_case` and match section 2 and the schema in 3.2.
- **Timestamps:** RFC 3339 with nanoseconds, in UTC, exactly as stored (3.3). A task's `updated_at` can be sent back as `base_updated_at` and compares exactly.
- **Lists** are always arrays, never `null`. A map of task counts always has all four statuses.
- **Request bodies:**
  - at most 1 MiB, or 413 `too_large`
  - unknown fields and trailing data are rejected with 400 `bad_request`, so a misspelled field is an error and not silently ignored
  - a required field that is missing, or a field of the wrong JSON type, is also 400 `bad_request`, and the message names the field
  - values are checked by `tracker`, which gives 422 `invalid` (13.6)
- **Success:**
  - 200 with a body.
  - 201 with a body for a create. The response also has a `Location` header when the new resource has its own URL (projects and tasks).
  - 204 when there is nothing to return.
- **Path values:** project keys and task IDs are case-sensitive. A path value that can't name anything gives 404 `not_found`, the same as one that names nothing: a malformed key (checked with `ValidateKey`), a malformed task ID (`ParseID`), a comment ID that isn't a positive integer, or an unknown link kind. A malformed value in a request body is still 422 `invalid`.
- **Router responses:** `ServeMux`'s own 404 and 405 replies are plain text, and it redirects paths such as `/a/../b` and trailing-slash variants. The handler wraps them, so every one of those replies is JSON in the 13.6 shape, a 405 keeps its `Allow` header, and nothing is redirected: an unclean path is a 404.
- **One transaction, no read-back:** every change is one service call, so one `Store.Update` (4.3), and the response is built only from what that call returned. A handler never reads again after a write. A second read could fail, or see a later change, and then make a successful write look like it failed. Where a service call returns nothing, the response is 204.
- **Types:** `tracker` types still carry no struct tags. `httpapi` has its own request and response types and maps them.

### 13.6 Errors
Every error has this body. `message` is the wrapped error text, for people. `code` is stable, for programs.
```json
{ "error": { "code": "not_found", "message": "update task: task \"PROJ-9\": not found" } }
```

| Cause | Status | `code` |
|---|---|---|
| `ErrCorrupt` (invalid stored data, 13.9) or `config.ErrInvalid` (an invalid stored setting). Checked before `ErrInvalid`, which `ErrCorrupt` also wraps. | 500 | `corrupt_data` |
| `ErrNotFound`, an unknown path, or a path value that can't name anything (13.5) | 404 | `not_found` |
| `ErrInvalid` | 422 | `invalid` |
| `ErrCycle` | 422 | `cycle` |
| `ErrExists` | 409 | `exists` |
| `ErrConflict` | 409 | `conflict` |
| Malformed JSON, unknown or missing field, wrong type | 400 | `bad_request` |
| Method not allowed on the path (with an `Allow` header) | 405 | `method_not_allowed` |
| Body over 1 MiB | 413 | `too_large` |
| Body without `Content-Type: application/json` | 415 | `unsupported_media_type` |
| Host or Origin refused (13.3) | 403 | `forbidden_host`, `forbidden_origin` |
| The update check failed | 502 | `upstream_error` |
| The server is shutting down (13.2) | 503 | `unavailable` |
| Anything else | 500 | `internal` |

**Conflict:** a 409 `conflict` from `PATCH /tasks/{id}` also carries the stored task in `error.current` (a Task, 13.7). `PatchTask` builds it inside the same transaction that found the conflict (13.9), so it is exactly the version the edit collided with. The client can show it and then either drop its edit, or overwrite by sending the edit again with `base_updated_at` set to `current.updated_at`. These are the [Reload] and [Overwrite] choices of section 5.

### 13.7 Resources
**ProjectSummary**
```json
{ "key": "PROJ", "name": "Project", "counts": { "todo": 2, "in_progress": 1, "in_review": 0, "done": 4 } }
```
`next_task_number` is internal and isn't shown.

**Board.** Four columns in the order of section 2. Each column's tasks are sorted by (rank, number). A card has no description, links or comments.
```json
{
  "project": { "key": "PROJ", "name": "Project" },
  "columns": [
    { "status": "todo", "tasks": [
      { "id": "PROJ-1", "number": 1, "summary": "Write the spec", "status": "todo", "rank": 0,
        "created_at": "2026-12-03T09:00:00.123456789Z", "updated_at": "2026-12-03T09:00:00.123456789Z" }
    ] },
    { "status": "in_progress", "tasks": [] },
    { "status": "in_review", "tasks": [] },
    { "status": "done", "tasks": [] }
  ]
}
```

**Task.** All of a task in one response.
```json
{
  "id": "PROJ-1", "project_key": "PROJ", "number": 1,
  "summary": "Write the spec", "description": "Multi-line\ntext", "status": "todo", "rank": 0,
  "created_at": "2026-12-03T09:00:00.123456789Z", "updated_at": "2026-12-03T09:05:00.5Z",
  "links": [
    { "kind": "parent", "id": "PROJ-7", "summary": "Epic", "status": "in_progress" },
    { "kind": "blocked_by", "id": "PROJ-3", "summary": "Pick a port", "status": "done" }
  ],
  "comments": [
    { "id": 12, "author": "zvd", "body": "Looks good", "created_at": "2026-12-03T09:01:00Z",
      "updated_at": "2026-12-03T09:01:00Z", "edited": false }
  ]
}
```
- `links` are in the order of 4.3 (`Task(id)`): Parent, Children, Blocks, Blocked by, Related, each sorted by task number.
- A listed link `{kind, id}` on task T means the same as adding it with `POST /tasks/T/links {kind, task_id: id}`. Its `kind` and `id` can be passed straight to `DELETE /tasks/T/links/{kind}/{task_id}`. In words, for a link `{kind, id: X}` on task T:

  | `kind` | Meaning | Adding it… |
  |---|---|---|
  | `parent` | X is T's parent | replaces T's previous parent |
  | `child` | X is T's child | replaces X's previous parent |
  | `blocks` | T blocks X | |
  | `blocked_by` | X blocks T | |
  | `related` | T and X are related | either direction is the same link |

  In the example, PROJ-7 is PROJ-1's parent, and PROJ-3 blocks PROJ-1. The MCP server's tool descriptions use these sentences, because a `parent` link added the wrong way round silently replaces a parent.
- Comment `id`s are shown so a client can edit or delete a comment. The TUI still doesn't show them.
- `edited` is `Comment.Edited()`.

**Comment.** As in a Task's `comments`.

**Settings**
```json
{ "check_updates_on_startup": true }
```

**UpdateResult.** All fields are always present. When no repo is configured (`ErrNotConfigured`), `configured` is `false`, `latest` and `url` are empty and `newer` is `false`.
```json
{ "current": "v0.1.0", "configured": true, "latest": "v0.2.0", "url": "https://github.com/…/releases/tag/v0.2.0", "newer": true }
```

**Info.** What a client needs to know about the server, so the web UI and the MCP server don't hard-code labels.
```json
{
  "version": "v0.1.0", "db_path": "/home/…/board/data/board.db",
  "statuses":   [ { "value": "todo", "label": "To Do" }, … ],
  "link_kinds": [ { "value": "parent", "label": "Parent" }, … ]
}
```

### 13.8 Endpoints
All paths are under `/api/v1`. "Service" names the `tracker.Service` method each endpoint calls (4.3 and 13.9).

| Method and path | Service | Request body | Success |
|---|---|---|---|
| `GET /info` | — | | 200 Info |
| `GET /projects` | `ListProjects` | | 200 `[ProjectSummary]`, sorted by key |
| `POST /projects` | `CreateProject` | `{key, name}` | 201 ProjectSummary (all counts 0); `Location: /api/v1/projects/{key}` |
| `GET /projects/{key}` | `Project` | | 200 ProjectSummary |
| `PATCH /projects/{key}` | `RenameProject` | `{name}` | 204 |
| `DELETE /projects/{key}` | `DeleteProject` | | 204 |
| `GET /projects/{key}/board` | `Board` | | 200 Board |
| `POST /projects/{key}/tasks` | `CreateTask` | `{summary, description?, status?, links?}` | 201 Task; `Location: /api/v1/tasks/{id}` |
| `GET /tasks/{id}` | `Task` | | 200 Task |
| `PATCH /tasks/{id}` | `PatchTask` | `{summary?, description?, status?, base_updated_at}` | 200 Task, or 409 `conflict` (13.6) |
| `POST /tasks/{id}/move` | `MoveTask` | `{status, position?}` | 204 |
| `DELETE /tasks/{id}` | `DeleteTask` | | 204 |
| `POST /tasks/{id}/comments` | `AddComment` | `{body, author?}` | 201 Comment |
| `PATCH /tasks/{id}/comments/{comment_id}` | `EditComment` | `{body}` | 204 |
| `DELETE /tasks/{id}/comments/{comment_id}` | `DeleteComment` | | 204 |
| `POST /tasks/{id}/links` | `AddLink` | `{kind, task_id}` | 204 |
| `DELETE /tasks/{id}/links/{kind}/{task_id}` | `RemoveLink` | | 204 |
| `GET /settings` | `config.Load` | | 200 Settings |
| `PATCH /settings` | `config.Load`, then `config.Save` | `{check_updates_on_startup?}` | 200 Settings, as saved |
| `POST /update-check` | `update.Checker.Check` | none | 200 UpdateResult, or 502 `upstream_error` |
| `GET /events` | `Watch` (13.10) | | 200 `text/event-stream` |

Details:
- **Create task:** `description` defaults to `""` and `status` to `todo`. The task goes to the end of its column (4.3).
  - **`links`** is an optional array of `{kind, task_id}`, the same shape as the body of `POST /tasks/{id}/links`. Each entry is a link from the new task, with the meaning in 13.7, so `{"kind": "parent", "task_id": "PROJ-7"}` makes PROJ-7 the new task's parent. It defaults to `[]`.
  - **One transaction:** the task and all its links are created in the one `Store.Update` of `CreateTask` (13.9). If any link fails, nothing is created, and the task number isn't used up.
  - **Rules:** each link follows the rules of `AddLink`, applied in the order given:
    - the kind must be one of the five, and the other task must be in the same project and must not be the new task itself
    - a repeated link is not an error
    - `child` replaces the other task's previous parent, as in 13.7
    - a cycle of parents is 422 `cycle`
    - two `parent` entries naming different tasks are 422 `invalid`, because a task has only one parent
  - **Unknown task:** a `task_id` that names no task is 422 `invalid`, not 404. A 404 from this path would read as "the project doesn't exist".
  - Every link error names its entry, for example `links[2]: …`.
  - **Response:** the new Task, with its resolved `links` in the order of 13.7 and empty `comments`. It is built from what `CreateTask` returned, so there is no read-back (13.5).
- **Patch task:** an omitted field keeps its stored value. `base_updated_at` is required, so a client always works from a task it has read, and can't overwrite an edit it hasn't seen. The rules are those of `PatchTask` (4.3): if nothing differs, nothing is written and the stored task is returned, even with an out-of-date base. A status change moves the task to the end of its new column.
- **Move:** `status` is required, and the same status as now means a reorder. `position` is the final index in the target column, counted without the task and clamped (4.3). When it's omitted, the task goes to the end of the column. A move needs no `base_updated_at`, as in the TUI (5).
- **Comments:** `author` defaults to the server's author (8.5, the OS username). A client can name another author, for example the MCP server writing as an agent. The author is trimmed, and must not be empty or contain a line break (`ErrInvalid`). The response is the new Comment, with the ID the store assigned. A comment has no URL of its own, so there is no `Location`.
- **Links:** `kind` is any of the five kinds in 13.7, and `task_id` is the other task. Adding a link that already exists is not an error (section 2). Removing a link that doesn't exist is 404.
- **Settings:** an omitted field keeps its value. The last writer wins (section 5).
- **Update check:** a `POST` with no body (13.3). It runs on every request, with the 5 s timeout of section 7, so a client shouldn't call it often. The web UI calls it once on load when `check_updates_on_startup` is on, which matches the TUI.

### 13.9 Service changes
The API needs a few small additions to `tracker` and `sqlitestore`. The TUI keeps working as it does now.
- **`Project(key) (ProjectSummary, error)`:** one project with its task counts. `ErrNotFound` if it doesn't exist.
- **`PatchTask(id, TaskPatch) (TaskDetail, error)`**, with `TaskPatch{Summary, Description *string; Status *Status; BaseUpdatedAt time.Time}`:
  - A `nil` field keeps the stored value, and the rest follows the `PatchTask` rules in 4.3.
  - It returns the task with resolved links, built in the same transaction from the project's tasks, which it has already loaded.
  - On a conflict, it returns a `*ConflictError{Current TaskDetail}` that wraps `ErrConflict`. `Current` is built in the same transaction.
  - M13 kept `UpdateTask` as `PatchTask` with all three fields set, returning `Task` and `ErrConflict`, so the TUI didn't change. M13.1 removed `UpdateTask` and `TaskUpdate`: the TUI calls `PatchTask` with all three fields set.
- **`CreateTask(key, NewTask) (TaskDetail, error)`**, with `NewTask` gaining `Links []NewLink` and `NewLink{Kind LinkKind; TaskID string}`:
  - It creates the task and its links in one transaction, with the rules of 13.8.
  - A link to a task that doesn't exist wraps `ErrInvalid` here, not `ErrNotFound` as in `AddLink`, so that `ErrNotFound` from `CreateTask` always means the project.
  - The link rules move out of `AddLink` into one unexported helper that works on the project's loaded tasks. `AddLink` and `CreateTask` both call it, so the two can't drift apart.
  - It returns the task with resolved links, built in the same transaction.
  - The TUI passes no links and uses the result's `Task`. That one call site changes, and nothing it shows does.
- **Comment author:** `AddComment` trims the author and rejects an empty one or one with a line break (`ErrInvalid`), using a new exported `ValidateAuthor`. Loading doesn't check authors, so existing rows stay valid.
- **`ErrCorrupt`:** a new sentinel error for invalid stored data. It is wrapped together with `ErrInvalid`, so `errors.Is(err, ErrInvalid)` still holds and the TUI is unaffected. The API can now tell bad stored data (500) apart from bad input (422). It is used by:
  - the load errors of 3.3 (`tasks row "PROJ-3": invalid status "doing"`)
  - the "link to unknown task" error in `resolveLinks`, which can only come from stored data

### 13.10 Live updates
`GET /api/v1/events` is a Server-Sent Events stream, so a browser can use `EventSource`.
- **On connect:** the stream first subscribes to the broadcaster, so no change can slip in between. It then sends `retry: 2000`, then `event: ready` with `data: {}`. Changes made while a client was disconnected are not replayed, so a client reloads what it shows after every `ready`, including after an automatic reconnect.
- **On change:** `event: changed` with `data: {}`, whenever `Watch` signals (4.4). There is no detail about what changed. The client reloads what it shows, keeping the selection on the same project key or task ID, like the TUI (section 5). The server's own writes also signal, so web UI tabs see each other's changes.
- **Coalescing:** a client that is slow to read has at most one `changed` pending, as with `Watch`.
- **`HEAD`:** gets 405 `method_not_allowed` with `Allow: GET`, and so does every other method but `GET`. `ServeMux` sends `HEAD` to a `GET` pattern, and Go discards the body of a `HEAD` response without an error, so a `HEAD` stream would never end. A client that reuses the connection would then wait forever for its next answer. `ServeMux` would also list `HEAD` in the `Allow` header of the other methods' 405, so the router answers both for this path.
- **Keep-alive:** a comment line (`: ping`) every 25 s keeps the connection open through browsers and lets the server notice clients that have gone.
- **Fan-out:** the server runs one `Watch`. A broadcaster in `httpapi` passes its signals to every connected stream.
- **One stream per browser:** without TLS, browsers talk HTTP/1.1 to the API and allow only 6 connections to it. Every open stream holds one of them, so with 6 tabs each holding its own stream, every other request queues forever. The web UI therefore keeps a single stream per browser and shares it between tabs, for example with a `SharedWorker`, or with one leader tab passing events on over `BroadcastChannel`.
- The MCP server doesn't need this endpoint, because tools are request and response.

### 13.11 Package and wiring
- **`src/httpapi/`:** the HTTP handlers, the middleware of 13.3 and 13.4, the error mapping of 13.6, the JSON types and the event broadcaster.
  - `New(Deps) *Server`, with `Deps{Service *tracker.Service; Settings config.Store; Checker UpdateChecker; Changes <-chan struct{}; Author, DBPath, Version string; Logger *slog.Logger}`.
  - `Server` is an `http.Handler`, and has `Drain()` and `Wait(ctx) error` for shutdown (13.2).
  - `UpdateChecker` is defined in `httpapi`, as it is in `tui`.
  - It imports `tracker`, `config` and `update` (for `update.Result`), like `tui`. It doesn't import `tui` or `sqlitestore`.
- **Dependency direction:** `tui → tracker ← sqlitestore`, and `httpapi → tracker`. No business logic goes in `httpapi`. Anything a client couldn't do with `tracker.Service` alone belongs in `tracker`.
- **`main`:**
  - `board serve` opens the store, builds the service and starts `Watch` as the TUI path does.
  - It then runs an `http.Server` with `ReadHeaderTimeout: 10s` and `IdleTimeout: 120s`. There is no `WriteTimeout`, because event streams stay open.
  - The serving code is `serve(ctx, store, cfg)`, which returns when `ctx` is cancelled or `Watch` stops. `cfg` holds the address, the database path for `/info`, the writer for the "listening" line, the logger and the 5 s limit, so tests can shorten it.
  - Only `run` turns `SIGINT` and `SIGTERM` into a cancelled context, so tests can stop the server without sending signals. It uses `signal.Notify` with its own goroutine, not `signal.NotifyContext`: the goroutine calls `signal.Stop` on the first signal, before it cancels the context, so the second one gets Go's default handling (13.2). `NotifyContext` would keep catching signals until `run` returns.
- **Libraries:** standard library only: `net/http` with method and wildcard patterns in `ServeMux`, `encoding/json/v2`, `log/slog` and `os/signal`. There is no router and no SSE library.
  - JSON uses `encoding/json/v2`, not `encoding/json`. The v1 package matches field names regardless of case, keeps the last of two duplicate fields and replaces invalid UTF-8, so it would accept bodies that 13.5 rejects. v2 rejects all three.

### 13.12 Not in scope for the API
- Authentication, authorization, TLS, and listening on anything but a loopback IP
- Protection from other users of the same machine (13.3)
- The web UI (a separate project), the MCP server, and serving static files
- A machine-readable API description such as OpenAPI. The only clients are the web UI and the MCP server, and this section is their contract.
- Search, filtering and pagination. A board is one response, and the boards this app is built for are small.
- Saying in an event what changed, and replaying missed events
- Batch operations and rate limiting
- `ETag` and `If-Match`. `base_updated_at` covers only the draft fields, as in section 5, which isn't what an `ETag` promises.

### 13.13 Tests and acceptance
**Tests** (in addition to section 11). `httpapi` is tested with `httptest`, against a real `tracker.Service` on the in-memory store and settable clock, with a fake `config.Store` and a fake update checker.
- **tracker:**
  - `Project`, with its counts and `ErrNotFound`.
  - `PatchTask`:
    - each field alone, and `nil` fields keeping their values
    - nothing written and no conflict when nothing differs
    - a status change to the end of the new column
    - resolved links in the result
    - `*ConflictError` with the current task, matching `errors.Is(err, ErrConflict)`
  - `CreateTask` with links:
    - each kind, including `child` replacing the other task's parent
    - resolved links in the result
    - a repeated link, which is not an error
    - two different parents, a cycle, a self link, another project's task and an unknown task, each leaving nothing created and the next task number unchanged
  - The existing `AddLink` tests pass unchanged after the rules move into the helper.
  - Author validation.
  - The existing `UpdateTask` tests pass unchanged (M13; in M13.1 they become `PatchTask` tests).
- **sqlitestore:** an invalid row's error matches both `ErrCorrupt` and `ErrInvalid`.
- **Safety:**
  - **Host:** a foreign `Host` gets 403.
  - **Origin:**
    - `https://evil.example`, `null`, `http://localhost.evil.example` and `http://127.0.0.1.nip.io` get 403.
    - A loopback `Origin` gets the CORS headers, including `Access-Control-Expose-Headers: Location`.
    - A request with no `Origin` is allowed.
  - **Preflight:** gets 204 with the allowed methods and headers.
  - **Bodies:** `text/plain` gets 415, and a body over 1 MiB gets 413.
  - **Response headers:** every response has `X-Content-Type-Options: nosniff`.
- **Errors:**
  - every row of 13.6, including `ErrCorrupt` and `config.ErrInvalid` winning over `ErrInvalid`
  - unknown fields, missing fields, wrong types and trailing data
  - 405 as JSON, with `Allow`
  - an unknown path, `/a/../b` and a trailing slash each get a JSON 404 and no redirect
  - malformed keys, task IDs, comment IDs and link kinds in the path get 404
- **Endpoints:**
  - each endpoint's success case and its main error cases
  - lists are `[]` and not `null`
  - `Location` on project and task creates
  - a conflict carries `error.current`, and resending with `current.updated_at` overwrites
  - each link kind's meaning in 13.7, and a listed link's `kind` and `id` removing it
  - creating a task with links returns them resolved, and a bad entry gives 422 naming it, with no task created
  - comment author defaults and validation
  - a comment on another task is 404
  - move with and without `position`
- **Events:**
  - `ready` on connect, and a change right after subscribing isn't lost
  - `changed` after a signal, and coalescing for a slow client
  - pings, with a shortened interval
  - `HEAD` gets 405 with `Allow: GET`, and `POST` gets 405 with `Allow: GET` too
  - `Drain` ends every stream
- **Serve:**
  - **Address check:** `127.0.0.1:0` and `[::1]:0` are accepted. `localhost:0`, `0.0.0.0:7878`, `:7878`, `127.0.0.2:7878`, a LAN address, a missing port and the ports `65536` and `http` are refused, and a refused address doesn't create the data folder.
  - **End to end,** through `serve(ctx, …)` with a database in `t.TempDir()`:
    - start on `127.0.0.1:0`
    - create a project and a task over HTTP, and read the board back
    - see `changed` on the event stream when a second store commits
    - cancel `ctx` with a stream open: `serve` returns within 1 s, well under the 5 s limit, and the store is closed
    - cancel `ctx` with a connection open that has sent nothing: `serve` returns within 1 s, and the connection is closed
    - with the limits shortened, a handler that never returns: `serve` still returns, with an error, and the store is closed
  - **`Watch` stopping:** `serve` shuts down and returns an error.
  - **Connections at shutdown:** only those that haven't sent a whole request are closed, and one reported after shutdown started is closed at once.
  - **Arguments:** an unknown command and an extra argument after `serve` exit with 2.
  - **Second signal:** in a child process whose shutdown hangs, a second `SIGINT` kills it.
- **Shutdown gate:**
  - after `Drain`, a new request gets 503 `unavailable`, with the JSON body of 13.6 and `nosniff`, and with the CORS headers when it has a loopback `Origin`
  - `Wait` returns nil only once a handler blocked inside the service has finished, and at once when none is running
  - `Wait` returns `ctx.Err()` when its context ends while a handler is still blocked
  - `Wait` without `Drain` still closes the gate and ends every stream

**Acceptance** (in addition to section 12):
1. `make serve DATA_DIR=<scratch>` prints the address, and the API works with `curl`: create a project and a task, edit, move, comment, link, delete.
2. With the TUI and `board serve` on the same scratch database, a change in either one shows up in the other without a reload. A stale `PATCH` gets 409 with the current task.
3. A page on another local port (for example `python3 -m http.server`) can call the API with `fetch` and read `Location`. `curl -H 'Origin: https://evil.example'` and `curl -H 'Host: evil.example'` get 403.
4. `board serve -addr 0.0.0.0:7878`, `-addr localhost:7878`, `-addr 127.0.0.2:7878` and `-addr 127.0.0.1:99999` refuse to start.
5. With an event stream open, `SIGINT` stops the server within 5 s, and `git status` shows nothing new outside `data/`.

### 13.14 Edits made to sections 1–12 and AGENTS.md
These were made on approval, on 2026-12-08:
- **1 Scope:** list `board serve` and the API among the things the app provides. Drop "An HTTP/agent API… added together with the API" from "Not in scope", and point to 13.12 for what the API leaves out.
- **2 Comment:**
  - `author` is the OS username for the TUI. An API client may name another author (13.8).
  - `id` is not shown in the TUI, but the API exposes it (13.7).
- **3.3 Validation:** load errors wrap `ErrCorrupt` as well as `ErrInvalid` (13.9).
- **4.1 Layout:** add `httpapi/` and the dependency `httpapi → tracker`.
- **4.2 Libraries:** say that the API uses only the standard library.
- **4.3:**
  - add `ErrCorrupt` and `ConflictError` to the errors
  - add `Project`, `PatchTask` and `ValidateAuthor` to the service table
  - `CreateTask` takes links and returns `TaskDetail`
  - note that `resolveLinks`' unknown-target error wraps `ErrCorrupt`
- **4.4 `Watch`:** this process's own writes signal too, and `board serve`'s live updates rely on that (13.10). It is no longer only "harmless".
- **9 Entry point:** step 1 also recognizes the `serve` subcommand and its `-addr` flag. With `serve`, step 7 runs the HTTP server (13.11) instead of the UI.
- **10 Build:** a `serve` target that builds and runs `bin/board serve`, and an `ADDR` variable passed to `-addr`.
- **11 and 12:** the tests and checks in 13.13.
- **`AGENTS.md`:**
  - the command table gets `make serve`
  - "decisions (D1–D9)" becomes "decisions (D1–D24)"
  - the dependency rule lists `httpapi → tracker`
  - also brought up to date: the intro names `board serve`, business logic stays out of `httpapi` too, the struct-tag rule no longer says the API is out of scope, the sentinel errors include `ErrCorrupt`, `ADDR` is described, and the milestones run M0–M17
