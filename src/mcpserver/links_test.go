package mcpserver

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"board/tracker"
)

func linkToolArgs(id string, kind tracker.LinkKind, other string) map[string]any {
	return map[string]any{"id": id, "kind": string(kind), "task_id": other}
}

// linkToolLinks returns a list of "<kind> <task_id>" links for task with id.
func linkToolLinks(t *testing.T, ts *testServer, id string) []string {
	t.Helper()
	d, err := ts.deps.Service.Task(id)
	if err != nil {
		t.Fatalf("load %s: %v", id, err)
	}
	var out []string
	for _, l := range d.Links {
		out = append(out, string(l.Kind)+" "+l.ID)
	}
	return out
}

func linkToolSeed(t *testing.T) *testServer {
	t.Helper()
	ts := newTestServer()
	ts.seedProject(
		t,
		"BRD",
		tracker.NewTask{Summary: "One"},
		tracker.NewTask{Summary: "Two"},
		tracker.NewTask{Summary: "Three"},
	)
	ts.seedProject(t, "OPS", tracker.NewTask{Summary: "Elsewhere"})
	return ts
}

var linkToolKinds = []struct {
	kind        tracker.LinkKind
	first, then string
}{
	{tracker.LinkParent, "parent BRD-2", "child BRD-1"},
	{tracker.LinkChild, "child BRD-2", "parent BRD-1"},
	{tracker.LinkBlocks, "blocks BRD-2", "blocked_by BRD-1"},
	{tracker.LinkBlockedBy, "blocked_by BRD-2", "blocks BRD-1"},
	{tracker.LinkRelated, "related BRD-2", "related BRD-1"},
}

func TestAddLinkEveryKind(t *testing.T) {
	t.Parallel()
	if len(linkToolKinds) != len(tracker.LinkKinds) {
		t.Fatalf("test covers %d kinds, want %d", len(linkToolKinds), len(tracker.LinkKinds))
	}
	for _, tt := range linkToolKinds {
		t.Run(string(tt.kind), func(t *testing.T) {
			t.Parallel()
			ts := linkToolSeed(t)
			cs := session(t, ts.Server)

			got := confirmationOf(t, call(t, cs, "add_link", linkToolArgs("BRD-1", tt.kind, "BRD-2")))
			if want := "BRD-1 now has a " + string(tt.kind) + " link to BRD-2."; got != want {
				t.Errorf("confirmation = %q, want %q", got, want)
			}
			if got, want := linkToolLinks(t, ts, "BRD-1"), []string{tt.first}; !slices.Equal(got, want) {
				t.Errorf("BRD-1 links = %v, want %v", got, want)
			}
			if got, want := linkToolLinks(t, ts, "BRD-2"), []string{tt.then}; !slices.Equal(got, want) {
				t.Errorf("BRD-2 links = %v, want %v", got, want)
			}
		})
	}
}

func TestAddLinkRepeated(t *testing.T) {
	t.Parallel()
	for _, tt := range linkToolKinds {
		t.Run(string(tt.kind), func(t *testing.T) {
			t.Parallel()
			ts := linkToolSeed(t)
			cs := session(t, ts.Server)
			args := linkToolArgs("BRD-1", tt.kind, "BRD-2")

			first := confirmationOf(t, call(t, cs, "add_link", args))
			if got := confirmationOf(t, call(t, cs, "add_link", args)); got != first {
				t.Errorf("repeated confirmation = %q, want %q", got, first)
			}
			if got, want := linkToolLinks(t, ts, "BRD-1"), []string{tt.first}; !slices.Equal(got, want) {
				t.Errorf("BRD-1 links = %v, want %v", got, want)
			}
		})
	}
}

func TestAddLinkReplacesParent(t *testing.T) {
	t.Parallel()
	for name, args := range map[string]map[string]any{
		"parent": linkToolArgs("BRD-1", tracker.LinkParent, "BRD-3"),
		"child":  linkToolArgs("BRD-3", tracker.LinkChild, "BRD-1"),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			ts := linkToolSeed(t)
			cs := session(t, ts.Server)
			confirmationOf(t, call(t, cs, "add_link", linkToolArgs("BRD-1", tracker.LinkParent, "BRD-2")))

			confirmationOf(t, call(t, cs, "add_link", args))
			if got, want := linkToolLinks(t, ts, "BRD-1"), []string{"parent BRD-3"}; !slices.Equal(got, want) {
				t.Errorf("BRD-1 links = %v, want %v", got, want)
			}
			if got := linkToolLinks(t, ts, "BRD-2"); len(got) != 0 {
				t.Errorf("BRD-2 links = %v, want none", got)
			}
		})
	}
}

