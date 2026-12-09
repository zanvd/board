package httpapi

import (
	"errors"
	"net/http"
	"testing"
)

func TestSettings(t *testing.T) {
	f := newFixture(t)
	if got := wantJSON[settingsJSON](t, f.do("GET", "/api/v1/settings", ""), http.StatusOK); !got.CheckUpdatesOnStartup {
		t.Error("default should be on")
	}
	got := wantJSON[settingsJSON](t, f.do("PATCH", "/api/v1/settings", `{"check_updates_on_startup":false}`), http.StatusOK)
	if got.CheckUpdatesOnStartup || f.settings.values["check_updates_on_startup"] != "false" {
		t.Errorf("after patch: %+v, stored %v", got, f.settings.values)
	}
	// An omitted field keeps its value.
	if got := wantJSON[settingsJSON](t, f.do("PATCH", "/api/v1/settings", `{}`), http.StatusOK); got.CheckUpdatesOnStartup {
		t.Error("empty patch changed the setting")
	}
	wantError(t, f.do("PATCH", "/api/v1/settings", `{"check_updates_on_startup":"no"}`), 400, "bad_request")

	t.Run("invalid stored value is corrupt_data", func(t *testing.T) {
		f.settings.values["check_updates_on_startup"] = "maybe"
		wantError(t, f.do("GET", "/api/v1/settings", ""), 500, "corrupt_data")
		wantError(t, f.do("PATCH", "/api/v1/settings", `{"check_updates_on_startup":true}`), 500, "corrupt_data")
	})
	t.Run("store error is internal", func(t *testing.T) {
		f.settings.err = errors.New("disk")
		wantError(t, f.do("GET", "/api/v1/settings", ""), 500, "internal")
	})
}
