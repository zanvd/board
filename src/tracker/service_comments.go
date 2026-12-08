package tracker

import (
	"fmt"
	"slices"
	"strings"
	"unicode"
)

func trimBody(body string) string {
	return strings.TrimRightFunc(body, unicode.IsSpace)
}

func (s *Service) AddComment(id, author, body string) (Comment, error) {
	var c Comment
	err := s.store.Update(func(tx Tx) error {
		author := strings.TrimSpace(author)
		if err := ValidateAuthor(author); err != nil {
			return err
		}
		body := trimBody(body)
		if err := ValidateCommentBody(body); err != nil {
			return err
		}
		if _, _, err := loadTask(tx, id); err != nil {
			return err
		}
		now := s.timestamp()
		c = Comment{Author: author, CreatedAt: now, UpdatedAt: now, Body: body}
		cid, err := tx.AddComment(id, c)
		if err != nil {
			return err
		}
		c.ID = cid
		return nil
	})
	if err != nil {
		return Comment{}, fmt.Errorf("add comment: %w", err)
	}
	return c, nil
}

func (s *Service) EditComment(id string, commentID int64, body string) error {
	err := s.store.Update(func(tx Tx) error {
		body := trimBody(body)
		if err := ValidateCommentBody(body); err != nil {
			return err
		}
		c, err := findComment(tx, id, commentID)
		if err != nil {
			return err
		}
		if c.Body == body {
			return nil
		}
		c.Body = body
		c.UpdatedAt = s.timestamp()
		return tx.UpdateComment(c)
	})
	if err != nil {
		return fmt.Errorf("edit comment: %w", err)
	}
	return nil
}

func (s *Service) DeleteComment(id string, commentID int64) error {
	err := s.store.Update(func(tx Tx) error {
		if _, err := findComment(tx, id, commentID); err != nil {
			return err
		}
		return tx.DeleteComment(commentID)
	})
	if err != nil {
		return fmt.Errorf("delete comment: %w", err)
	}
	return nil
}

func findComment(tx Tx, id string, commentID int64) (Comment, error) {
	tasks, i, err := loadTask(tx, id)
	if err != nil {
		return Comment{}, err
	}
	j := slices.IndexFunc(tasks[i].Comments, func(c Comment) bool { return c.ID == commentID })
	if j < 0 {
		return Comment{}, fmt.Errorf("comment %d on task %q: %w", commentID, id, ErrNotFound)
	}
	return tasks[i].Comments[j], nil
}
