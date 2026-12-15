package tui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"board/tracker"
	"board/tracker/trackertest"
)

// fixture is a root model on top of an in-memory tracker, with a few fakes to look at.
type fixture struct {
	m        *Model
	svc      *tracker.Service
	store    *trackertest.Store
	clock    *trackertest.Clock
	settings mapSettings
	checker  *fakeChecker
}

// newFixture builds a model whose Projects screen lists the given projects, named "Name-<KEY>".
func newFixture(t *testing.T, projects ...string) *fixture {
	t.Helper()
	f := &fixture{settings: mapSettings{}, checker: &fakeChecker{}}
	f.clock = trackertest.NewClock(time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC))
	f.store = trackertest.NewStore()
	f.svc = tracker.NewService(f.store, f.clock)
	for _, k := range projects {
		if _, err := f.svc.CreateProject(k, "Name-"+k); err != nil {
			t.Fatal(err)
		}
	}
	f.m = newTestModel(t, Deps{
		Service:  f.svc,
		Settings: f.settings,
		Checker:  f.checker,
		Version:  "v1.2.3",
		DBPath:   "/scratch/board.db",
	})
	return f
}

func (f *fixture) addTask(t *testing.T, key string, status tracker.Status) {
	t.Helper()
	if _, err := f.svc.CreateTask(key, tracker.NewTask{Summary: "task", Status: status}); err != nil {
		t.Fatal(err)
	}
	f.send(dataChangedMsg{}) // as the watch loop would
}

// send feeds msg to the model and drops the command it returns. Commands aren't run, because most of them are status
// timers that sleep for seconds and then clear the message a test wants to read.
func (f *fixture) send(msg tea.Msg) {
	f.m.Update(msg)
}

// sendRun is send for a message that starts a background command whose result a test needs, such as an update check.
func (f *fixture) sendRun(msg tea.Msg) {
	_, cmd := f.m.Update(msg)
	runBatch(f.m, cmd)
}

// typeKeys presses the keys of s one after the other.
func (f *fixture) typeKeys(s string) {
	for _, r := range s {
		f.send(keyRune(r))
	}
}

// view renders the model and returns the text without styling.
func (f *fixture) view() string { return plain(f.m.View().Content) }

func (f *fixture) projects(t *testing.T) []tracker.ProjectSummary {
	t.Helper()
	list, err := f.svc.ListProjects()
	if err != nil {
		t.Fatal(err)
	}
	return list
}

func (f *fixture) screen() *projectsScreen { return f.m.stack[0].(*projectsScreen) }

func (f *fixture) selectedKey() string {
	it, _ := f.screen().selected()
	return it.Project.Key
}

func (f *fixture) click(t *testing.T, zoneID string) {
	t.Helper()
	x, y := zonePos(t, f.m, zoneID)
	f.send(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
}

// clickRun is click for a click that starts a background command.
func (f *fixture) clickRun(t *testing.T, zoneID string) {
	t.Helper()
	x, y := zonePos(t, f.m, zoneID)
	f.sendRun(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
}

// flat is s without the dialog border, with runs of spaces and line breaks collapsed, so text the dialog wrapped can be
// searched for.
func flat(s string) string {
	return strings.Join(strings.Fields(strings.ReplaceAll(s, "│", " ")), " ")
}

func TestProjectsEmptyHint(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	if v := f.view(); !strings.Contains(v, "No projects yet. Press n to create") {
		t.Errorf("empty list shows no hint:\n%s", v)
	}
	// Nothing is selected, so these keys do nothing.
	for _, r := range "rd" {
		f.send(keyRune(r))
	}
	f.send(keyEnter)
	if f.m.dialog != nil || len(f.m.stack) != 1 {
		t.Errorf("a key acted on an empty list: dialog %v, stack %s", f.m.dialog != nil, crumbs(f.m))
	}
}

func TestProjectsShowCounts(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "AA", "BB")
	f.addTask(t, "BB", tracker.StatusTodo)
	f.addTask(t, "BB", tracker.StatusTodo)
	f.addTask(t, "BB", tracker.StatusDone)

	v := f.view()
	for _, want := range []string{"AA", "Name-AA", "BB", "Name-BB", "To Do 2", "In Progress 0", "In Review 0", "Done 1"} {
		if !strings.Contains(v, want) {
			t.Errorf("the list is missing %q:\n%s", want, v)
		}
	}
	// Sorted by key.
	if strings.Index(v, "Name-AA") > strings.Index(v, "Name-BB") {
		t.Error("projects aren't sorted by key")
	}
}

func TestProjectsNarrowKeepsCountsAndTruncatesName(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "AA")
	if _, err := f.svc.CreateProject("LONGNAME", "A very long project name that cannot possibly fit on this row"); err != nil {
		t.Fatal(err)
	}
	f.send(dataChangedMsg{})
	f.send(tea.WindowSizeMsg{Width: 60, Height: 20})
	v := f.view()
	if !strings.Contains(v, "…") {
		t.Errorf("a long name isn't cut off with …:\n%s", v)
	}
	if !strings.Contains(v, "0  0  0  0") {
		t.Errorf("the compact counts are missing:\n%s", v)
	}
	for line := range strings.SplitSeq(v, "\n") {
		if w := lipgloss.Width(line); w > 60 {
			t.Errorf("line is %d cells wide, over the 60 available: %q", w, line)
		}
	}
}

