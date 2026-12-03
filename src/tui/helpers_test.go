package tui

import (
	"context"
	"testing"
	"time"

	"charm.land/bubbles/v2/help"
	tea "charm.land/bubbletea/v2"
	zone "github.com/lrstanley/bubblezone/v2"

	"board/tracker"
	"board/tracker/trackertest"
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

type mapSettings map[string]string

func (m mapSettings) GetSetting(key string) (string, bool, error) {
	v, ok := m[key]
	return v, ok, nil
}

func (m mapSettings) SetSetting(key, value string) error {
	m[key] = value
	return nil
}

// newTestModel builds a root model with a fixed size. Its zone manager is closed when the test ends. A Deps without a
// Service or Settings gets an empty in-memory one, and the Projects screen is loaded, as Run does.
func newTestModel(t *testing.T, d Deps) *Model {
	t.Helper()
	if d.Service == nil {
		d.Service = tracker.NewService(trackertest.NewStore(), trackertest.NewClock(time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)))
	}
	if d.Settings == nil {
		d.Settings = mapSettings{}
	}
	m := newModel(d)
	if err := m.top().Reload(); err != nil {
		t.Fatal(err)
	}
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

// zonePos renders m and returns the top-left cell of the region with the given ID.
//
// bubblezone records regions on its own goroutine some time after Scan returns, so a Get right after a render can
// still see where a region was in an earlier render (a card that just moved, for example), or not see it yet. Mouse
// handlers hit-test every region, so all of them must be in place, not just this one. So the render goes to a fresh
// manager with one more region at its very end: the worker records regions in order, so once that one is there, all
// of this render's regions are, and no earlier render's can be.
func zonePos(t *testing.T, m *Model, id string) (x, y int) {
	t.Helper()
	const last = "test:last"
	z := m.env.zones
	z.close()
	z.m = zone.New()
	z.m.Scan(m.render() + z.m.Mark(last, " "))
	deadline := time.Now().Add(2 * time.Second)
	for z.m.Get(last).IsZero() {
		if time.Now().After(deadline) {
			t.Fatal("the zone worker never recorded the render")
		}
		time.Sleep(time.Millisecond)
	}
	info := z.m.Get(id)
	if info.IsZero() {
		t.Fatalf("zone %q isn't on screen", id)
	}
	return info.StartX, info.StartY
}
