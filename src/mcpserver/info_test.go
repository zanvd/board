package mcpserver

import (
	"testing"

	"board/tracker"
)

func TestInfo(t *testing.T) {
	t.Parallel()
	cs := session(t, newTestServer().Server)

	got := resultOf[infoJSON](t, call(t, cs, "info", nil))
	if got.Version != "v1.2.3" || got.DBPath != "/data/board.db" {
		t.Errorf("version, db_path = %q, %q; want v1.2.3, /data/board.db", got.Version, got.DBPath)
	}
	if len(got.Statuses) != len(tracker.Statuses) {
		t.Fatalf("statuses = %v, want %v", got.Statuses, tracker.Statuses)
	}
	for i, s := range tracker.Statuses {
		if want := (labelJSON{Value: string(s), Label: s.Label()}); got.Statuses[i] != want {
			t.Errorf("statuses[%d] = %+v, want %+v", i, got.Statuses[i], want)
		}
	}
	if len(got.LinkKinds) != len(tracker.LinkKinds) {
		t.Fatalf("link kinds = %v, want %v", got.LinkKinds, tracker.LinkKinds)
	}
	for i, k := range tracker.LinkKinds {
		if want := (labelJSON{Value: string(k), Label: k.Label()}); got.LinkKinds[i] != want {
			t.Errorf("link_kinds[%d] = %+v, want %+v", i, got.LinkKinds[i], want)
		}
	}
}

func TestInfoAnnotationsAndSchema(t *testing.T) {
	t.Parallel()
	cs := session(t, newTestServer().Server)
	checkAnnotations(t, cs, "info", readOnly())

	info := listedTool(t, cs, "info")
	if info.Description == "" {
		t.Error("info has no description")
	}
	if got, want := mustJSON(t, info.InputSchema), `{"additionalProperties":false,"type":"object"}`; got != want {
		t.Errorf("info input schema = %s, want %s", got, want)
	}
	if info.OutputSchema == nil {
		t.Error("info has no output schema")
	}
}

func TestInfoTakesNoArguments(t *testing.T) {
	t.Parallel()
	cs := session(t, newTestServer().Server)
	if res := call(t, cs, "info", map[string]any{"verbose": true}); !res.IsError {
		t.Errorf("info accepted an unknown argument: %s", textOf(t, res))
	}
}
