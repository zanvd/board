package httpapi

import "net/http"

func (s *Server) addComment(w http.ResponseWriter, r *http.Request) error {
	id, err := pathTaskID(r)
	if err != nil {
		return err
	}
	var req addCommentRequest
	if err := decode(r, &req); err != nil {
		return err
	}
	author := s.deps.Author
	if req.Author != nil {
		author = *req.Author
	}
	c, err := s.deps.Service.AddComment(id, author, *req.Body)
	if err != nil {
		return err
	}
	// A comment has no URL of its own, so there is no Location.
	writeJSON(w, http.StatusCreated, toComment(c))
	return nil
}

func (s *Server) editComment(w http.ResponseWriter, r *http.Request) error {
	id, err := pathTaskID(r)
	if err != nil {
		return err
	}
	cid, err := pathCommentID(r)
	if err != nil {
		return err
	}
	var req editCommentRequest
	if err := decode(r, &req); err != nil {
		return err
	}
	if err := s.deps.Service.EditComment(id, cid, *req.Body); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Server) deleteComment(w http.ResponseWriter, r *http.Request) error {
	id, err := pathTaskID(r)
	if err != nil {
		return err
	}
	cid, err := pathCommentID(r)
	if err != nil {
		return err
	}
	if err := s.deps.Service.DeleteComment(id, cid); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}
