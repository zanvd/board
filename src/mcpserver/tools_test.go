package mcpserver

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"board/tracker"
	"board/update"
)

func TestAnnotationSets(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		got  *mcp.ToolAnnotations
		want string
	}{
		{"read-only", readOnly(), `{"openWorldHint":false,"readOnlyHint":true}`},
		// destructiveHint false is sent, not left out: left out, it means true.
		{"writes", writes(), `{"destructiveHint":false,"openWorldHint":false}`},
		{"destructive", destructive(), `{"destructiveHint":true,"openWorldHint":false}`},
	}
	for _, tt := range tests {
		if got := mustJSON(t, tt.got); got != tt.want {
			t.Errorf("%s = %s, want %s", tt.name, got, tt.want)
		}
	}
}

func TestAnnotationSetsAreNewEachCall(t *testing.T) {
	t.Parallel()
	for name, set := range map[string]func() *mcp.ToolAnnotations{"read-only": readOnly, "writes": writes, "destructive": destructive} {
		a := set()
		*a.OpenWorldHint = true
		if *set().OpenWorldHint {
			t.Errorf("%s: changing one tool's openWorldHint changed the next tool's", name)
		}
	}
}

type schemaTestInput struct {
	Status   tracker.Status     `json:"status" jsonschema:"the status"`
	Optional *tracker.Status    `json:"optional,omitempty"`
	Kinds    []tracker.LinkKind `json:"kinds,omitempty"`
	Links    []struct {
		Kind     tracker.LinkKind  `json:"kind" jsonschema:"the link kind"`
		Optional *tracker.LinkKind `json:"optional,omitempty"`
		TaskID   string            `json:"task_id"`
	} `json:"links,omitempty"`
}

func TestInputSchemaListsStatusesAndLinkKinds(t *testing.T) {
	t.Parallel()
	var got struct {
		Properties map[string]struct {
			Description string         `json:"description"`
			Enum        []any          `json:"enum"`
			Items       map[string]any `json:"items"`
		} `json:"properties"`
		Required []string `json:"required"`
	}
	if err := json.Unmarshal([]byte(mustJSON(t, inputSchema[schemaTestInput]())), &got); err != nil {
		t.Fatal(err)
	}
	var statuses, kinds []any
	for _, s := range tracker.Statuses {
		statuses = append(statuses, string(s))
	}
	for _, k := range tracker.LinkKinds {
		kinds = append(kinds, string(k))
	}

	// An optional field also takes null, which means the same as leaving it out.
	if p := got.Properties["status"]; !slices.Equal(p.Enum, statuses) {
		t.Errorf("status enum = %v, want %v", p.Enum, statuses)
	}
	if p, want := got.Properties["optional"], append(slices.Clip(statuses), nil); !slices.Equal(p.Enum, want) {
		t.Errorf("optional enum = %v, want %v", p.Enum, want)
	}
	if d := got.Properties["status"].Description; d != "the status" {
		t.Errorf("status description = %q, want the field's jsonschema tag", d)
	}
	if !slices.Equal(got.Required, []string{"status"}) {
		t.Errorf("required = %v, want [status]", got.Required)
	}

	var items struct {
		Enum []any `json:"enum"`
	}
	if err := json.Unmarshal([]byte(mustJSON(t, got.Properties["kinds"].Items)), &items); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(items.Enum, kinds) {
		t.Errorf("kinds items enum = %v, want %v", items.Enum, kinds)
	}

	var link struct {
		Properties map[string]struct {
			Description string `json:"description"`
			Enum        []any  `json:"enum"`
		} `json:"properties"`
	}
	if err := json.Unmarshal([]byte(mustJSON(t, got.Properties["links"].Items)), &link); err != nil {
		t.Fatal(err)
	}
	if k := link.Properties["kind"]; !slices.Equal(k.Enum, kinds) || k.Description != "the link kind" {
		t.Errorf("links kind = %v %q, want %v and its description", k.Enum, k.Description, kinds)
	}
	if k, want := link.Properties["optional"], append(slices.Clip(kinds), nil); !slices.Equal(k.Enum, want) {
		t.Errorf("links optional = %v, want %v", k.Enum, want)
	}
}

func TestTaskIDInputSchema(t *testing.T) {
	t.Parallel()
	got := mustJSON(t, inputSchema[taskIDInput]())
	want := `{"type":"object","properties":{"id":{"type":"string",` +
		`"description":"The task ID, \u003cKEY\u003e-\u003cnumber\u003e, such as BRD-12."}},"required":["id"],"additionalProperties":false}`
	if got != want {
		t.Errorf("task ID input schema = %s, want %s", got, want)
	}
}