func TestProjectsMoveCursorWithKeys(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "AA", "BB", "CC")
	steps := []struct {
		key  tea.KeyPressMsg
		want string
	}{
		{keyRune('j'), "BB"},
		{tea.KeyPressMsg{Code: tea.KeyDown}, "CC"},
		{keyRune('j'), "CC"}, // stays at the end
		{keyRune('k'), "BB"},
		{tea.KeyPressMsg{Code: tea.KeyUp}, "AA"},
		{keyRune('k'), "AA"}, // stays at the start
	}
	for _, s := range steps {
		f.send(s.key)
		if got := f.selectedKey(); got != s.want {
			t.Fatalf("after %s: selected %s, want %s", s.key, got, s.want)
		}
	}
}

func TestProjectsOpenWithEnter(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "AA", "BB")
	f.send(keyRune('j'))
	f.send(keyEnter)
	if len(f.m.stack) != 2 || f.m.top().Kind() != kindBoard || f.m.top().Crumb() != "BB" {
		t.Errorf("stack = %s, want the board of BB on top", crumbs(f.m))
	}
}

func TestProjectsOpenWithTwoClicks(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "AA", "BB")

	f.click(t, projectZone("BB"))
	if f.selectedKey() != "BB" || len(f.m.stack) != 1 {
		t.Fatalf("first click: selected %s, stack %s; want BB selected and nothing opened", f.selectedKey(), crumbs(f.m))
	}
	f.click(t, projectZone("BB"))
	if len(f.m.stack) != 2 || f.m.top().Crumb() != "BB" {
		t.Errorf("second click: stack = %s, want the board of BB on top", crumbs(f.m))
	}
}

func TestProjectsClickOtherRowSelectsOnly(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "AA", "BB")
	f.click(t, projectZone("BB"))
	f.click(t, projectZone("AA"))
	if f.selectedKey() != "AA" || len(f.m.stack) != 1 {
		t.Errorf("selected %s, stack %s; clicking another row should only select it", f.selectedKey(), crumbs(f.m))
	}
}

func TestProjectsCreate(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "AA")
	f.send(keyRune('n'))
	if f.m.dialog == nil {
		t.Fatal("n didn't open the dialog")
	}
	f.typeKeys("proj") // uppercased as typed
	if got := f.m.dialog.fields[0].value(); got != "PROJ" {
		t.Fatalf("key field = %q, want PROJ", got)
	}
	f.send(keyTab)
	f.typeKeys("My project")
	f.send(keyEnter)

	if f.m.dialog != nil {
		t.Fatalf("the dialog is still open: %s", f.m.dialog.err)
	}
	list := f.projects(t)
	if len(list) != 2 || list[1].Project.Key != "PROJ" || list[1].Project.Name != "My project" {
		t.Fatalf("projects = %+v, want AA and PROJ", list)
	}
	if f.selectedKey() != "PROJ" {
		t.Errorf("selected %s, want the new project", f.selectedKey())
	}
	if !strings.Contains(f.m.status, "PROJ") {
		t.Errorf("status = %q, want it to name the project", f.m.status)
	}
}

