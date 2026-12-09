package httpapi

import (
	"errors"
	"fmt"
	"net/http"

	"board/update"
)

// updateCheck is a POST because it calls GitHub, and a GET must never reach outside the machine.
func (s *Server) updateCheck(w http.ResponseWriter, r *http.Request) error {
	res, err := s.deps.Checker.Check(r.Context())
	out := updateResultJSON{Current: s.deps.Version}
	switch {
	case errors.Is(err, update.ErrNotConfigured):
		// Not an error for the client: the response says so with configured: false.
	case err != nil:
		return fmt.Errorf("%w: %v", errUpstream, err)
	default:
		out.Configured, out.Latest, out.URL, out.Newer = true, res.Latest, res.URL, res.Newer
	}
	writeJSON(w, http.StatusOK, out)
	return nil
}
