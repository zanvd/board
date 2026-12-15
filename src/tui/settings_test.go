package tui

import (
	"errors"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"board/config"
	"board/update"
)

const startupKey = "check_updates_on_startup"

// openSettings opens the Settings screen with the key `s`.
func (f *fixture) openSettings(t *testing.T) *settingsScreen {
	t.Helper()
	f.send(keyRune('s'))
	s, ok := f.m.top().(*settingsScreen)
	if !ok {
		t.Fatalf("stack = %s, want Settings on top", crumbs(f.m))
	}
	return s
}

func (f *fixture) loadSettings(t *testing.T) config.Settings {
	t.Helper()
	s, err := config.Load(f.settings)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

var keySpace = tea.KeyPressMsg{Code: tea.KeySpace, Text: " "}

func TestSettingsShowsVersionAndDatabase(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.openSettings(t)
	v := f.view()
	for _, want := range []string{"v1.2.3", "Database", "/scratch/board.db", "Check for updates on startup", "Check for updates now"} {
		if !strings.Contains(v, want) {
			t.Errorf("Settings is missing %q:\n%s", want, v)
		}
	}
}

func TestSettingsShowsStoredValue(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.settings[startupKey] = "false"
	f.openSettings(t)
	if v := f.view(); !strings.Contains(v, "startup") || !strings.Contains(v, "off") {
		t.Errorf("a stored false isn't shown as off:\n%s", v)
	}
}

func TestSettingsInvalidStoredValueKeepsScreenClosed(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.settings[startupKey] = "maybe"
	f.send(keyRune('s'))
	if f.m.top().Kind() == kindSettings {
		t.Fatal("Settings opened with an unreadable setting")
	}
	if !f.m.statusErr || !strings.Contains(f.m.status, startupKey) {
		t.Errorf("status = %q (error %v), want an error naming the setting", f.m.status, f.m.statusErr)
	}
}

func TestSettingsToggleStartupCheckSavesIt(t *testing.T) {
	t.Parallel()
	for name, press := range map[string]tea.KeyPressMsg{"enter": keyEnter, "space": keySpace} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			f.openSettings(t)
			if !f.loadSettings(t).CheckUpdatesOnStartup {
				t.Fatal("the default should be on")
			}

			f.send(press)
			if f.settings[startupKey] != "false" || f.loadSettings(t).CheckUpdatesOnStartup {
				t.Errorf("stored %q after toggling off, want false", f.settings[startupKey])
			}
			if v := f.view(); !strings.Contains(v, "off") {
				t.Errorf("the screen doesn't show the new value:\n%s", v)
			}

			f.send(press)
			if f.settings[startupKey] != "true" {
				t.Errorf("stored %q after toggling on, want true", f.settings[startupKey])
			}
		})
	}
}

// failingSettings is a settings store that can't write.
type failingSettings struct{ mapSettings }

func (failingSettings) SetSetting(string, string) error { return errors.New("disk full") }

func TestSettingsToggleSaveFailureKeepsValue(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.m.env.deps.Settings = failingSettings{f.settings}
	s := f.openSettings(t)
	f.send(keyEnter)
	if !s.settings.CheckUpdatesOnStartup {
		t.Error("the screen shows the new value although saving failed")
	}
	if !f.m.statusErr || !strings.Contains(f.m.status, "disk full") {
		t.Errorf("status = %q (error %v), want the save error", f.m.status, f.m.statusErr)
	}
}

func TestSettingsCursorMovesBetweenActiveRows(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	s := f.openSettings(t)
	steps := []struct {
		key  tea.KeyPressMsg
		want settingRow
	}{
		{keyRune('k'), rowStartupCheck}, // already at the top
		{keyRune('j'), rowCheckNow},
		{tea.KeyPressMsg{Code: tea.KeyDown}, rowCheckNow}, // the Database row isn't selectable
		{tea.KeyPressMsg{Code: tea.KeyUp}, rowStartupCheck},
	}
	for _, st := range steps {
		f.send(st.key)
		if s.cursor != st.want {
			t.Fatalf("after %s: cursor on row %d, want %d", st.key, s.cursor, st.want)
		}
	}
}

