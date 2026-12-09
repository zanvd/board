package httpapi

import (
	"fmt"
	"net/http"

	"board/tracker"
)

// router wraps ServeMux so that its own replies come out as JSON errors. ServeMux answers 404 and 405 in plain text,
// and redirects unclean paths such as /a/../b and trailing-slash variants. Here a 405 keeps its Allow header and
// becomes method_not_allowed, and everything else becomes a 404, so nothing is redirected.
type router struct {
	mux *http.ServeMux
}

func newRouter(mux *http.ServeMux) router {
	return router{mux: mux}
}

func (rt router) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// Handler only looks the request up. ServeHTTP has to run the match again, because only it sets the path
	// values on r.
	h, _ := rt.mux.Handler(r)
	if _, ours := h.(endpoint); ours {
		rt.mux.ServeHTTP(w, r)
		return
	}
	// The mux built h itself. Run it on a writer that keeps its reply, to find out which reply it is.
	reply := &muxReply{header: http.Header{}}
	h.ServeHTTP(reply, r)
	if reply.status == http.StatusMethodNotAllowed {
		w.Header().Set("Allow", reply.header.Get("Allow"))
		writeError(w, fmt.Errorf("method %s is not allowed on %s: %w", r.Method, r.URL.Path, errMethodNotAllowed))
		return
	}
	writeError(w, fmt.Errorf("no endpoint at %s: %w", r.URL.Path, tracker.ErrNotFound))
}

// muxReply records the status and headers of one of ServeMux's own replies and drops its body.
type muxReply struct {
	header http.Header
	status int
}

func (m *muxReply) Header() http.Header { return m.header }

func (m *muxReply) WriteHeader(status int) {
	if m.status == 0 {
		m.status = status
	}
}

func (m *muxReply) Write(b []byte) (int, error) {
	m.WriteHeader(http.StatusOK)
	return len(b), nil
}
