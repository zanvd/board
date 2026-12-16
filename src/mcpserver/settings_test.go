package mcpserver

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"board/update"
)

const settingsKey = "check_updates_on_startup"

func settingsStored(t *testing.T, ts *testServer, want string) {
	t.Helper()
	got, ok, err := ts.settings.GetSetting(settingsKey)
	if err != nil || !ok || got != want {
		t.Errorf("stored %s = %q, %t, %v; want %q", settingsKey, got, ok, err, want)
	}
}

func TestGetSettings(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		stored string // empty: nothing stored
		want   string
	}{
		{"default", "", `{"check_updates_on_startup":true}`},
		{"stored false", "false", `{"check_updates_on_startup":false}`},
		{"stored true", "true", `{"check_updates_on_startup":true}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			ts := newTestServer()
			if tt.stored != "" {
				if err := ts.settings.SetSetting(settingsKey, tt.stored); err != nil {
					t.Fatal(err)
				}
			}
			cs := session(t, ts.Server)

			got := resultOf[settingsJSON](t, call(t, cs, "get_settings", nil))
			if mustJSON(t, got) != tt.want {
				t.Errorf("get_settings = %s, want %s", mustJSON(t, got), tt.want)
			}
		})
	}
}

func TestSettingsToolsReportCorruptData(t *testing.T) {
	t.Parallel()
	ts := newTestServer()
	if err := ts.settings.SetSetting(settingsKey, "maybe"); err != nil {
		t.Fatal(err)
	}
	cs := session(t, ts.Server)

	for name, args := range map[string]any{
		"get_settings":    nil,
		"update_settings": map[string]any{settingsKey: false},
	} {
		got := errorOf(t, call(t, cs, name, args))
		if got.Code != "corrupt_data" || !strings.Contains(got.Message, settingsKey) {
			t.Errorf("%s = %+v, want corrupt_data naming the row", name, got)
		}
	}
	// The broken value is left to be found and fixed, not written over.
	settingsStored(t, ts, "maybe")
}

func TestUpdateSettings(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		args any
		want bool
	}{
		{"set true", map[string]any{settingsKey: true}, true},
		{"set false", map[string]any{settingsKey: false}, false},
		{"left out", map[string]any{}, false},
		{"no arguments", nil, false},
		{"null", map[string]any{settingsKey: nil}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			ts := newTestServer()
			// The opposite of the default, so that keeping the value differs from resetting it.
			if err := ts.settings.SetSetting(settingsKey, "false"); err != nil {
				t.Fatal(err)
			}
			cs := session(t, ts.Server)

			got := resultOf[settingsJSON](t, call(t, cs, "update_settings", tt.args))
			if got.CheckUpdatesOnStartup != tt.want {
				t.Errorf("update_settings %v = %+v, want %t", tt.args, got, tt.want)
			}
			settingsStored(t, ts, fmt.Sprint(tt.want))
		})
	}
}

func TestCheckForUpdate(t *testing.T) {
	t.Parallel()
	const url = "https://github.com/o/r/releases/tag/"
	tests := []struct {
		name   string
		result update.Result
		err    error
		want   updateResultJSON
	}{
		{
			name:   "newer release",
			result: update.Result{Latest: "v2.0.0", URL: url + "v2.0.0", Newer: true},
			want: updateResultJSON{
				Current: "v1.2.3", Configured: true, Latest: "v2.0.0", URL: url + "v2.0.0", Newer: true,
			},
		},
		{
			name:   "no newer release",
			result: update.Result{Latest: "v1.2.3", URL: url + "v1.2.3"},
			want:   updateResultJSON{Current: "v1.2.3", Configured: true, Latest: "v1.2.3", URL: url + "v1.2.3"},
		},
		{
			name: "not configured",
			err:  fmt.Errorf("check: %w", update.ErrNotConfigured),
			want: updateResultJSON{Current: "v1.2.3"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			ts := newTestServer()
			ts.checker.answer(tt.result, tt.err)
			cs := session(t, ts.Server)

			got := resultOf[updateResultJSON](t, call(t, cs, "check_for_update", nil))
			if got != tt.want {
				t.Errorf("check_for_update = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestCheckForUpdateFailure(t *testing.T) {
	t.Parallel()
	ts := newTestServer()
	ts.checker.answer(update.Result{}, errors.New("GitHub returned status 500"))
	cs := session(t, ts.Server)

	got := errorOf(t, call(t, cs, "check_for_update", nil))
	if got.Code != "upstream_error" || !strings.Contains(got.Message, "status 500") {
		t.Errorf("check_for_update = %+v, want upstream_error with the cause", got)
	}
}

func TestSettingsToolAnnotations(t *testing.T) {
	t.Parallel()
	cs := session(t, newTestServer().Server)
	openWorld := readOnly()
	openWorld.OpenWorldHint = new(true)
	for name, want := range map[string]*mcp.ToolAnnotations{
		"get_settings":     readOnly(),
		"update_settings":  writes(),
		"check_for_update": openWorld,
	} {
		checkAnnotations(t, cs, name, want)
	}
}
