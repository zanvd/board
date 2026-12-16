package mcpserver

import (
	"fmt"
	"testing"
	"time"

	"board/config"
	"board/tracker"
	"board/update"
)

var (
	typesTestZone = time.FixedZone("CET", 3600)
	typesTestTime = time.Date(2026, 3, 4, 6, 6, 7, 123456789, typesTestZone) // 05:06:07.123456789 UTC
)

func TestToTask(t *testing.T) {
	t.Parallel()
	d := tracker.TaskDetail{
		Task: tracker.Task{
			ID: "BRD-3", ProjectKey: "BRD", Number: 3, Summary: "Sum", Description: "Desc",
			Status: tracker.StatusInProgress, Rank: 1, CreatedAt: typesTestTime, UpdatedAt: typesTestTime.Add(time.Second),
			Comments: []tracker.Comment{
				{ID: 1, Author: "ann", Body: "first", CreatedAt: typesTestTime, UpdatedAt: typesTestTime},
				// The same instant in another zone is no edit.
				{ID: 2, Author: "bob", Body: "second", CreatedAt: typesTestTime, UpdatedAt: typesTestTime.UTC()},
				{ID: 3, Author: "cat", Body: "third", CreatedAt: typesTestTime, UpdatedAt: typesTestTime.Add(time.Nanosecond)},
			},
		},
		Links: []tracker.LinkedTask{{Kind: tracker.LinkBlockedBy, ID: "BRD-1", Summary: "One", Status: tracker.StatusDone}},
	}
	want := `{"id":"BRD-3","project_key":"BRD","number":3,"summary":"Sum","description":"Desc","status":"in_progress",` +
		`"rank":1,"created_at":"2026-03-04T05:06:07.123456789Z","updated_at":"2026-03-04T05:06:08.123456789Z",` +
		`"links":[{"kind":"blocked_by","id":"BRD-1","summary":"One","status":"done"}],"comments":[` +
		`{"id":1,"author":"ann","body":"first","created_at":"2026-03-04T05:06:07.123456789Z","updated_at":"2026-03-04T05:06:07.123456789Z","edited":false},` +
		`{"id":2,"author":"bob","body":"second","created_at":"2026-03-04T05:06:07.123456789Z","updated_at":"2026-03-04T05:06:07.123456789Z","edited":false},` +
		`{"id":3,"author":"cat","body":"third","created_at":"2026-03-04T05:06:07.123456789Z","updated_at":"2026-03-04T05:06:07.12345679Z","edited":true}]}`
	if got := mustJSON(t, toTask(d)); got != want {
		t.Errorf("task =\n%s\nwant\n%s", got, want)
	}
}

func TestToTaskWithoutLinksOrComments(t *testing.T) {
	t.Parallel()
	got := toTask(tracker.TaskDetail{Task: tracker.Task{ID: "BRD-1", CreatedAt: typesTestTime, UpdatedAt: typesTestTime}})
	if got.Links == nil || got.Comments == nil {
		t.Errorf("links, comments = %v, %v; want empty lists", got.Links, got.Comments)
	}
	want := `{"id":"BRD-1","project_key":"","number":0,"summary":"","description":"","status":"","rank":0,` +
		`"created_at":"2026-03-04T05:06:07.123456789Z","updated_at":"2026-03-04T05:06:07.123456789Z","links":[],"comments":[]}`
	if got := mustJSON(t, got); got != want {
		t.Errorf("task = %s, want %s", got, want)
	}
}

