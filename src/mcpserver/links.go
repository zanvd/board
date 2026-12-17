package mcpserver

import (
	"context"
	"fmt"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"board/tracker"
)

type linkToolInput struct {
	ID     string           `json:"id" jsonschema:"The ID of the task the link reads from, such as BRD-12."`
	Kind   tracker.LinkKind `json:"kind" jsonschema:"The link kind, from the point of view of the task in id."`
	TaskID string           `json:"task_id" jsonschema:"The ID of the other task, such as BRD-13."`
}

func (s *Server) addLinkTools() {
	addConfirmTool(s, &mcp.Tool{
		Name:        "add_link",
		Description: addLinkDescription(),
		Annotations: writes(),
	}, s.addLink)
	addConfirmTool(s, &mcp.Tool{
		Name: "remove_link",
		Description: "Removes a link between two tasks. kind reads from the point of view of the task in id, as in " +
			"add_link, so a link listed by get_task can be passed straight back: id is the task you got, kind is " +
			"the link's kind and task_id is the link's id. Fails with code not_found if there is no such link.",
		Annotations: writes(),
	}, s.removeLink)
}

func addLinkDescription() string {
	var b strings.Builder
	b.WriteString("Links two tasks. The link reads from the point of view of the task in id.\n\nLink kinds, where " +
		"\"this task\" is id and \"the other task\" is task_id:\n")
	for _, k := range tracker.LinkKinds {
		fmt.Fprintf(&b, "- %s: %s\n", k, linkSentences[k])
	}
	b.WriteString("\nBoth tasks must be in the same project. Adding a link that already exists is not an error. " +
		"A parent loop fails with code cycle.\n\nA task has only one parent. Before adding a parent or child " +
		"link, use get_task to check whether the task getting the parent (id for parent, task_id for child) " +
		"already has one, and if it does, confirm with the user before replacing it.")
	return b.String()
}

func (s *Server) addLink(_ context.Context, in linkToolInput) (string, error) {
	if err := checkTaskID(in.ID); err != nil {
		return "", err
	}
	if err := s.deps.Service.AddLink(in.ID, in.Kind, in.TaskID); err != nil {
		return "", err
	}
	return fmt.Sprintf("%s now has a %s link to %s.", in.ID, in.Kind, in.TaskID), nil
}

func (s *Server) removeLink(_ context.Context, in linkToolInput) (string, error) {
	if err := checkTaskID(in.ID); err != nil {
		return "", err
	}
	if err := checkTaskID(in.TaskID); err != nil {
		return "", err
	}
	if err := s.deps.Service.RemoveLink(in.ID, in.Kind, in.TaskID); err != nil {
		return "", err
	}
	return fmt.Sprintf("Removed the %s link from %s to %s.", in.Kind, in.ID, in.TaskID), nil
}
