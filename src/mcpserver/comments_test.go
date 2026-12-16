package mcpserver

import (
	"testing"
	"time"

	"board/tracker"
)

func commentStored(t *testing.T, ts *testServer, id string) []tracker.Comment {
	t.Helper()
	d, err := ts.deps.Service.Task(id)
	if err != nil {
		t.Fatal(err)
	}
	return d.Task.Comments
}

func commentSeed(t *testing.T, ts *testServer) int64 {
	t.Helper()
	ts.seedProject(t, "BRD", tracker.NewTask{Summary: "One"}, tracker.NewTask{Summary: "Two"})
	c, err := ts.deps.Service.AddComment("BRD-1", "alice", "First")
	if err != nil {
		t.Fatal(err)
	}
	return c.ID
}

func TestAddCommentAuthor(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		args map[string]any
		want string
	}{
		"left out": {map[string]any{"id": "BRD-1", "body": "Hello"}, "robot"},
		"null":     {map[string]any{"id": "BRD-1", "body": "Hello", "author": nil}, "robot"},
		"per call": {map[string]any{"id": "BRD-1", "body": "Hello", "author": "bob"}, "bob"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			ts := newTestServer(func(d *Deps) { d.Author = "robot" })
			ts.seedProject(t, "BRD", tracker.NewTask{Summary: "One"})
			cs := session(t, ts.Server)

			got := resultOf[commentJSON](t, call(t, cs, "add_comment", tc.args))
			if got.Author != tc.want || got.Body != "Hello" || got.Edited || !got.CreatedAt.Equal(testClockStart) {
				t.Errorf("add_comment = %+v, want %s's Hello, unedited, created at %v", got, tc.want, testClockStart)
			}
			stored := commentStored(t, ts, "BRD-1")
			if len(stored) != 1 || mustJSON(t, toComment(stored[0])) != mustJSON(t, got) {
				t.Errorf("stored %+v, returned %+v", stored, got)
			}
		})
	}
}

func TestAddCommentFailures(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		args map[string]any
		code string
	}{
		"empty author":      {map[string]any{"id": "BRD-1", "body": "Hello", "author": ""}, "invalid"},
		"author line break": {map[string]any{"id": "BRD-1", "body": "Hello", "author": "bob\nalice"}, "invalid"},
		"empty body":        {map[string]any{"id": "BRD-1", "body": ""}, "invalid"},
		"unknown task":      {map[string]any{"id": "BRD-9", "body": "Hello"}, "not_found"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			ts := newTestServer()
			ts.seedProject(t, "BRD", tracker.NewTask{Summary: "One"})
			cs := session(t, ts.Server)

			if got := errorOf(t, call(t, cs, "add_comment", tc.args)); got.Code != tc.code {
				t.Errorf("error = %+v, want %s", got, tc.code)
			}
			if stored := commentStored(t, ts, "BRD-1"); len(stored) != 0 {
				t.Errorf("stored %+v after a failed call", stored)
			}
		})
	}
}

func TestEditComment(t *testing.T) {
	t.Parallel()
	ts := newTestServer()
	cid := commentSeed(t, ts)
	cs := session(t, ts.Server)
	ts.clock.Advance(time.Hour)

	got := confirmationOf(t, call(t, cs, "edit_comment",
		map[string]any{"id": "BRD-1", "comment_id": cid, "body": "Second"}))
	if got != "Edited comment 1 on BRD-1." {
		t.Errorf("confirmation = %q", got)
	}
	stored := commentStored(t, ts, "BRD-1")
	if len(stored) != 1 || stored[0].Body != "Second" || stored[0].Author != "alice" || !stored[0].Edited() {
		t.Errorf("stored %+v, want alice's edited Second", stored)
	}
}

func TestDeleteComment(t *testing.T) {
	t.Parallel()
	ts := newTestServer()
	cid := commentSeed(t, ts)
	cs := session(t, ts.Server)

	got := confirmationOf(t, call(t, cs, "delete_comment", map[string]any{"id": "BRD-1", "comment_id": cid}))
	if got != "Deleted comment 1 on BRD-1." {
		t.Errorf("confirmation = %q", got)
	}
	if stored := commentStored(t, ts, "BRD-1"); len(stored) != 0 {
		t.Errorf("stored %+v after delete", stored)
	}
}

func TestEditAndDeleteCommentNotFound(t *testing.T) {
	t.Parallel()
	ts := newTestServer()
	cid := commentSeed(t, ts)
	cs := session(t, ts.Server)

	for name, args := range map[string]map[string]any{
		"unknown comment":         {"id": "BRD-1", "comment_id": cid + 1},
		"another task's comment":  {"id": "BRD-2", "comment_id": cid},
		"comment on unknown task": {"id": "BRD-9", "comment_id": cid},
	} {
		if got := errorOf(t, call(t, cs, "delete_comment", args)); got.Code != "not_found" {
			t.Errorf("delete_comment, %s: error = %+v, want not_found", name, got)
		}
		args["body"] = "Changed"
		if got := errorOf(t, call(t, cs, "edit_comment", args)); got.Code != "not_found" {
			t.Errorf("edit_comment, %s: error = %+v, want not_found", name, got)
		}
	}
	if stored := commentStored(t, ts, "BRD-1"); len(stored) != 1 || stored[0].Body != "First" {
		t.Errorf("stored %+v, want the seeded comment untouched", stored)
	}
}

func TestCommentToolAnnotations(t *testing.T) {
	t.Parallel()
	cs := session(t, newTestServer().Server)
	checkAnnotations(t, cs, "add_comment", writes())
	checkAnnotations(t, cs, "edit_comment", writes())
	checkAnnotations(t, cs, "delete_comment", destructive())
}
