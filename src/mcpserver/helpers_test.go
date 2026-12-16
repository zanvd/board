package mcpserver

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"board/tracker"
)

// Helpers for the tool tests: a client session on a server over the in-memory transport, a call, and its
// result, error or confirmation, plus seeding data. A tool test usually goes:
//
//	ts := newTestServer()
//	tasks := ts.seedProject(t, "BRD", tracker.NewTask{Summary: "One"})
//	cs := session(t, ts.Server)
//	got := resultOf[taskJSON](t, call(t, cs, "get_task", map[string]any{"id": tasks[0].Task.ID}))

// session connects a client to srv, running in the background. Both end when the test does.
func session(t *testing.T, srv *Server) *mcp.ClientSession {
	t.Helper()
	r, ct := startInMemory(srv)
	t.Cleanup(r.cancel)
	cs := connectClient(t, ct)
	t.Cleanup(func() { cs.Close() })
	return cs
}

// seedProject creates the project key, named "Project <key>", and in it a task for each of tasks, in order,
// through the server's service: they get the IDs <key>-1, <key>-2, ... and each lands at the end of its
// column. A task without a status is todo; one may link to a task seeded before it. It returns the created
// tasks, and fails the test on any error.
func (ts *testServer) seedProject(t *testing.T, key string, tasks ...tracker.NewTask) []tracker.TaskDetail {
	t.Helper()
	if _, err := ts.deps.Service.CreateProject(key, "Project "+key); err != nil {
		t.Fatalf("seed project %s: %v", key, err)
	}
	out := make([]tracker.TaskDetail, 0, len(tasks))
	for _, nt := range tasks {
		if nt.Status == "" {
			nt.Status = tracker.StatusTodo
		}
		d, err := ts.deps.Service.CreateTask(key, nt)
		if err != nil {
			t.Fatalf("seed task %q in %s: %v", nt.Summary, key, err)
		}
		out = append(out, d)
	}
	return out
}

// call calls the tool name with args, which may be nil, and fails the test on a protocol error.
func call(t *testing.T, cs *mcp.ClientSession, name string, args any) *mcp.CallToolResult {
	t.Helper()
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatalf("call %s: %v", name, err)
	}
	return res
}

// resultOf is the structured result of a successful call, decoded as T. It also checks that the text content
// carries the same JSON, for clients that read only the text.
func resultOf[T any](t *testing.T, res *mcp.CallToolResult) T {
	t.Helper()
	var out T
	if res.IsError {
		t.Fatalf("call failed: %s", textOf(t, res))
	}
	raw, err := json.Marshal(res.StructuredContent)
	if err != nil {
		t.Fatalf("encode structured content: %v", err)
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("decode structured content %s: %v", raw, err)
	}
	var fromText T
	if err := json.Unmarshal([]byte(textOf(t, res)), &fromText); err != nil {
		t.Fatalf("decode text content: %v", err)
	}
	if a, b := mustJSON(t, out), mustJSON(t, fromText); a != b {
		t.Errorf("text content %s differs from structured content %s", b, a)
	}
	return out
}

// errorOf is the error body of a call our handler failed. For a call the SDK rejected before the handler ran,
// use schemaRejectionOf.
func errorOf(t *testing.T, res *mcp.CallToolResult) errorDetail {
	t.Helper()
	if !res.IsError {
		t.Fatalf("call succeeded, want an error: %s", textOf(t, res))
	}
	if res.StructuredContent != nil {
		t.Errorf("failed call has structured content %v", res.StructuredContent)
	}
	var body errorBody
	if err := json.Unmarshal([]byte(textOf(t, res)), &body); err != nil {
		t.Fatalf("decode error body %q: %v (a schema rejection? use schemaRejectionOf)", textOf(t, res), err)
	}
	return body.Error
}

// schemaRejectionOf is the SDK's message for a call whose arguments failed the input schema, so that the
// handler never ran, such as a status that isn't one of the allowed values. That message is the SDK's own
// text, not the JSON error body, so it fails the test if the text is JSON.
func schemaRejectionOf(t *testing.T, res *mcp.CallToolResult) string {
	t.Helper()
	if !res.IsError {
		t.Fatalf("call succeeded, want a schema rejection: %s", textOf(t, res))
	}
	if res.StructuredContent != nil {
		t.Errorf("rejected call has structured content %v", res.StructuredContent)
	}
	text := textOf(t, res)
	if json.Valid([]byte(text)) {
		t.Fatalf("error %s is JSON, so the handler ran; want the SDK's schema rejection", text)
	}
	return text
}

// confirmationOf is the one-line confirmation of a successful call that returns nothing.
func confirmationOf(t *testing.T, res *mcp.CallToolResult) string {
	t.Helper()
	if res.IsError {
		t.Fatalf("call failed: %s", textOf(t, res))
	}
	if res.StructuredContent != nil {
		t.Errorf("confirmation has structured content %v", res.StructuredContent)
	}
	return textOf(t, res)
}

// textOf is the result's only content, which must be text.
func textOf(t *testing.T, res *mcp.CallToolResult) string {
	t.Helper()
	if len(res.Content) != 1 {
		t.Fatalf("result has %d contents, want 1", len(res.Content))
	}
	tc, ok := res.Content[0].(*mcp.TextContent)
	if !ok {
		t.Fatalf("result content is %T, want text", res.Content[0])
	}
	return tc.Text
}

// listedTool is the tool name as the client lists it.
func listedTool(t *testing.T, cs *mcp.ClientSession, name string) *mcp.Tool {
	t.Helper()
	for tl, err := range cs.Tools(context.Background(), nil) {
		if err != nil {
			t.Fatalf("list tools: %v", err)
		}
		if tl.Name == name {
			return tl
		}
	}
	t.Fatalf("no tool %q", name)
	return nil
}

// checkAnnotations checks a listed tool's safety labels against want, which is one of the annotation sets.
func checkAnnotations(t *testing.T, cs *mcp.ClientSession, name string, want *mcp.ToolAnnotations) {
	t.Helper()
	if got, want := mustJSON(t, listedTool(t, cs, name).Annotations), mustJSON(t, want); got != want {
		t.Errorf("%s annotations = %s, want %s", name, got, want)
	}
}

func mustJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("encode %v: %v", v, err)
	}
	return string(b)
}
