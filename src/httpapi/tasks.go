package httpapi

import (
	"math"
	"net/http"

	"board/tracker"
)

func (s *Server) createTask(w http.ResponseWriter, r *http.Request) error {
	key, err := pathKey(r)
	if err != nil {
		return err
	}
	var req createTaskRequest
	if err := decode(r, &req); err != nil {
		return err
	}
	nt := tracker.NewTask{Summary: *req.Summary, Status: tracker.StatusTodo, Links: make([]tracker.NewLink, 0, len(req.Links))}
	if req.Description != nil {
		nt.Description = *req.Description
	}
	if req.Status != nil {
		nt.Status = tracker.Status(*req.Status)
	}
	for _, l := range req.Links {
		nt.Links = append(nt.Links, tracker.NewLink{Kind: tracker.LinkKind(*l.Kind), TaskID: *l.TaskID})
	}
	d, err := s.deps.Service.CreateTask(key, nt)
	if err != nil {
		return err
	}
	w.Header().Set("Location", basePath+"/tasks/"+d.Task.ID)
	writeJSON(w, http.StatusCreated, toTask(d))
	return nil
}

func (s *Server) getTask(w http.ResponseWriter, r *http.Request) error {
	id, err := pathTaskID(r)
	if err != nil {
		return err
	}
	d, err := s.deps.Service.Task(id)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, toTask(d))
	return nil
}

// patchTask answers a conflict with the stored task in error.current, so the client can reload or overwrite
// by resending with current.updated_at.
func (s *Server) patchTask(w http.ResponseWriter, r *http.Request) error {
	id, err := pathTaskID(r)
	if err != nil {
		return err
	}
	var req patchTaskRequest
	if err := decode(r, &req); err != nil {
		return err
	}
	p := tracker.TaskPatch{Summary: req.Summary, Description: req.Description, BaseUpdatedAt: *req.BaseUpdatedAt}
	if req.Status != nil {
		p.Status = new(tracker.Status(*req.Status))
	}
	d, err := s.deps.Service.PatchTask(id, p)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, toTask(d))
	return nil
}

func (s *Server) moveTask(w http.ResponseWriter, r *http.Request) error {
	id, err := pathTaskID(r)
	if err != nil {
		return err
	}
	var req moveTaskRequest
	if err := decode(r, &req); err != nil {
		return err
	}
	// MoveTask clamps the position, so the largest int puts the task at the end of the column.
	pos := math.MaxInt
	if req.Position != nil {
		pos = *req.Position
	}
	if err := s.deps.Service.MoveTask(id, tracker.Status(*req.Status), pos); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Server) deleteTask(w http.ResponseWriter, r *http.Request) error {
	id, err := pathTaskID(r)
	if err != nil {
		return err
	}
	if err := s.deps.Service.DeleteTask(id); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}
