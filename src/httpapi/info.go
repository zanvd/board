package httpapi

import "net/http"

func (s *Server) info(w http.ResponseWriter, _ *http.Request) error {
	writeJSON(w, http.StatusOK, toInfo(s.deps.Version, s.deps.DBPath))
	return nil
}