func TestToBoard(t *testing.T) {
	t.Parallel()
	b := tracker.Board{Project: tracker.Project{Key: "BRD", Name: "Board", NextTaskNumber: 3}}
	for _, s := range tracker.Statuses {
		b.Columns = append(b.Columns, tracker.Column{Status: s})
	}
	b.Columns[1].Tasks = []tracker.Task{
		{ID: "BRD-2", Number: 2, Summary: "Top", Status: tracker.StatusInProgress, Description: "not on a card", CreatedAt: typesTestTime, UpdatedAt: typesTestTime},
		{ID: "BRD-1", Number: 1, Summary: "Next", Status: tracker.StatusInProgress, Rank: 1, CreatedAt: typesTestTime, UpdatedAt: typesTestTime},
	}
	card := func(id string, n int, summary string, rank int) string {
		return fmt.Sprintf(`{"id":%q,"number":%d,"summary":%q,"status":"in_progress","rank":%d,`+
			`"created_at":"2026-03-04T05:06:07.123456789Z","updated_at":"2026-03-04T05:06:07.123456789Z"}`, id, n, summary, rank)
	}
	want := `{"project":{"key":"BRD","name":"Board"},"columns":[{"status":"todo","tasks":[]},` +
		`{"status":"in_progress","tasks":[` + card("BRD-2", 2, "Top", 0) + `,` + card("BRD-1", 1, "Next", 1) + `]},` +
		`{"status":"in_review","tasks":[]},{"status":"done","tasks":[]}]}`
	if got := mustJSON(t, toBoard(b)); got != want {
		t.Errorf("board =\n%s\nwant\n%s", got, want)
	}

	if got := mustJSON(t, toBoard(tracker.Board{})); got != `{"project":{"key":"","name":""},"columns":[]}` {
		t.Errorf("empty board = %s, want no columns as []", got)
	}
}

func TestToProjectList(t *testing.T) {
	t.Parallel()
	if got := mustJSON(t, toProjectList(nil)); got != `{"projects":[]}` {
		t.Errorf("no projects = %s, want []", got)
	}
	got := mustJSON(t, toProjectList([]tracker.ProjectSummary{
		{Project: tracker.Project{Key: "AB", Name: "Empty"}},
		{Project: tracker.Project{Key: "BRD", Name: "Board"}, Counts: map[tracker.Status]int{tracker.StatusTodo: 2, tracker.StatusDone: 1}},
	}))
	want := `{"projects":[` +
		`{"key":"AB","name":"Empty","counts":{"done":0,"in_progress":0,"in_review":0,"todo":0}},` +
		`{"key":"BRD","name":"Board","counts":{"done":1,"in_progress":0,"in_review":0,"todo":2}}]}`
	if got != want {
		t.Errorf("projects =\n%s\nwant\n%s", got, want)
	}
}

func TestToProjectSummaryCountsEveryStatus(t *testing.T) {
	t.Parallel()
	got := toProjectSummary(tracker.ProjectSummary{Project: tracker.Project{Key: "BRD"}})
	if len(got.Counts) != len(tracker.Statuses) {
		t.Errorf("counts = %v, want one for each of %v", got.Counts, tracker.Statuses)
	}
	for _, s := range tracker.Statuses {
		if n, ok := got.Counts[string(s)]; !ok || n != 0 {
			t.Errorf("count of %s = %d, %v; want 0, true", s, n, ok)
		}
	}
}

func TestToProject(t *testing.T) {
	t.Parallel()
	if got := mustJSON(t, toProject(tracker.Project{Key: "BRD", Name: "Board", NextTaskNumber: 7})); got != `{"key":"BRD","name":"Board"}` {
		t.Errorf("project = %s", got)
	}
}

func TestToInfo(t *testing.T) {
	t.Parallel()
	got := mustJSON(t, toInfo("v1.2.3", "/data/board.db"))
	want := `{"version":"v1.2.3","db_path":"/data/board.db","statuses":[` +
		`{"value":"todo","label":"To Do"},{"value":"in_progress","label":"In Progress"},` +
		`{"value":"in_review","label":"In Review"},{"value":"done","label":"Done"}],"link_kinds":[`
	for i, k := range tracker.LinkKinds {
		if i > 0 {
			want += ","
		}
		want += `{"value":"` + string(k) + `","label":"` + k.Label() + `"}`
	}
	want += `]}`
	if got != want {
		t.Errorf("info =\n%s\nwant\n%s", got, want)
	}
}

func TestToSettingsAndUpdateResult(t *testing.T) {
	t.Parallel()
	if got := mustJSON(t, toSettings(config.Settings{CheckUpdatesOnStartup: true})); got != `{"check_updates_on_startup":true}` {
		t.Errorf("settings = %s", got)
	}
	got := mustJSON(t, toUpdateResult("v1.0.0", update.Result{Latest: "v1.1.0", URL: "https://example.com/r", Newer: true}))
	if want := `{"current":"v1.0.0","configured":true,"latest":"v1.1.0","url":"https://example.com/r","newer":true}`; got != want {
		t.Errorf("update result = %s, want %s", got, want)
	}
}
