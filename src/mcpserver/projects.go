package mcpserver

import (
	"context"
	"fmt"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type projectKeyInput struct {
	Key string `json:"key" jsonschema:"The project key, such as BRD."`
}

type createProjectInput struct {
	Key  string `json:"key" jsonschema:"2-10 characters: A-Z first, then A-Z or 0-9, such as BRD. It can't be changed later."`
	Name string `json:"name" jsonschema:"The project name. It must not be empty."`
}

type renameProjectInput struct {
	Key  string `json:"key" jsonschema:"The project key, such as BRD."`
	Name string `json:"name" jsonschema:"The new project name. It must not be empty."`
}

func (s *Server) addProjectTools() {
	addTool(s, &mcp.Tool{
		Name:        "list_projects",
		Description: "Lists every project, each with its key, name and number of tasks per status.",
		Annotations: readOnly(),
	}, s.listProjects)
	addTool(s, &mcp.Tool{
		Name:        "get_project",
		Description: "Shows one project: its key, name and number of tasks per status.",
		Annotations: readOnly(),
	}, s.getProject)
	addTool(s, &mcp.Tool{
		Name: "create_project",
		Description: "Creates a project. The key is 2-10 characters: A-Z first, then A-Z or 0-9, such as BRD. " +
			"It starts every task ID in the project, and can't be changed later.",
		Annotations: writes(),
	}, s.createProject)
	addConfirmTool(s, &mcp.Tool{
		Name:        "rename_project",
		Description: "Changes a project's name. Its key and task IDs stay the same.",
		Annotations: writes(),
	}, s.renameProject)
	addConfirmTool(s, &mcp.Tool{
		Name: "delete_project",
		Description: "Permanently deletes a project with all its tasks, comments and links. It can't be undone, " +
			"so confirm with the user first.",
		Annotations: destructive(),
	}, s.deleteProject)
	addTool(s, &mcp.Tool{
		Name: "get_board",
		Description: "Shows a project's board: the project and its four columns in status order, each with its " +
			"cards from the top (position 0, the highest priority) to the bottom. Cards have no description, " +
			"links or comments.",
		Annotations: readOnly(),
	}, s.getBoard)
}

func (s *Server) listProjects(context.Context, struct{}) (projectListJSON, error) {
	projects, err := s.deps.Service.ListProjects()
	if err != nil {
		return projectListJSON{}, err
	}
	return toProjectList(projects), nil
}

func (s *Server) getProject(_ context.Context, in projectKeyInput) (projectSummaryJSON, error) {
	if err := checkKey(in.Key); err != nil {
		return projectSummaryJSON{}, err
	}
	sum, err := s.deps.Service.Project(in.Key)
	if err != nil {
		return projectSummaryJSON{}, err
	}
	return toProjectSummary(sum), nil
}

func (s *Server) createProject(_ context.Context, in createProjectInput) (projectJSON, error) {
	p, err := s.deps.Service.CreateProject(in.Key, in.Name)
	if err != nil {
		return projectJSON{}, err
	}
	return toProject(p), nil
}

func (s *Server) renameProject(_ context.Context, in renameProjectInput) (string, error) {
	if err := checkKey(in.Key); err != nil {
		return "", err
	}
	if err := s.deps.Service.RenameProject(in.Key, in.Name); err != nil {
		return "", err
	}
	// The new name is left out: the service trims it and returns nothing, so the input may not be what's stored.
	return fmt.Sprintf("Renamed project %s.", in.Key), nil
}

func (s *Server) deleteProject(_ context.Context, in projectKeyInput) (string, error) {
	if err := checkKey(in.Key); err != nil {
		return "", err
	}
	if err := s.deps.Service.DeleteProject(in.Key); err != nil {
		return "", err
	}
	return fmt.Sprintf("Deleted project %s with all its tasks, comments and links.", in.Key), nil
}

func (s *Server) getBoard(_ context.Context, in projectKeyInput) (boardJSON, error) {
	if err := checkKey(in.Key); err != nil {
		return boardJSON{}, err
	}
	b, err := s.deps.Service.Board(in.Key)
	if err != nil {
		return boardJSON{}, err
	}
	return toBoard(b), nil
}
