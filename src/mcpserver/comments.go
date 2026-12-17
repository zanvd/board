package mcpserver

import (
	"context"
	"fmt"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type addCommentInput struct {
	ID     string  `json:"id" jsonschema:"The task ID, <KEY>-<number>, such as BRD-12."`
	Body   string  `json:"body" jsonschema:"The comment's text. It must not be empty."`
	Author *string `json:"author,omitempty" jsonschema:"The author's name, on one line. Leave it out to use the server's default author."`
}

type editCommentInput struct {
	ID        string `json:"id" jsonschema:"The task ID, <KEY>-<number>, such as BRD-12."`
	CommentID int64  `json:"comment_id" jsonschema:"The comment's id, from get_task's comments."`
	Body      string `json:"body" jsonschema:"The new text, replacing the old one. It must not be empty."`
}

type deleteCommentInput struct {
	ID        string `json:"id" jsonschema:"The task ID, <KEY>-<number>, such as BRD-12."`
	CommentID int64  `json:"comment_id" jsonschema:"The comment's id, from get_task's comments."`
}

func (s *Server) addCommentTools() {
	addTool(s, &mcp.Tool{
		Name:        "add_comment",
		Description: "Adds a comment to a task and returns it.",
		Annotations: writes(),
	}, s.addComment)
	addConfirmTool(s, &mcp.Tool{
		Name:        "edit_comment",
		Description: "Replaces the text of a comment on a task. Its author stays the same.",
		Annotations: writes(),
	}, s.editComment)
	addConfirmTool(s, &mcp.Tool{
		Name: "delete_comment",
		Description: "Permanently deletes a comment from a task. It can't be undone, so confirm with the user " +
			"first.",
		Annotations: destructive(),
	}, s.deleteComment)
}

func (s *Server) addComment(_ context.Context, in addCommentInput) (commentJSON, error) {
	if err := checkTaskID(in.ID); err != nil {
		return commentJSON{}, err
	}
	author := s.deps.Author
	if in.Author != nil {
		author = *in.Author
	}
	c, err := s.deps.Service.AddComment(in.ID, author, in.Body)
	if err != nil {
		return commentJSON{}, err
	}
	return toComment(c), nil
}

func (s *Server) editComment(_ context.Context, in editCommentInput) (string, error) {
	if err := checkTaskID(in.ID); err != nil {
		return "", err
	}
	if err := checkCommentID(in.CommentID); err != nil {
		return "", err
	}
	if err := s.deps.Service.EditComment(in.ID, in.CommentID, in.Body); err != nil {
		return "", err
	}
	return fmt.Sprintf("Edited comment %d on %s.", in.CommentID, in.ID), nil
}

func (s *Server) deleteComment(_ context.Context, in deleteCommentInput) (string, error) {
	if err := checkTaskID(in.ID); err != nil {
		return "", err
	}
	if err := checkCommentID(in.CommentID); err != nil {
		return "", err
	}
	if err := s.deps.Service.DeleteComment(in.ID, in.CommentID); err != nil {
		return "", err
	}
	return fmt.Sprintf("Deleted comment %d on %s.", in.CommentID, in.ID), nil
}
