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
