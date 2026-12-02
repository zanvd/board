package tui

import (
	"context"
	"testing"
	"time"

	"charm.land/bubbles/v2/help"
	tea "charm.land/bubbletea/v2"

	"board/update"
)

// fakeScreen records what the root asks of it.
type fakeScreen struct {
	kind      screenKind
	crumb     string
	text      bool // TextFocused
	unsaved   bool
	reloadErr error
	reloads   int
	msgs      []tea.Msg
	keys      keyHelp
}

func (f *fakeScreen) Update(msg tea.Msg) tea.Cmd {
	f.msgs = append(f.msgs, msg)
	return nil
}
func (f *fakeScreen) View(w, h int) string { return "fake " + f.crumb }
func (f *fakeScreen) Reload() error {
	f.reloads++
	return f.reloadErr
}
func (f *fakeScreen) TextFocused() bool { return f.text }
func (f *fakeScreen) Crumb() string     { return f.crumb }
func (f *fakeScreen) Keys() help.KeyMap { return f.keys }
func (f *fakeScreen) Kind() screenKind  { return f.kind }
func (f *fakeScreen) Unsaved() bool     { return f.unsaved }

// gotKey reports whether the screen received a key press with the given string.
func (f *fakeScreen) gotKey(s string) bool {
	for _, m := range f.msgs {
		if k, ok := m.(tea.KeyPressMsg); ok && k.String() == s {
			return true
		}
	}
	return false
}

type fakeChecker struct {
	res   update.Result
	err   error
	calls int
}

func (c *fakeChecker) Check(context.Context) (update.Result, error) {
	c.calls++
	return c.res, c.err
}

// newTestModel builds a root model with a fixed size. Its zone manager is closed when the test ends.
func newTestModel(t *testing.T, d Deps) *Model {
	t.Helper()
	m := newModel(d)
	t.Cleanup(m.env.zones.close)
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	return m
}

// testEnv is an env for testing a dialog on its own.
func testEnv(t *testing.T) *env {
	t.Helper()
	st := newStyles(true)
	z := newZones()
	t.Cleanup(z.close)
	return &env{styles: &st, zones: z}
}

// Key presses, built the way the terminal reports them.
func keyRune(r rune) tea.KeyPressMsg { return tea.KeyPressMsg{Code: r, Text: string(r)} }
func keyCtrl(r rune) tea.KeyPressMsg { return tea.KeyPressMsg{Code: r, Mod: tea.ModCtrl} }

var (
	keyTab      = tea.KeyPressMsg{Code: tea.KeyTab}
	keyShiftTab = tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift}
	keyEnter    = tea.KeyPressMsg{Code: tea.KeyEnter}
	keyEsc      = tea.KeyPressMsg{Code: tea.KeyEscape}
	keyLeft     = tea.KeyPressMsg{Code: tea.KeyLeft}
	keyRight    = tea.KeyPressMsg{Code: tea.KeyRight}
)

func typeText(d *dialog, s string) {
	for _, r := range s {
		d.Update(keyRune(r))
	}
}

// isQuit reports whether cmd quits the program.
func isQuit(cmd tea.Cmd) bool {
	if cmd == nil {
		return false
	}
	_, ok := cmd().(tea.QuitMsg)
	return ok
}

// zonePos waits for the zone worker to record the region with the given ID, and returns its top-left cell.
func zonePos(t *testing.T, z *zones, id string) (x, y int) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if info := z.m.Get(id); !info.IsZero() {
			return info.StartX, info.StartY
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("zone %q was never recorded", id)
	return 0, 0
}
