# Board

A terminal kanban app. Data lives in a SQLite database at `data/board.db` in this checkout.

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
The update check reports a newer GitHub release of `REPO` (default `zanvd/board`). To update, pull and rebuild.

## Using it

The app opens on the list of projects. From there, open a project's board, and open a card to edit the task.
`esc` goes back. Outside text fields, `?` shows the keys for the current screen and `s` opens Settings.
The mouse works too: click to select, click again to open, and drag cards between columns.

Several terminals can run board on the same database at once. Each picks up the others' changes, and saving a task
that someone changed in the meantime asks whether to overwrite it, reload it or keep your draft.

## API

`board serve` runs a JSON API over HTTP on the same database. It runs alongside any number of TUIs, and each side
sees the other's changes.

> **The API has no authentication.** Anything that can reach the port can read and change all your board data.
> - It listens only on loopback (`127.0.0.1` or `[::1]`), and refuses to start on any other address.
> - Every account on the machine can reach loopback, and so can a container that shares the host's network, so it's
>   unsafe on a machine you share with other users. Run it only on a machine you don't share.
> - Never expose it beyond the machine: no port forwarding, reverse proxy or tunnel.

### Starting it

```
make serve                                  # builds and listens on http://127.0.0.1:7878
make serve ADDR=127.0.0.1:9000              # different port; ADDR='[::1]:7878' for IPv6
make serve DATA_DIR=/tmp/board-scratch      # different data folder (absolute)
make serve ADDR=127.0.0.1:0                 # port 0 picks a free port
```

It prints `board API listening on http://<ip>:<port>` when it's ready, and logs one line per request to stderr.
`CTRL+c` stops it.

Every path is under `/api/v1`, and a request with a body needs `Content-Type: application/json`.
Errors come back as
```
{
  "error": {
    "code": "...",
    "message": "..."
  }
}
```

`GET /api/v1/events` is a Server-Sent Events stream that sends `changed` whenever the data changes, from the API or
from any TUI.

## MCP server

`board mcp` is an MCP server that lets AI agents read and change the board.
It speaks MCP over stdin and stdout, so the client starts it and nothing listens on the network.
It opens the database itself, so `board serve` needn't be running.
It runs alongside any number of TUIs and `board serve`, on the same database.

### Registering it

Build the binary and register the `mcp` command.
`path` to the binary should be absolute.
This example is for Claude Code.

```
make build
claude mcp add --scope user board -- <path>/bin/board mcp
```

Comments that don't set an author are signed `agent`.
You can change this default with the `-author <name>` flag.

```
claude mcp add --scope user board -- <path>/bin/board mcp -author "Rick Astley"
```
