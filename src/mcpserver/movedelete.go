package mcpserver

import (
	"context"
	"fmt"
	"math"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"board/tracker"
)

type moveTaskInput struct {
	ID       string         `json:"id" jsonschema:"The task ID, <KEY>-<number>, such as BRD-12."`
	Status   tracker.Status `json:"status" jsonschema:"The column to put the task in. Give the task's current status to reorder it within its column."`
	Position *int           `json:"position,omitempty" jsonschema:"The task's final index in the target column: 0 is the top, counted without the task itself, and clamped to the column. Leave it out to put the task at the end of the column."`
}

func (s *Server) addMoveDeleteTools() {
	addConfirmTool(s, &mcp.Tool{
		Name: "move_task",
		Description: "Changes a task's status and priority. Priority means position in the column: 0 is the top. " +
			"position is the task's final index in the target column, counted without the task itself and clamped " +
			"to the column. Without position the task goes to the end of the column. To reorder a task within " +
			"its column, give its current status.",
		Annotations: writes(),
	}, s.moveTask)
	addConfirmTool(s, &mcp.Tool{
		Name: "delete_task",
		Description: "Permanently deletes a task with its comments and links. It can't be undone, so confirm " +
			"with the user first.",
		Annotations: destructive(),
	}, s.deleteTask)
}

func (s *Server) moveTask(_ context.Context, in moveTaskInput) (string, error) {
	// MoveTask clamps the position, so the largest int puts the task at the end of the column.
	pos := math.MaxInt
	if in.Position != nil {
		pos = *in.Position
	}
	if err := s.deps.Service.MoveTask(in.ID, in.Status, pos); err != nil {
		return "", err
	}
	// MoveTask doesn't return where the task landed, and a write isn't read back, so the confirmation must not
	// claim a position that clamping may have changed.
	switch {
	case in.Position == nil:
		return fmt.Sprintf("Moved %s to the end of %s.", in.ID, in.Status), nil
	case pos <= 0:
		return fmt.Sprintf("Moved %s to %s at position 0.", in.ID, in.Status), nil
	}
	return fmt.Sprintf("Moved %s to %s at position %d, or the end of the column if it is shorter.", in.ID, in.Status, pos), nil
}

func (s *Server) deleteTask(_ context.Context, in taskIDInput) (string, error) {
	if err := s.deps.Service.DeleteTask(in.ID); err != nil {
		return "", err
	}
	return fmt.Sprintf("Deleted %s.", in.ID), nil
}
