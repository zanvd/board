# board — Specification

`board` is a terminal (TUI) application for managing projects and their tasks on a kanban board. It is written in Go, works with both the keyboard and the mouse, and keeps all its data in a SQLite database inside the board repository itself.

## 1. Scope

The application provides:

- a **settings menu**: database location (shown), update check
- a **project selection** screen
- a **board** that shows a project's tasks in columns
- a **task view** for editing a task

Requirements that shape the design:

- Business logic is not tied to the UI. Another UI (for example a browser UI) or an API can be built later on the same core.
- The app can run in several terminals at the same time on the same data.
- Nothing is stored outside the board repository. The database and every file the app writes live in its gitignored `data/` folder.
- Code is straightforward. Comments are used where the code isn't clear on its own.
- All Go code lives under `src/`.

Not in scope for this version:

- An HTTP/agent API, and anything only it needs (JSON tags, mapping errors to status codes). These are added together with the API.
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
| `id` | Integer assigned by the database when the comment is added. Unique across all comments and never reused. Internal only: the UI doesn't show it. |
| `author` | The OS username of the person who wrote it. |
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
- **Validation:** `tracker` checks the values (status, link kind, key and ID format) and exports its validators. `sqlitestore` runs them on every row it loads. A row that fails is an error that names the table and the row, such as `tasks row "PROJ-3": invalid status "doing"`, and wraps `ErrInvalid`. Data is never skipped silently. On load:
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
```

Dependency direction: `tui → tracker ← sqlitestore`.
- `tracker` imports no other package from this module. It knows nothing about SQL, files or the terminal.
- `sqlitestore` satisfies `config.Store` with plain string methods, so it doesn't import `config`.
- `main` wires the packages together.
- Any other UI uses `tracker.Service` exactly as the TUI does.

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

### 4.3 `tracker`

**Types.**
- `Status`: constants, `Statuses` (column order), `Label()`, `Valid()`
- `Project`
- `Task`, `Links{Parent string; Blocks, Related []string}`, `Comment`
- `FormatID(key, n)`, `ParseID(id) (key, n, err)`

Types carry no struct tags.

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

**Errors:** `ErrNotFound`, `ErrInvalid`, `ErrExists`, `ErrConflict`, `ErrCycle`, wrapped with context.

**Service.** `Service{store Store; clock Clock}`, built with `NewService(store, clock)`.
- `Clock` is an interface with `Now() time.Time`. `SystemClock{}` reads the real time, and tests pass a `trackertest.Clock`.
- A read-only method runs in one `View`.
- A method that changes data runs in one `Update`. It re-reads what it needs, applies the change and writes it. If it fails, it returns the error from inside `Update`, so nothing it wrote is kept.
- Nothing is cached, so changes made elsewhere are always seen.
- No transaction is ever held while the user types.

| Area | Operation | Behavior |
|---|---|---|
| Projects | `ListProjects()` | Projects with task counts per status, sorted by key. |
| | `CreateProject(key, name)` | `ErrExists` if the key already exists. |
| | `RenameProject(key, name)` | Changes the name only. |
| | `DeleteProject(key)` | Removes the project and all its tasks. |
| Tasks | `Board(key)` | The 4 columns, each sorted by (rank, number). |
| | `Task(id)` | The task plus resolved links (kind, ID, summary and status of the other task), grouped as Parent, Children, Blocks, Blocked by, Related, each sorted by task number. Comments are sorted by ID. |
| | `CreateTask(key, NewTask)` | Gets the next ID and is appended to the end of its column. |
| | `UpdateTask(id, TaskUpdate)` | Applies summary, description and status onto the stored copy. If nothing differs, nothing is written and the stored task is returned, even when `BaseUpdatedAt` is out of date, since there is nothing to overwrite. Otherwise `ErrConflict` if the stored `updated_at` differs from the update's `BaseUpdatedAt`. A status change moves the task to the end of its new column and renumbers the old one. |
| | `MoveTask(id, status, position)` | `position` is the task's final index in the target column, counted without the task and clamped to `[0, n]`. Renumbers the ranks of the affected columns. Only tasks whose rank changed are saved. A move to another column changes the status, so it sets `updated_at`; a reorder within the column doesn't. |
| | `DeleteTask(id)` | Also removes references to the task from the project's other tasks. Children of a deleted task lose their parent. Renumbers the task's column. |
| Comments | `AddComment(id, author, body)` | The store assigns the comment's ID. |
| | `EditComment(id, commentID, body)` | Sets the comment's `updated_at`. If the trimmed body is unchanged, nothing is written, so the comment doesn't show as edited. `ErrNotFound` if the task has no comment with that ID. |
| | `DeleteComment(id, commentID)` | `ErrNotFound` if the task has no comment with that ID. |
| Links | `AddLink(id, kind, otherID)` | Applies the rules in section 2. |
| | `RemoveLink(id, kind, otherID)` | Removes the link from whichever task declares it. Takes any of the five kinds. `ErrNotFound` if there is no such link. |

**Task numbering:** a new task gets the project's `next_task_number`, and the counter is incremented in the same transaction.
- The counter means IDs are never reused after a delete.
- `UNIQUE (project_key, number)` rejects a duplicate if the counter is ever edited by hand.

### 4.4 `sqlitestore`

- **Opening:** `Open(path) (*Store, error)` opens the database at `path`, creating it if it is missing, and applies the migrations (3.4). `Close()` closes it.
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
  - Polls `PRAGMA data_version` on its own connection about every 500 ms.
  - Sends a signal when the value changes, which means another connection committed. That can be another terminal, or this process's own writes, which is harmless.
  - SQLite has no change notifications across processes. `data_version` is its documented way to detect commits made by other connections.
  - Stops when `ctx` is cancelled.

## 5. Running in several terminals

What happens when several copies of the app (or other processes using `tracker`) work on the same database:

- **No lost updates:** every change is one short SQLite write transaction.
  - Writers queue for the write lock (`busy_timeout`). The lock is held only for that operation, never while the user types.
  - Concurrent task creation yields distinct IDs. Comments, links and moves merge with whatever another process just wrote.
- **Edits to the same task:** the task view keeps the user's draft in memory. On save, `UpdateTask` detects that the summary, description or status changed elsewhere (the stored `updated_at` differs from the draft's base), and the UI offers [Overwrite] [Reload] [Cancel]:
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

1. Parse `-version` (prints the version and exits).
2. Take the data folder from `main.dataDir`, which is set at build time. If it is empty or not absolute, exit with a message saying to build with `make`.
3. Create the folder if it is missing, and call `sqlitestore.Open(<dataDir>/board.db)`, which creates and migrates the database.
4. Load the settings with `config.Load(store)`, create the service with `tracker.NewService(store, tracker.SystemClock{})`, and start `store.Watch(ctx)`.
5. Get the comment author (8.5).
6. Build the update checker from `version.Repo` and `version.Version`.
7. Run the UI. Close the store when it exits.

## 10. Build

A root `Makefile`. All targets run inside `src/`.

| Target | Does |
|---|---|
| `build` | builds `bin/board` |
| `run` | builds and runs |
| `test` | `go test ./...` |
| `vet` | `go vet ./...` |
| `fmt` | `gofmt -w` |
| `tidy` | `go mod tidy` |
| `clean` | removes build output; never touches `data/` |

Variables:
- `VERSION`: defaults to `git describe --tags --always --dirty`, or `dev`.
- `REPO`: GitHub `owner/name`, empty by default.
- `DATA_DIR`: the data folder, `$(CURDIR)/data` by default, so the database stays in the checkout. Override it to run against scratch data, for example `make run DATA_DIR=/tmp/board-scratch`. It must be absolute.

All three are passed to the build via `-ldflags "-X board/version.Version=… -X board/version.Repo=… -X main.dataDir=…"`. The path is baked in, so moving the checkout requires a rebuild.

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

## 12. Acceptance checks

1. `make tidy fmt vet test` passes.
2. After `make build DATA_DIR=<scratch>`, the first run of `bin/board` creates `<scratch>/board.db` and opens Projects directly. After a normal `make run`, `git status` shows nothing from `data/`.
3. Projects and tasks can be created, edited, moved (keyboard and drag), reordered and deleted. The rows in the database match section 3.
4. Links show their inverse on the other task. A link to another project is refused.
5. Two instances on the same database:
   - Changes in one appear in the other without a manual reload.
   - Creating tasks at the same moment gives unique IDs.
   - Saving a stale edit shows the conflict dialog.
6. A build with `REPO=charmbracelet/bubbletea VERSION=v0.0.1` reports a newer version at startup and from "Check now". With `REPO` unset, the startup check is silent.
7. Settings shows the database's absolute path, and turning the startup check off survives a restart.
8. A binary built without `DATA_DIR` (a plain `go build`) exits with a message saying to build with `make`.
