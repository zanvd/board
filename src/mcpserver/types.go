package mcpserver

import (
	"time"

	"board/config"
	"board/tracker"
	"board/update"
)

// The tools' result types, and their mapping from tracker and the other packages. tracker types carry no struct
// tags, so the server has its own. Field names match the HTTP API's JSON. Every slice is made non-nil, so lists
// are [] and never null.
//
// A tool's structured result must be a JSON object, so a list is always a field of an object, never the result.

type labelJSON struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

type infoJSON struct {
	Version   string      `json:"version"`
	DBPath    string      `json:"db_path"`
	Statuses  []labelJSON `json:"statuses"`
	LinkKinds []labelJSON `json:"link_kinds"`
}

func toInfo(version, dbPath string) infoJSON {
	out := infoJSON{
		Version:   version,
		DBPath:    dbPath,
		Statuses:  make([]labelJSON, 0, len(tracker.Statuses)),
		LinkKinds: make([]labelJSON, 0, len(tracker.LinkKinds)),
	}
	for _, s := range tracker.Statuses {
		out.Statuses = append(out.Statuses, labelJSON{Value: string(s), Label: s.Label()})
	}
	for _, k := range tracker.LinkKinds {
		out.LinkKinds = append(out.LinkKinds, labelJSON{Value: string(k), Label: k.Label()})
	}
	return out
}

type projectSummaryJSON struct {
	Key    string         `json:"key"`
	Name   string         `json:"name"`
	Counts map[string]int `json:"counts"`
}

func toProjectSummary(s tracker.ProjectSummary) projectSummaryJSON {
	// Every status gets a count, even if the summary has none for it.
	counts := make(map[string]int, len(tracker.Statuses))
	for _, st := range tracker.Statuses {
		counts[string(st)] = s.Counts[st]
	}
	return projectSummaryJSON{Key: s.Project.Key, Name: s.Project.Name, Counts: counts}
}

// projectListJSON is the list of projects, wrapped in an object.
type projectListJSON struct {
	Projects []projectSummaryJSON `json:"projects"`
}

func toProjectList(in []tracker.ProjectSummary) projectListJSON {
	out := projectListJSON{Projects: make([]projectSummaryJSON, 0, len(in))}
	for _, s := range in {
		out.Projects = append(out.Projects, toProjectSummary(s))
	}
	return out
}

type projectJSON struct {
	Key  string `json:"key"`
	Name string `json:"name"`
}

func toProject(p tracker.Project) projectJSON {
	return projectJSON{Key: p.Key, Name: p.Name}
}

type boardJSON struct {
	Project projectJSON  `json:"project"`
	Columns []columnJSON `json:"columns"`
}

type columnJSON struct {
	Status string     `json:"status"`
	Tasks  []cardJSON `json:"tasks"`
}

// cardJSON is a task on the board: no description, links or comments.
type cardJSON struct {
	ID        string    `json:"id"`
	Number    int       `json:"number"`
	Summary   string    `json:"summary"`
	Status    string    `json:"status"`
	Rank      int       `json:"rank"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// toBoard keeps the service's order: the columns in status order, and each column's cards from the top.
func toBoard(b tracker.Board) boardJSON {
	out := boardJSON{Project: toProject(b.Project), Columns: make([]columnJSON, 0, len(b.Columns))}
	for _, c := range b.Columns {
		col := columnJSON{Status: string(c.Status), Tasks: make([]cardJSON, 0, len(c.Tasks))}
		for _, t := range c.Tasks {
			col.Tasks = append(col.Tasks, toCard(t))
		}
		out.Columns = append(out.Columns, col)
	}
	return out
}

func toCard(t tracker.Task) cardJSON {
	return cardJSON{
		ID: t.ID, Number: t.Number, Summary: t.Summary, Status: string(t.Status), Rank: t.Rank,
		CreatedAt: timestamp(t.CreatedAt), UpdatedAt: timestamp(t.UpdatedAt),
	}
}

// timestamp is t in UTC. time.Time encodes as RFC 3339 with nanoseconds, so a stored updated_at round-trips
// exactly as base_updated_at.
func timestamp(t time.Time) time.Time {
	return t.UTC()
}

type linkedTaskJSON struct {
	Kind    string `json:"kind"`
	ID      string `json:"id"`
	Summary string `json:"summary"`
	Status  string `json:"status"`
}

type commentJSON struct {
	ID        int64     `json:"id"`
	Author    string    `json:"author"`
	Body      string    `json:"body"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
	Edited    bool      `json:"edited"`
}

func toComment(c tracker.Comment) commentJSON {
	return commentJSON{
		ID: c.ID, Author: c.Author, Body: c.Body,
		CreatedAt: timestamp(c.CreatedAt), UpdatedAt: timestamp(c.UpdatedAt), Edited: c.Edited(),
	}
}

type taskJSON struct {
	ID          string           `json:"id"`
	ProjectKey  string           `json:"project_key"`
	Number      int              `json:"number"`
	Summary     string           `json:"summary"`
	Description string           `json:"description"`
	Status      string           `json:"status"`
	Rank        int              `json:"rank"`
	CreatedAt   time.Time        `json:"created_at"`
	UpdatedAt   time.Time        `json:"updated_at"`
	Links       []linkedTaskJSON `json:"links"`
	Comments    []commentJSON    `json:"comments"`
}

func toTask(d tracker.TaskDetail) taskJSON {
	t := d.Task
	out := taskJSON{
		ID: t.ID, ProjectKey: t.ProjectKey, Number: t.Number, Summary: t.Summary, Description: t.Description,
		Status: string(t.Status), Rank: t.Rank, CreatedAt: timestamp(t.CreatedAt), UpdatedAt: timestamp(t.UpdatedAt),
		Links:    make([]linkedTaskJSON, 0, len(d.Links)),
		Comments: make([]commentJSON, 0, len(t.Comments)),
	}
	for _, l := range d.Links {
		out.Links = append(
			out.Links,
			linkedTaskJSON{Kind: string(l.Kind), ID: l.ID, Summary: l.Summary, Status: string(l.Status)},
		)
	}
	for _, c := range t.Comments {
		out.Comments = append(out.Comments, toComment(c))
	}
	return out
}

type settingsJSON struct {
	CheckUpdatesOnStartup bool `json:"check_updates_on_startup"`
}

func toSettings(s config.Settings) settingsJSON {
	return settingsJSON{CheckUpdatesOnStartup: s.CheckUpdatesOnStartup}
}

type updateResultJSON struct {
	Current    string `json:"current"`
	Configured bool   `json:"configured"`
	Latest     string `json:"latest"`
	URL        string `json:"url"`
	Newer      bool   `json:"newer"`
}

// toUpdateResult is the result of a check that ran. With no repository configured there is no update.Result,
// and the result is updateResultJSON{Current: current}, with configured false.
func toUpdateResult(current string, r update.Result) updateResultJSON {
	return updateResultJSON{Current: current, Configured: true, Latest: r.Latest, URL: r.URL, Newer: r.Newer}
}
