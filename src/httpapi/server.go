package httpapi

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"board/config"
	"board/tracker"
	"board/update"
)

// basePath prefixes every endpoint.
const basePath = "/api/v1"

// eventsPath is the event stream.
const eventsPath = basePath + "/events"

// UpdateChecker looks for a newer release, for POST /update-check.
type UpdateChecker interface {
	Check(ctx context.Context) (update.Result, error)
}

type Deps struct {
	Service  *tracker.Service
	Settings config.Store
	Checker  UpdateChecker
	Changes  <-chan struct{} // signals every commit, this process's own included; nil sends no changes
	Author   string          // the default comment author
	DBPath   string
	Version  string
	Logger   *slog.Logger // nil logs nothing
}

// Server is the API's http.Handler.
type Server struct {
	deps         Deps
	handler      http.Handler
	gate         *gate
	changes      *broadcaster
	pingInterval time.Duration
}

func New(d Deps) *Server {
	if d.Logger == nil {
		d.Logger = slog.New(slog.DiscardHandler)
	}
	s := &Server{deps: d, gate: newGate(), changes: newBroadcaster(), pingInterval: pingInterval}
	if d.Changes != nil {
		// Ends when Changes is closed.
		go s.changes.run(d.Changes)
	}
	mux := http.NewServeMux()
	for _, rt := range s.routes() {
		mux.Handle(rt.pattern, rt.handler)
	}
	// The guard runs before routing, so a refused request never reaches a handler. The gate is inside the
	// guard, so it counts every request that can reach one, and its 503 gets nosniff and the CORS headers
	// like any other answer. Logging is outside both, so refusals and 503s are logged too. Neither the guard
	// nor logging touches the store, so the gate needn't count them.
	s.handler = logRequests(d.Logger, guard(s.gate.wrap(newRouter(mux, eventsPath))))
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.handler.ServeHTTP(w, r)
}

type route struct {
	pattern string
	// handler is an endpoint and not any http.Handler, because the router tells a route's handler from
	// ServeMux's own 404, 405 and redirect handlers by that type. Any other type would have its reply
	// replaced by a 404.
	handler endpoint
}

func (s *Server) routes() []route {
	return []route{
		{"GET " + basePath + "/info", s.info},
		{"GET " + basePath + "/projects", s.listProjects},
		{"POST " + basePath + "/projects", s.createProject},
		{"GET " + basePath + "/projects/{key}", s.getProject},
		{"PATCH " + basePath + "/projects/{key}", s.renameProject},
		{"DELETE " + basePath + "/projects/{key}", s.deleteProject},
		{"GET " + basePath + "/projects/{key}/board", s.board},
		{"POST " + basePath + "/projects/{key}/tasks", s.createTask},
		{"GET " + basePath + "/tasks/{id}", s.getTask},
		{"PATCH " + basePath + "/tasks/{id}", s.patchTask},
		{"POST " + basePath + "/tasks/{id}/move", s.moveTask},
		{"DELETE " + basePath + "/tasks/{id}", s.deleteTask},
		{"POST " + basePath + "/tasks/{id}/comments", s.addComment},
		{"PATCH " + basePath + "/tasks/{id}/comments/{comment_id}", s.editComment},
		{"DELETE " + basePath + "/tasks/{id}/comments/{comment_id}", s.deleteComment},
		{"POST " + basePath + "/tasks/{id}/links", s.addLink},
		{"DELETE " + basePath + "/tasks/{id}/links/{kind}/{task_id}", s.removeLink},
		{"GET " + basePath + "/settings", s.getSettings},
		{"PATCH " + basePath + "/settings", s.patchSettings},
		{"POST " + basePath + "/update-check", s.updateCheck},
		{"GET " + eventsPath, s.streamEvents},
	}
}

// endpoint is a handler that either writes its whole response and returns nil, or writes nothing and returns
// the error to answer with.
type endpoint func(w http.ResponseWriter, r *http.Request) error

func (e endpoint) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if err := e(w, r); err != nil {
		writeError(w, err)
	}
}