func TestAddToolWithAnUnsetSafetyLabelPanics(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		a    *mcp.ToolAnnotations
	}{
		{"no annotations", nil},
		{"read-only without openWorldHint", &mcp.ToolAnnotations{ReadOnlyHint: true}},
		{"write without destructiveHint", &mcp.ToolAnnotations{OpenWorldHint: new(false)}},
		{"write without openWorldHint", &mcp.ToolAnnotations{DestructiveHint: new(false)}},
		{"delete without openWorldHint", &mcp.ToolAnnotations{DestructiveHint: new(true)}},
	}
	for _, tt := range tests {
		for _, add := range []struct {
			name string
			add  func(*Server, *mcp.Tool)
		}{
			{"addTool", func(s *Server, tl *mcp.Tool) {
				addTool(s, tl, func(context.Context, struct{}) (infoJSON, error) { return infoJSON{}, nil })
			}},
			{"addConfirmTool", func(s *Server, tl *mcp.Tool) {
				addConfirmTool(s, tl, func(context.Context, struct{}) (string, error) { return "", nil })
			}},
		} {
			func() {
				defer func() {
					if recover() == nil {
						t.Errorf("%s: a tool with %s was registered", add.name, tt.name)
					}
				}()
				add.add(newTestServer().Server, &mcp.Tool{Name: "bare", Annotations: tt.a})
			}()
		}
	}
}

