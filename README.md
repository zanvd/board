# Board

A terminal kanban app. Data lives in a SQLite database at `data/board.db` in this checkout.
See `SPEC.md` for the design.

## Build and run

```
make build   # builds bin/board
make run     # builds and runs
make test vet fmt tidy
```

Always build with `make`: it bakes the data folder into the binary, and a plain `go build` binary refuses to start.
To use another data folder (it must be absolute):

```
make run DATA_DIR=/tmp/board-scratch
```

`bin/board -version` prints the version. `VERSION` and `REPO` can be overridden on the make command line.
Set `REPO=owner/name` to turn on the update check, which reports a newer GitHub release. To update, pull and rebuild.

## Using it

The app opens on the list of projects. From there, open a project's board, and open a card to edit the task.
`esc` goes back. Outside text fields, `?` shows the keys for the current screen and `s` opens Settings. The mouse works too:
click to select, click again to open, and drag cards between columns.

Several terminals can run board on the same database at once. Each picks up the others' changes, and saving a task
that someone changed in the meantime asks whether to overwrite it, reload it or keep your draft.