func TestProjectsCreateValidation(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		key   string
		pname string
		want  string
	}{
		{"empty key", "", "Name", "project key"},
		{"too short", "A", "Name", "2-10 characters"},
		{"leading digit", "1AB", "Name", "A-Z first"},
		{"too long", "ABCDEFGHIJK", "Name", "2-10 characters"},
		{"empty name", "NEW", "   ", "name must not be empty"},
		{"duplicate", "AA", "Name", "project AA already exists"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newFixture(t, "AA")
			f.send(keyRune('n'))
			f.typeKeys(tt.key)
			f.send(keyTab)
			f.typeKeys(tt.pname)
			f.send(keyEnter)

			if f.m.dialog == nil {
				t.Fatal("the dialog closed on invalid input")
			}
			if !strings.Contains(f.m.dialog.err, tt.want) {
				t.Errorf("inline error = %q, want it to contain %q", f.m.dialog.err, tt.want)
			}
			if strings.Contains(f.m.dialog.err, "invalid") && !strings.Contains(tt.want, "invalid") {
				t.Errorf("inline error %q still has the sentinel's text", f.m.dialog.err)
			}
			if !strings.Contains(flat(f.view()), f.m.dialog.err) {
				t.Error("the error isn't shown in the dialog")
			}
			if n := len(f.projects(t)); n != 1 {
				t.Errorf("%d projects, want the dialog to have created nothing", n)
			}
		})
	}
}

func TestProjectsCancelDialog(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "AA")
	f.send(keyRune('n'))
	f.typeKeys("zz")
	f.send(keyEsc)
	if f.m.dialog != nil || len(f.projects(t)) != 1 {
		t.Error("esc didn't cancel the dialog cleanly")
	}
}

func TestProjectsRename(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "AA", "BB")
	f.send(keyRune('j'))
	f.send(keyRune('r'))
	d := f.m.dialog
	if d == nil || d.fields[0].value() != "Name-BB" {
		t.Fatalf("dialog = %v, want the rename form with the current name", d)
	}

	// An empty name is refused.
	d.fields[0].input.SetValue("  ")
	f.send(keyEnter)
	if f.m.dialog == nil || !strings.Contains(f.m.dialog.err, "name must not be empty") {
		t.Fatalf("empty name: dialog %v", f.m.dialog)
	}

	d.fields[0].input.SetValue("")
	f.typeKeys("Renamed")
	f.send(keyEnter)
	if f.m.dialog != nil {
		t.Fatalf("the dialog is still open: %s", f.m.dialog.err)
	}
	list := f.projects(t)
	if list[1].Project.Name != "Renamed" || list[0].Project.Name != "Name-AA" {
		t.Errorf("projects = %+v, want only BB renamed", list)
	}
	if f.selectedKey() != "BB" {
		t.Errorf("selected %s, want BB", f.selectedKey())
	}
	if !strings.Contains(f.view(), "Renamed") {
		t.Error("the list doesn't show the new name")
	}
}

func TestProjectsRenameProjectGoneElsewhere(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "AA")
	f.send(keyRune('r'))
	if err := f.svc.DeleteProject("AA"); err != nil {
		t.Fatal(err)
	}
	f.typeKeys("x")
	f.send(keyEnter)
	if f.m.dialog == nil || !strings.Contains(f.m.dialog.err, "no longer exists") {
		t.Errorf("dialog = %v, want an inline 'no longer exists'", f.m.dialog)
	}
}

func TestProjectsDeleteNeedsTheKey(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "AA", "BB")
	f.addTask(t, "BB", tracker.StatusTodo)
	f.addTask(t, "BB", tracker.StatusDone)
	f.send(keyRune('j'))
	f.send(keyRune('d'))
	d := f.m.dialog
	if d == nil {
		t.Fatal("d didn't open the dialog")
	}
	if v := f.view(); !strings.Contains(v, "2 tasks") || !strings.Contains(v, "BB") {
		t.Errorf("the dialog doesn't say what is deleted:\n%s", v)
	}

	// Enter with nothing typed, and with the wrong key, deletes nothing.
	f.send(keyEnter)
	if f.m.dialog == nil || !strings.Contains(f.m.dialog.err, "type BB") {
		t.Fatalf("empty confirmation: dialog %v", f.m.dialog)
	}
	f.typeKeys("aa")
	f.send(keyEnter)
	if f.m.dialog == nil || len(f.projects(t)) != 2 {
		t.Fatal("a wrong key deleted the project or closed the dialog")
	}

	d.fields[0].input.SetValue("")
	f.typeKeys("bb") // uppercased as typed
	f.send(keyEnter)
	if f.m.dialog != nil {
		t.Fatalf("the dialog is still open: %s", f.m.dialog.err)
	}
	list := f.projects(t)
	if len(list) != 1 || list[0].Project.Key != "AA" {
		t.Fatalf("projects = %+v, want only AA", list)
	}
	if f.selectedKey() != "AA" {
		t.Errorf("selected %s, want AA", f.selectedKey())
	}
	if _, err := f.svc.Board("BB"); err == nil {
		t.Error("the project's board still loads")
	}
}

