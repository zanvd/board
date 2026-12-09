package httpapi

import (
	"fmt"
	"net/http"

	"board/tracker"
)

func (s *Server) addLink(w http.ResponseWriter, r *http.Request) error {
	id, err := pathTaskID(r)
	if err != nil {
		return err
	}
	var req linkRequest
	if err := decode(r, &req); err != nil {
		return err
	}
	if err := s.deps.Service.AddLink(id, tracker.LinkKind(*req.Kind), *req.TaskID); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Server) removeLink(w http.ResponseWriter, r *http.Request) error {
	id, err := pathTaskID(r)
	if err != nil {
		return err
	}
	kind, err := pathLinkKind(r)
	if err != nil {
		return err
	}
	// The path's own task_id is checked like {id}, so a malformed one is a 404.
	other := r.PathValue("task_id")
	if _, _, err := tracker.ParseID(other); err != nil {
		return fmt.Errorf("task %q: %w", other, tracker.ErrNotFound)
	}
	if err := s.deps.Service.RemoveLink(id, kind, other); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}
