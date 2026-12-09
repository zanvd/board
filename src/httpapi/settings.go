package httpapi

import (
	"net/http"

	"board/config"
)

func (s *Server) getSettings(w http.ResponseWriter, _ *http.Request) error {
	st, err := config.Load(s.deps.Settings)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, settingsJSON{CheckUpdatesOnStartup: st.CheckUpdatesOnStartup})
	return nil
}

// patchSettings keeps omitted fields. The last writer wins, as in the TUI.
func (s *Server) patchSettings(w http.ResponseWriter, r *http.Request) error {
	var req patchSettingsRequest
	if err := decode(r, &req); err != nil {
		return err
	}
	st, err := config.Load(s.deps.Settings)
	if err != nil {
		return err
	}
	if req.CheckUpdatesOnStartup != nil {
		st.CheckUpdatesOnStartup = *req.CheckUpdatesOnStartup
	}
	if err := config.Save(s.deps.Settings, st); err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, settingsJSON{CheckUpdatesOnStartup: st.CheckUpdatesOnStartup})
	return nil
}