func TestProjectsDeleteCancel(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "AA")
	f.send(keyRune('d'))
	f.typeKeys("aa")
	d := f.m.dialog
	// Click [Cancel].
	x, y := zonePos(t, f.m, buttonZone("Cancel"))
	f.send(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
	if f.m.dialog != nil || !d.done || len(f.projects(t)) != 1 {
		t.Error("[Cancel] didn't close the dialog without deleting")
	}
}

func TestProjectsReloadKeepsSelection(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "BB", "CC", "DD")
	f.send(keyRune('j')) // CC

	// A project that sorts before the selection appears elsewhere.
	if _, err := f.svc.CreateProject("AA", "Name-AA"); err != nil {
		t.Fatal(err)
	}
	f.send(dataChangedMsg{})
	if f.selectedKey() != "CC" {
		t.Errorf("selected %s after a project was added above, want CC", f.selectedKey())
	}

	// The selected project is deleted elsewhere: the index stays, so DD is next.
	if err := f.svc.DeleteProject("CC"); err != nil {
		t.Fatal(err)
	}
	f.send(dataChangedMsg{})
	if f.selectedKey() != "DD" {
		t.Errorf("selected %s after the selection was deleted, want DD (same index)", f.selectedKey())
	}

	// At the end of the list the index is clamped.
	if err := f.svc.DeleteProject("DD"); err != nil {
		t.Fatal(err)
	}
	f.send(dataChangedMsg{})
	if f.selectedKey() != "BB" {
		t.Errorf("selected %s after the last row was deleted, want BB (clamped)", f.selectedKey())
	}
}

func TestProjectsWheelScrollsWithoutMovingSelection(t *testing.T) {
	t.Parallel()
	var keys []string
	for i := range 12 {
		keys = append(keys, fmt.Sprintf("A%c", 'A'+i))
	}
	f := newFixture(t, keys...)
	f.send(tea.WindowSizeMsg{Width: 80, Height: 10})
	f.view()
	if f.screen().rows >= len(keys) {
		t.Fatalf("%d rows fit, the test needs a list that scrolls", f.screen().rows)
	}
	if !strings.Contains(f.view(), "Name-AA") || strings.Contains(f.view(), "Name-AL") {
		t.Fatal("the list doesn't start at the top")
	}

	for range 4 {
		f.send(tea.MouseWheelMsg{X: 5, Y: 5, Button: tea.MouseWheelDown})
	}
	v := f.view()
	if f.selectedKey() != "AA" {
		t.Errorf("selected %s after wheel scrolling, want AA", f.selectedKey())
	}
	if strings.Contains(v, "Name-AA") || !strings.Contains(v, "Name-AL") {
		t.Errorf("the wheel didn't scroll the list:\n%s", v)
	}

	// The next key that moves the selection scrolls back to it.
	f.send(keyRune('j'))
	if v := f.view(); f.selectedKey() != "AB" || !strings.Contains(v, "Name-AB") {
		t.Errorf("selected %s; the list didn't scroll back to the selection:\n%s", f.selectedKey(), v)
	}

	// Scrolling past the top stays in range.
	for range 10 {
		f.send(tea.MouseWheelMsg{X: 5, Y: 5, Button: tea.MouseWheelUp})
	}
	if !strings.Contains(f.view(), "Name-AA") {
		t.Error("scrolling up didn't reach the top")
	}
}

func TestProjectsKeepCursorVisible(t *testing.T) {
	t.Parallel()
	var keys []string
	for i := range 12 {
		keys = append(keys, fmt.Sprintf("A%c", 'A'+i))
	}
	f := newFixture(t, keys...)
	f.send(tea.WindowSizeMsg{Width: 80, Height: 10})
	for range 11 {
		f.send(keyRune('j'))
	}
	if v := f.view(); !strings.Contains(v, "Name-AL") {
		t.Errorf("the last project isn't visible after moving to it:\n%s", v)
	}
}

func TestProjectsHelpListsItsKeys(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "AA")
	f.send(tea.WindowSizeMsg{Width: 200, Height: 40})
	f.send(keyRune('?'))
	v := f.view()
	if n := len(f.screen().Keys().FullHelp()[0]); n != 5 {
		t.Fatalf("Projects lists %d bindings, want 5 (move, open, new, rename, delete)", n)
	}
	for _, b := range f.screen().Keys().FullHelp()[0] {
		if !helpShows(v, b) {
			t.Errorf("full help is missing %q %q", b.Help().Key, b.Help().Desc)
		}
	}
}
