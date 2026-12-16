// Package mcpserver is the board's MCP server, which lets AI agents read and change the board through
// tracker.Service. It holds no business logic: it maps tool inputs to service calls and service results to JSON.
package mcpserver

import (
	"context"
	"errors"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"board/config"
	"board/tracker"
	"board/update"
)

// name is the server name. Clients prefix the tool names with it, so the tools needn't.
const name = "board"

type UpdateChecker interface {
	Check(ctx context.Context) (update.Result, error)
}

type Deps struct {
	Service  *tracker.Service
	Settings config.Store
	Checker  UpdateChecker
	Author   string // the default comment author
	Version  string
	DBPath   string
}

type Server struct {
	deps Deps
	mcp  *mcp.Server
}

func New(d Deps) *Server {
	srv := mcp.NewServer(
		&mcp.Implementation{Name: name, Version: d.Version},
		&mcp.ServerOptions{Instructions: instructions()},
	)
	s := &Server{deps: d, mcp: srv}
	s.addInfoTools()
	s.addProjectTools()
	s.addTaskTools()
	s.addMoveDeleteTools()
	s.addLinkTools()
	s.addCommentTools()
	s.addSettingsTools()
	return s
}

// Run serves one client over t until the client disconnects or ctx ends, and returns nil on a normal stop.
//
// A cancelled ctx is a normal stop. So is the client hanging up on an IOTransport, which is its input ending:
// any answer still pending then can't be sent, and the SDK's error saying so is no failure, as nobody is left
// to read it. Over any other transport, a disconnect while a request is unanswered may return that error.
//
// Run returns only once no tool call is still running, so the caller may close the store as soon as it
// returns. The SDK guarantees that: on a cancelled ctx it closes the session, which waits for the requests in
// progress, and when the input ends the session ends only once they have finished.
func (s *Server) Run(ctx context.Context, t mcp.Transport) error {
	err := s.mcp.Run(ctx, t)
	if err == nil {
		return nil
	}
	if ctx.Err() != nil && errors.Is(err, ctx.Err()) {
		return nil
	}
	if iot, ok := t.(*IOTransport); ok && iot.inputEnded() {
		return nil
	}
	return err
}
