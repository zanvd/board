package httpapi

import (
	"net/http"

	"board/tracker"
)

func (s *Server) listProjects(w http.ResponseWriter, _ *http.Request) error {
	projects, err := s.deps.Service.ListProjects()
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, toProjectSummaries(projects))
	return nil
}

func (s *Server) createProject(w http.ResponseWriter, r *http.Request) error {
	var req createProjectRequest
	if err := decode(r, &req); err != nil {
		return err
	}
	p, err := s.deps.Service.CreateProject(*req.Key, *req.Name)
	if err != nil {
		return err
	}
	w.Header().Set("Location", basePath+"/projects/"+p.Key)
	writeJSON(w, http.StatusCreated, toProjectSummary(tracker.ProjectSummary{Project: p}))
	return nil
}

func (s *Server) getProject(w http.ResponseWriter, r *http.Request) error {
	key, err := pathKey(r)
	if err != nil {
		return err
	}
	sum, err := s.deps.Service.Project(key)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, toProjectSummary(sum))
	return nil
}

func (s *Server) renameProject(w http.ResponseWriter, r *http.Request) error {
	key, err := pathKey(r)
	if err != nil {
		return err
	}
	var req renameProjectRequest
	if err := decode(r, &req); err != nil {
		return err
	}
	if err := s.deps.Service.RenameProject(key, *req.Name); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Server) deleteProject(w http.ResponseWriter, r *http.Request) error {
	key, err := pathKey(r)
	if err != nil {
		return err
	}
	if err := s.deps.Service.DeleteProject(key); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Server) board(w http.ResponseWriter, r *http.Request) error {
	key, err := pathKey(r)
	if err != nil {
		return err
	}
	b, err := s.deps.Service.Board(key)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, toBoard(b))
	return nil
}