func TestSafetyLabelsSetExplicitlyAreAccepted(t *testing.T) {
	t.Parallel()
	openWorld := readOnly()
	*openWorld.OpenWorldHint = true
	for name, a := range map[string]*mcp.ToolAnnotations{
		"read-only": readOnly(), "writes": writes(), "destructive": destructive(), "open-world read-only": openWorld,
	} {
		if err := checkSafetyLabels(a); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// toolsServer is a server with test-only tools on the helpers: echo answers with its status, optional with its
// optional status and link kind, or none, and fail and confirm fail with err when it isn't nil.
func toolsServer(err error) *Server {
	srv := newTestServer().Server
	type statusInput struct {
		Status tracker.Status `json:"status"`
	}
	addTool(srv, &mcp.Tool{Name: "echo", Annotations: readOnly()},
		func(_ context.Context, in statusInput) (labelJSON, error) {
			return labelJSON{Value: string(in.Status), Label: in.Status.Label()}, nil
		})
	addTool(srv, &mcp.Tool{Name: "fail", Annotations: writes()},
		func(context.Context, struct{}) (taskJSON, error) { return taskJSON{}, err })
	type optionalInput struct {
		Status *tracker.Status `json:"status,omitempty"`
		Link   *struct {
			Kind *tracker.LinkKind `json:"kind,omitempty"`
		} `json:"link,omitempty"`
	}
	addTool(srv, &mcp.Tool{Name: "optional", Annotations: readOnly()},
		func(_ context.Context, in optionalInput) (labelJSON, error) {
			out := labelJSON{Value: "none", Label: "none"}
			if in.Status != nil {
				out.Value = string(*in.Status)
			}
			if in.Link != nil && in.Link.Kind != nil {
				out.Label = string(*in.Link.Kind)
			}
			return out, nil
		})
	addConfirmTool(srv, &mcp.Tool{Name: "confirm", Annotations: destructive()},
		func(_ context.Context, in statusInput) (string, error) {
			if err != nil {
				return "", err
			}
			return fmt.Sprintf("Moved BRD-3 to %s at position 0.", in.Status), nil
		})
	return srv
}

func TestAddToolResult(t *testing.T) {
	t.Parallel()
	cs := session(t, toolsServer(nil))
	got := resultOf[labelJSON](t, call(t, cs, "echo", map[string]any{"status": "in_review"}))
	if got != (labelJSON{Value: "in_review", Label: "In Review"}) {
		t.Errorf("echo = %+v", got)
	}
	checkAnnotations(t, cs, "echo", readOnly())
	checkAnnotations(t, cs, "fail", writes())
	checkAnnotations(t, cs, "confirm", destructive())
}

func TestStatusOutsideTheSchemaIsRejected(t *testing.T) {
	t.Parallel()
	cs := session(t, toolsServer(nil))
	schemaRejectionOf(t, call(t, cs, "echo", map[string]any{"status": "doing"}))
	// A status that isn't optional takes no null.
	schemaRejectionOf(t, call(t, cs, "echo", map[string]any{"status": nil}))
	// The listed schema names the allowed values.
	schema := mustJSON(t, listedTool(t, cs, "echo").InputSchema)
	if !strings.Contains(schema, `"enum":["todo","in_progress","in_review","done"]`) {
		t.Errorf("echo input schema %s doesn't list the statuses", schema)
	}
}

func TestAddConfirmToolResult(t *testing.T) {
	t.Parallel()
	cs := session(t, toolsServer(nil))
	got := confirmationOf(t, call(t, cs, "confirm", map[string]any{"status": "done"}))
	if got != "Moved BRD-3 to done at position 0." {
		t.Errorf("confirmation = %q", got)
	}
	if out := listedTool(t, cs, "confirm").OutputSchema; out != nil {
		t.Errorf("confirm tool has an output schema %v", out)
	}
}

func TestFailedCallsAnswerWithTheErrorBody(t *testing.T) {
	t.Parallel()
	err := fmt.Errorf("task %q: %w", "BRD-9", tracker.ErrNotFound)
	cs := session(t, toolsServer(err))
	args := map[string]any{"fail": nil, "confirm": map[string]any{"status": "done"}}
	for name, args := range args {
		got := errorOf(t, call(t, cs, name, args))
		if got.Code != "not_found" || got.Message != err.Error() || got.Current != nil {
			t.Errorf("%s error = %+v, want not_found, %q", name, got, err.Error())
		}
	}
}

func TestFailedCallOnAConflictCarriesTheStoredTask(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 1, 2, 3, 4, 5, 6, time.UTC)
	stored := tracker.TaskDetail{Task: tracker.Task{ID: "BRD-3", ProjectKey: "BRD", Number: 3, Summary: "Stored", Status: tracker.StatusTodo, CreatedAt: at, UpdatedAt: at}}
	cs := session(t, toolsServer(fmt.Errorf("update: %w", &tracker.ConflictError{Current: stored})))
	res := call(t, cs, "fail", nil)
	got := errorOf(t, res)
	if got.Code != "conflict" || got.Current == nil {
		t.Fatalf("error = %+v, want conflict with current", got)
	}
	if mustJSON(t, *got.Current) != mustJSON(t, toTask(stored)) {
		t.Errorf("current = %s, want %s", mustJSON(t, *got.Current), mustJSON(t, toTask(stored)))
	}
	if !strings.Contains(textOf(t, res), `"links":[],"comments":[]`) {
		t.Errorf("current's empty lists aren't []: %s", textOf(t, res))
	}
}

func TestOptionalStatusOrLinkKindTakesNull(t *testing.T) {
	t.Parallel()
	cs := session(t, toolsServer(nil))
	tests := []struct {
		args any
		want labelJSON
	}{
		{nil, labelJSON{Value: "none", Label: "none"}},
		{map[string]any{"status": nil}, labelJSON{Value: "none", Label: "none"}},
		{map[string]any{"status": "done"}, labelJSON{Value: "done", Label: "none"}},
		{map[string]any{"link": nil}, labelJSON{Value: "none", Label: "none"}},
		{map[string]any{"link": map[string]any{"kind": nil}}, labelJSON{Value: "none", Label: "none"}},
		{map[string]any{"link": map[string]any{"kind": "blocks"}}, labelJSON{Value: "none", Label: "blocks"}},
	}
	for _, tt := range tests {
		if got := resultOf[labelJSON](t, call(t, cs, "optional", tt.args)); got != tt.want {
			t.Errorf("optional %v = %+v, want %+v", tt.args, got, tt.want)
		}
	}
	for _, args := range []map[string]any{
		{"status": "x"},
		{"link": map[string]any{"kind": "x"}},
	} {
		msg := schemaRejectionOf(t, call(t, cs, "optional", args))
		if !strings.Contains(msg, "enum") || strings.Contains(msg, "invalid reflect.Value") {
			t.Errorf("optional %v rejected with %q, want an enum message", args, msg)
		}
	}
}

func TestTestServerFixtures(t *testing.T) {
	t.Parallel()
	ts := newTestServer(func(d *Deps) { d.Author = "bot" })
	if ts.deps.Author != "bot" {
		t.Errorf("author = %q, want the edit's", ts.deps.Author)
	}
	got := ts.seedProject(t, "BRD", tracker.NewTask{Summary: "One"}, tracker.NewTask{Summary: "Two", Status: tracker.StatusDone})
	if len(got) != 2 || got[0].Task.ID != "BRD-1" || got[0].Task.Status != tracker.StatusTodo || got[1].Task.ID != "BRD-2" || got[1].Task.Status != tracker.StatusDone {
		t.Fatalf("seeded %+v, want BRD-1 in todo and BRD-2 in done", got)
	}
	if !got[0].Task.UpdatedAt.Equal(testClockStart) {
		t.Errorf("updated at %v, want %v", got[0].Task.UpdatedAt, testClockStart)
	}
	ts.clock.Advance(time.Second)
	later := ts.seedProject(t, "AB", tracker.NewTask{Summary: "Later"})
	if !later[0].Task.UpdatedAt.Equal(testClockStart.Add(time.Second)) {
		t.Errorf("updated at %v after the clock moved on, want a second later", later[0].Task.UpdatedAt)
	}

	failure := errors.New("rate limited")
	ts.checker.answer(update.Result{Latest: "v9.0.0", Newer: true}, failure)
	if res, err := ts.deps.Checker.Check(t.Context()); res.Latest != "v9.0.0" || err != failure {
		t.Errorf("check = %+v, %v; want what answer set", res, err)
	}
}