func TestAddLinkErrors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		args map[string]any
		code string
	}{
		{"parent cycle", linkToolArgs("BRD-3", tracker.LinkParent, "BRD-1"), "cycle"},
		{"child cycle", linkToolArgs("BRD-1", tracker.LinkChild, "BRD-3"), "cycle"},
		{"unknown id", linkToolArgs("BRD-9", tracker.LinkBlocks, "BRD-1"), "not_found"},
		{"unknown task_id", linkToolArgs("BRD-1", tracker.LinkBlocks, "BRD-9"), "not_found"},
		{"another project", linkToolArgs("BRD-1", tracker.LinkRelated, "OPS-1"), "invalid"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			ts := linkToolSeed(t)
			cs := session(t, ts.Server)
			confirmationOf(t, call(t, cs, "add_link", linkToolArgs("BRD-1", tracker.LinkParent, "BRD-2")))
			confirmationOf(t, call(t, cs, "add_link", linkToolArgs("BRD-2", tracker.LinkParent, "BRD-3")))

			if got := errorOf(t, call(t, cs, "add_link", tt.args)); got.Code != tt.code {
				t.Errorf("error = %+v, want code %s", got, tt.code)
			}
			want := []string{"parent BRD-2"}
			if got := linkToolLinks(t, ts, "BRD-1"); !slices.Equal(got, want) {
				t.Errorf("BRD-1 links = %v, want %v", got, want)
			}
		})
	}
}

// The links get_task lists are passed back to remove_link as they are, from either end of the link.
func TestRemoveLink(t *testing.T) {
	t.Parallel()
	for _, tt := range linkToolKinds {
		for _, from := range []string{"BRD-1", "BRD-2"} {
			t.Run(string(tt.kind)+" from "+from, func(t *testing.T) {
				t.Parallel()
				ts := linkToolSeed(t)
				cs := session(t, ts.Server)
				confirmationOf(t, call(t, cs, "add_link", linkToolArgs("BRD-1", tt.kind, "BRD-2")))
				links := getTaskByTool(t, cs, from).Links
				if len(links) != 1 {
					t.Fatalf("%s links = %+v, want one", from, links)
				}
				args := linkToolArgs(from, tracker.LinkKind(links[0].Kind), links[0].ID)

				got := confirmationOf(t, call(t, cs, "remove_link", args))
				want := fmt.Sprintf("Removed the %s link from %s to %s.", links[0].Kind, from, links[0].ID)
				if got != want {
					t.Errorf("confirmation = %q, want %q", got, want)
				}
				for _, id := range []string{"BRD-1", "BRD-2"} {
					if got := linkToolLinks(t, ts, id); len(got) != 0 {
						t.Errorf("%s links = %v, want none", id, got)
					}
				}
			})
		}
	}
}

func TestRemoveLinkNotFound(t *testing.T) {
	t.Parallel()
	for name, args := range map[string]map[string]any{
		"another kind":    linkToolArgs("BRD-1", tracker.LinkRelated, "BRD-2"),
		"other direction": linkToolArgs("BRD-2", tracker.LinkBlocks, "BRD-1"),
		"not linked":      linkToolArgs("BRD-1", tracker.LinkBlocks, "BRD-3"),
		"unknown id":      linkToolArgs("BRD-9", tracker.LinkBlocks, "BRD-2"),
		"unknown task_id": linkToolArgs("BRD-1", tracker.LinkBlocks, "BRD-9"),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			ts := linkToolSeed(t)
			cs := session(t, ts.Server)
			confirmationOf(t, call(t, cs, "add_link", linkToolArgs("BRD-1", tracker.LinkBlocks, "BRD-2")))

			if got := errorOf(t, call(t, cs, "remove_link", args)); got.Code != "not_found" {
				t.Errorf("error = %+v, want code not_found", got)
			}
			if got, want := linkToolLinks(t, ts, "BRD-1"), []string{"blocks BRD-2"}; !slices.Equal(got, want) {
				t.Errorf("BRD-1 links = %v, want %v", got, want)
			}
		})
	}
}

func TestLinkToolsAnnotationsAndDescriptions(t *testing.T) {
	t.Parallel()
	cs := session(t, newTestServer().Server)
	checkAnnotations(t, cs, "add_link", writes())
	checkAnnotations(t, cs, "remove_link", writes())

	wants := []string{
		"\"this task\" is id", "\"the other task\" is task_id", "same project", "already exists is not an error",
		"code cycle", "confirm with the user before replacing",
	}
	for _, k := range tracker.LinkKinds {
		wants = append(wants, "- "+string(k)+": "+linkSentences[k])
	}
	got := listedTool(t, cs, "add_link").Description
	for _, want := range wants {
		if !strings.Contains(got, want) {
			t.Errorf("add_link description %q lacks %q", got, want)
		}
	}
}
