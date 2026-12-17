package mcpserver

import (
	"context"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"board/tracker"
)

func (s *Server) addTaskTools() {
	addTool(s, &mcp.Tool{
		Name: "get_task",
		Description: "Shows one task in full: its summary, description, status, priority (rank, 0 is the top of " +
			"its column), timestamps, links to other tasks and comments.",
		Annotations: readOnly(),
	}, s.getTask)
	addTool(s, &mcp.Tool{
		Name:        "create_task",
		Description: createTaskDescription(),
		Annotations: writes(),
	}, s.createTask)
	addTool(s, &mcp.Tool{
		Name: "update_task",
		Description: "Changes a task's summary, description or status, and returns the updated task. Only the " +
			"given fields change. base_updated_at is required: copy updated_at exactly from the latest result of " +
			"get_task, create_task or update_task for this task. A status change sends the task to the end of the " +
			"new column; use move_task to choose the position. If the task was changed since base_updated_at, the " +
			"call fails with code conflict and the stored task in error.current: show the user what differs, and " +
			"only if the user says to overwrite, resend with base_updated_at set to current.updated_at.",
		Annotations: writes(),
	}, s.updateTask)
	addConfirmTool(s, &mcp.Tool{
		Name: "delete_task",
		Description: "Permanently deletes a task with its comments and links. It can't be undone, so confirm " +
			"with the user first.",
		Annotations: destructive(),
	}, s.deleteTask)
	addConfirmTool(s, &mcp.Tool{
		Name: "move_task",
		Description: "Changes a task's status and priority. Priority means position in the column: 0 is the top. " +
			"position is the task's final index in the target column, counted without the task itself and clamped " +
			"to the column. Without position the task goes to the end of the column. To reorder a task within " +
			"its column, give its current status. A change of status changes the task's updated_at (a reorder " +
			"within the column doesn't), so call get_task again before update_task, " +
			"and base your changes on what it returns.",
		Annotations: writes(),
	}, s.moveTask)
}

func createTaskDescription() string {
	var b strings.Builder
	b.WriteString("Creates a task at the end of its column and returns it. The task and its links are created " +
		"together or not at all.\n\nLink kinds, where \"this task\" is the new task and \"the other task\" is " +
		"the link's task_id:\n")
	for _, k := range tracker.LinkKinds {
		fmt.Fprintf(&b, "- %s: %s\n", k, linkSentences[k])
	}
	b.WriteString("\nA task has only one parent, so give at most one parent link. Before adding a child link, use " +
		"get_task to check whether the other task (task_id) already has a parent, and if it does, confirm with " +
		"the user before replacing it.")
	return b.String()
}

type createTaskInput struct {
	ProjectKey  string                `json:"project_key" jsonschema:"The key of the project to create the task in, such as BRD."`
	Summary     string                `json:"summary" jsonschema:"The task's title. It must not be empty."`
	Description *string               `json:"description,omitempty" jsonschema:"The task's description."`
	Status      *tracker.Status       `json:"status,omitempty" jsonschema:"The column the task goes in. Defaults to todo."`
	Links       []createTaskLinkInput `json:"links,omitempty" jsonschema:"Links from the new task to existing tasks."`
}

type createTaskLinkInput struct {
	Kind   tracker.LinkKind `json:"kind" jsonschema:"The link kind, from the new task's point of view."`
	TaskID string           `json:"task_id" jsonschema:"The ID of the other task, such as BRD-12."`
}

type updateTaskInput struct {
	ID          string          `json:"id" jsonschema:"The task ID, <KEY>-<number>, such as BRD-12."`
	Summary     *string         `json:"summary,omitempty" jsonschema:"The new title. It must not be empty."`
	Description *string         `json:"description,omitempty" jsonschema:"The new description, replacing the old one."`
	Status      *tracker.Status `json:"status,omitempty" jsonschema:"The column to put the task in."`
	// A string, so that a malformed value reaches the handler and is reported with the JSON error body.
	BaseUpdatedAt string `json:"base_updated_at" jsonschema:"The task's updated_at, copied exactly from the latest result of get_task, create_task or update_task."`
}

type moveTaskInput struct {
	ID       string         `json:"id" jsonschema:"The task ID, <KEY>-<number>, such as BRD-12."`
	Status   tracker.Status `json:"status" jsonschema:"The column to put the task in. Give the task's current status to reorder it within its column."`
	Position *int           `json:"position,omitempty" jsonschema:"The task's final index in the target column: 0 is the top, counted without the task itself, and clamped to the column. Leave it out to put the task at the end of the column."`
}

func (s *Server) getTask(_ context.Context, in taskIDInput) (taskJSON, error) {
	if err := checkTaskID(in.ID); err != nil {
		return taskJSON{}, err
	}
	d, err := s.deps.Service.Task(in.ID)
	if err != nil {
		return taskJSON{}, err
	}
	return toTask(d), nil
}

func (s *Server) createTask(_ context.Context, in createTaskInput) (taskJSON, error) {
	if err := checkKey(in.ProjectKey); err != nil {
		return taskJSON{}, err
	}
	nt := tracker.NewTask{Summary: in.Summary, Status: tracker.StatusTodo}
	if in.Description != nil {
		nt.Description = *in.Description
	}
	if in.Status != nil {
		nt.Status = *in.Status
	}
	for _, l := range in.Links {
		nt.Links = append(nt.Links, tracker.NewLink{Kind: l.Kind, TaskID: l.TaskID})
	}
	d, err := s.deps.Service.CreateTask(in.ProjectKey, nt)
	if err != nil {
		return taskJSON{}, err
	}
	return toTask(d), nil
}

func (s *Server) updateTask(_ context.Context, in updateTaskInput) (taskJSON, error) {
	if err := checkTaskID(in.ID); err != nil {
		return taskJSON{}, err
	}
	base, err := time.Parse(time.RFC3339Nano, in.BaseUpdatedAt)
	if err != nil {
		return taskJSON{}, fmt.Errorf("base_updated_at %q is not an RFC 3339 timestamp: %w", in.BaseUpdatedAt, tracker.ErrInvalid)
	}
	d, err := s.deps.Service.PatchTask(in.ID, tracker.TaskPatch{
		Summary:       in.Summary,
		Description:   in.Description,
		Status:        in.Status,
		BaseUpdatedAt: base,
	})
	if err != nil {
		return taskJSON{}, err
	}
	return toTask(d), nil
}

func (s *Server) moveTask(_ context.Context, in moveTaskInput) (string, error) {
	if err := checkTaskID(in.ID); err != nil {
		return "", err
	}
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
	if err := checkTaskID(in.ID); err != nil {
		return "", err
	}
	if err := s.deps.Service.DeleteTask(in.ID); err != nil {
		return "", err
	}
	return fmt.Sprintf("Deleted %s.", in.ID), nil
}