func TestSettingsCheckNowOutcomes(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		res     update.Result
		err     error
		want    []string
		wantErr bool
	}{
		{
			name: "newer",
			res:  update.Result{Latest: "v2.0.0", URL: "https://example.com/rel/v2", Newer: true},
			want: []string{"newer version", "v2.0.0", "https://example.com/rel/v2"},
		},
		{
			name: "up to date",
			res:  update.Result{Latest: "v1.2.3"},
			want: []string{"Up to date", "v1.2.3"},
		},
		{
			name:    "not configured",
			err:     update.ErrNotConfigured,
			want:    []string{"no update repository"},
			wantErr: true,
		},
		{
			name:    "request failed",
			err:     errors.New("GitHub answered 500"),
			want:    []string{"Update check failed", "GitHub answered 500"},
			wantErr: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newFixture(t)
			f.checker.res, f.checker.err = tt.res, tt.err
			s := f.openSettings(t)
			f.send(keyRune('j'))

			// The check runs in the background: the screen says so until the result arrives.
			_, cmd := f.m.Update(keyEnter)
			if cmd == nil || !s.checking {
				t.Fatal("enter didn't start the check")
			}
			if v := f.view(); !strings.Contains(v, "Checking") {
				t.Errorf("no progress shown while checking:\n%s", v)
			}
			// A second press while checking starts nothing.
			if _, again := f.m.Update(keyEnter); again != nil {
				t.Error("a second check started while one was running")
			}
			runBatch(f.m, cmd)

			if f.checker.calls != 1 {
				t.Errorf("checker called %d times, want 1", f.checker.calls)
			}
			if s.checking {
				t.Error("still checking after the result")
			}
			v := f.view()
			for _, want := range tt.want {
				if !strings.Contains(v, want) {
					t.Errorf("the outcome is missing %q:\n%s", want, v)
				}
			}
			if s.checkFailed != tt.wantErr {
				t.Errorf("failed = %v, want %v", s.checkFailed, tt.wantErr)
			}
			if got := strings.Contains(f.m.banner, "v2.0.0"); got != tt.res.Newer {
				t.Errorf("banner %q, newer = %v", f.m.banner, tt.res.Newer)
			}
		})
	}
}

func TestSettingsCheckNowReplacesEarlierResult(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.checker.err = errors.New("offline")
	f.openSettings(t)
	f.send(keyRune('j'))
	f.sendRun(keyEnter)
	if !strings.Contains(f.view(), "offline") {
		t.Fatal("the error isn't shown")
	}

	f.checker.err = nil
	f.checker.res = update.Result{Latest: "v1.2.3"}
	// While the new check runs, the old failure must not color "Checking…" as an error.
	_, cmd := f.m.Update(keyEnter)
	if s := f.m.top().(*settingsScreen); !s.checking || s.checkFailed {
		t.Errorf("while checking: checking = %v, failed = %v; want true, false", s.checking, s.checkFailed)
	}
	runBatch(f.m, cmd)
	if v := f.view(); strings.Contains(v, "offline") || !strings.Contains(v, "Up to date") {
		t.Errorf("the old result is still shown:\n%s", v)
	}
}

func TestSettingsCheckNowWithoutChecker(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.m.env.deps.Checker = nil
	s := f.openSettings(t)
	f.send(keyRune('j'))
	f.send(keyEnter)
	if s.checking || !s.checkFailed {
		t.Errorf("checking = %v, failed = %v; want a message instead of waiting forever", s.checking, s.checkFailed)
	}
}

func TestSettingsMouse(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	s := f.openSettings(t)

	// The first click selects the row, the second acts on it.
	f.click(t, settingZone(rowCheckNow))
	if s.cursor != rowCheckNow || f.checker.calls != 0 {
		t.Fatalf("first click: cursor %d, checks %d; want the row selected only", s.cursor, f.checker.calls)
	}
	f.clickRun(t, settingZone(rowCheckNow))
	if f.checker.calls != 1 {
		t.Errorf("second click ran %d checks, want 1", f.checker.calls)
	}

	f.click(t, settingZone(rowStartupCheck))
	if f.settings[startupKey] != "" {
		t.Fatalf("a click on an unselected row changed the setting to %q", f.settings[startupKey])
	}
	f.click(t, settingZone(rowStartupCheck))
	if f.settings[startupKey] != "false" {
		t.Errorf("stored %q after clicking the selected row, want false", f.settings[startupKey])
	}
}

func TestSettingsReloadShowsChangeFromAnotherWindow(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	s := f.openSettings(t)
	f.send(keyRune('j'))

	f.settings[startupKey] = "false" // another window saved it
	f.send(dataChangedMsg{})
	if s.settings.CheckUpdatesOnStartup {
		t.Error("the screen didn't pick up the new value")
	}
	if s.cursor != rowCheckNow {
		t.Errorf("the reload moved the cursor to row %d", s.cursor)
	}
}

func TestSettingsHelpListsItsKeys(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.send(tea.WindowSizeMsg{Width: 200, Height: 40})
	s := f.openSettings(t)
	f.send(keyRune('?'))
	v := f.view()
	for _, b := range s.Keys().FullHelp()[0] {
		if !helpShows(v, b) {
			t.Errorf("full help is missing %q %q", b.Help().Key, b.Help().Desc)
		}
	}
}
