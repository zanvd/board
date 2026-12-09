package httpapi

import (
	"time"

	"board/tracker"
)

// The JSON types, and their mapping from tracker. tracker types carry no struct tags, so the API has its own.
// Every slice is made non-nil, so lists are [] and never null.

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

func toProjectSummaries(in []tracker.ProjectSummary) []projectSummaryJSON {
	out := make([]projectSummaryJSON, 0, len(in))
	for _, s := range in {
		out = append(out, toProjectSummary(s))
	}
	return out
}

type projectRefJSON struct {
	Key  string `json:"key"`
	Name string `json:"name"`
}

type boardJSON struct {
	Project projectRefJSON `json:"project"`
	Columns []columnJSON   `json:"columns"`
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

func toBoard(b tracker.Board) boardJSON {
	out := boardJSON{
		Project: projectRefJSON{Key: b.Project.Key, Name: b.Project.Name},
		Columns: make([]columnJSON, 0, len(b.Columns)),
	}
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

type createProjectRequest struct {
	Key  *string `json:"key"`
	Name *string `json:"name"`
}

func (r createProjectRequest) missing() string {
	switch {
	case r.Key == nil:
		return "key"
	case r.Name == nil:
		return "name"
	}
	return ""
}

type renameProjectRequest struct {
	Name *string `json:"name"`
}

func (r renameProjectRequest) missing() string {
	if r.Name == nil {
		return "name"
	}
	return ""
}
