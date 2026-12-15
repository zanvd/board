package tui

import (
	"errors"
	"fmt"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/textarea"
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"

	"board/config"
	"board/tracker"
	"board/update"
)

// stackOf replaces the model's stack: the real Projects screen at the bottom, then the given screens.
func stackOf(m *Model, screens ...screen) {
	m.stack = append(m.stack[:1], screens...)
}

func crumbs(m *Model) string {
	var out []string
	for _, s := range m.stack {
		out = append(out, s.Crumb())
	}
	return strings.Join(out, " > ")
}

func TestHelpKeyIgnoredWhileTextFieldHasFocus(t *testing.T) {
	t.Parallel()
	m := newTestModel(t, Deps{})
	s := &fakeScreen{kind: kindTask, crumb: "PROJ-1", text: true}
	stackOf(m, s)

	for _, k := range []tea.KeyPressMsg{keyRune('?'), keyRune('q'), keyRune('s')} {
		_, cmd := m.Update(k)
		if isQuit(cmd) {
			t.Fatalf("%s quit the app while a text field has focus", k)
		}
		if !s.gotKey(k.String()) {
			t.Errorf("%s didn't reach the focused text field", k)
		}
	}
	if m.showFullHelp {
		t.Error("? toggled the help while a text field has focus")
	}
	if m.top() != s {
		t.Errorf("stack = %s; s opened a screen while a text field has focus", crumbs(m))
	}

	s.text = false
	m.Update(keyRune('?'))
	if !m.showFullHelp {
		t.Error("? didn't toggle the help without text focus")
	}
	m.Update(keyRune('?'))
	if m.showFullHelp {
		t.Error("a second ? didn't hide the help")
	}
}

func TestHelpKeyGoesToDialogField(t *testing.T) {
	t.Parallel()
	m := newTestModel(t, Deps{})
	d := newDialog(m.env, "Name", lineField("Name", ""))
	m.openDialog(d)
	m.Update(keyRune('?'))
	if m.showFullHelp {
		t.Error("? toggled the help while a dialog field has focus")
	}
	if got := d.fields[0].value(); got != "?" {
		t.Errorf("field = %q, want %q", got, "?")
	}
}

func TestHelpListsEveryBindingOfTheActiveScreen(t *testing.T) {
	t.Parallel()
	m := newTestModel(t, Deps{})
	m.Update(tea.WindowSizeMsg{Width: 200, Height: 40})
	up := key.NewBinding(key.WithKeys("up", "k"), key.WithHelp("↑/k", "move up"))
	open := key.NewBinding(key.WithKeys("enter"), key.WithHelp("enter", "open project"))
	del := key.NewBinding(key.WithKeys("d"), key.WithHelp("d", "delete project"))
	s := &fakeScreen{kind: kindBoard, crumb: "PROJ", keys: keyHelp{
		short: []key.Binding{up, open},
		full:  [][]key.Binding{{up, open}, {del}},
	}}
	stackOf(m, s)
	g := keys.global

	// The help renders each binding as its key, spaces, and its description. Checking the pair keeps a one-letter key
	// from matching inside some other word.
	short := plain(m.View().Content)
	for _, b := range []key.Binding{up, open, g.Help, g.Quit} {
		if !helpShows(short, b) {
			t.Errorf("short help is missing %q %q", b.Help().Key, b.Help().Desc)
		}
	}

	m.Update(keyRune('?'))
	full := plain(m.View().Content)
	for _, b := range []key.Binding{up, open, del, g.Back, g.Settings, g.Help, g.Quit, g.Interrupt} {
		if !helpShows(full, b) {
			t.Errorf("full help is missing %q %q", b.Help().Key, b.Help().Desc)
		}
	}
}

// helpShows reports whether view has b's key followed by its description, on the same line.
func helpShows(view string, b key.Binding) bool {
	h := b.Help()
	re := regexp.MustCompile(`(^|\s)` + regexp.QuoteMeta(h.Key) + ` +` + regexp.QuoteMeta(h.Desc) + `(\s|$)`)
	return re.MatchString(view)
}

var ansiSeq = regexp.MustCompile(`\x1b\[[0-9;:]*[A-Za-z]`)

// plain strips colours and other styling from rendered text.
func plain(s string) string { return ansiSeq.ReplaceAllString(s, "") }

func TestStatusClearedOnlyByItsOwnSeq(t *testing.T) {
	t.Parallel()
	m := newTestModel(t, Deps{})
	m.setStatus("first", false)
	first := m.statusSeq
	m.setStatus("second", true)

	m.Update(clearStatusMsg{seq: first})
	if m.status != "second" {
		t.Fatalf("status = %q after the first message's timer, want %q", m.status, "second")
	}
	if !strings.Contains(m.View().Content, "second") {
		t.Error("the footer doesn't show the status")
	}
	m.Update(clearStatusMsg{seq: m.statusSeq})
	if m.status != "" {
		t.Errorf("status = %q after its own timer, want it cleared", m.status)
	}
}

func TestSetStatusClearsAfterTTL(t *testing.T) {
	t.Parallel()
	m := newTestModel(t, Deps{})
	if m.statusTTL != 4*time.Second {
		t.Errorf("a new model keeps status messages for %v, want 4s (A12)", m.statusTTL)
	}
	m.statusTTL = time.Millisecond
	cmd := m.setStatus("saved", false)
	if cmd == nil {
		t.Fatal("setStatus returned no timer")
	}
	msg := cmd()
	if msg != (clearStatusMsg{seq: m.statusSeq}) {
		t.Errorf("timer sent %#v, want clearStatusMsg{%d}", msg, m.statusSeq)
	}
}

func TestDataChangedReloadsAndWaitsForNextSignal(t *testing.T) {
	t.Parallel()
	changes := make(chan struct{}, 1)
	m := newTestModel(t, Deps{Changes: changes})
	s := &fakeScreen{kind: kindBoard, crumb: "PROJ"}
	stackOf(m, s)

	_, cmd := m.Update(dataChangedMsg{})
	if s.reloads != 1 {
		t.Fatalf("reloads = %d, want 1", s.reloads)
	}
	if cmd == nil {
		t.Fatal("no command to wait for the next signal")
	}
	changes <- struct{}{}
	if msg := cmd(); msg != (dataChangedMsg{}) {
		t.Errorf("the next signal gave %#v, want dataChangedMsg", msg)
	}
}

func TestWaitForChangeStopsWhenWatchCloses(t *testing.T) {
	t.Parallel()
	changes := make(chan struct{})
	m := newTestModel(t, Deps{Changes: changes})
	m.statusTTL = time.Millisecond
	cmd := m.waitForChange()
	close(changes)
	msg := cmd()
	if msg != (watchStoppedMsg{}) {
		t.Fatalf("got %#v after Watch closed, want watchStoppedMsg", msg)
	}
	// The only follow-up is the timer that clears the status; the model doesn't wait on the closed channel.
	_, next := m.Update(msg)
	if next == nil {
		t.Fatal("no command after Watch closed, want the status clear timer")
	}
	if got := next(); got != (clearStatusMsg{seq: m.statusSeq}) {
		t.Errorf("the command after Watch closed gave %#v, want only clearStatusMsg", got)
	}
	if !m.statusErr || !strings.Contains(m.status, "Live refresh stopped") {
		t.Errorf("status = %q, want an error saying live refresh stopped", m.status)
	}
	if (&Model{env: &env{}}).waitForChange() != nil {
		t.Error("without a Changes channel there should be nothing to wait for")
	}
}

func TestPasteGoesOnlyToOpenDialog(t *testing.T) {
	t.Parallel()
	m := newTestModel(t, Deps{})
	s := &fakeScreen{kind: kindTask, crumb: "PROJ-1", text: true}
	stackOf(m, s)
	paste := tea.PasteMsg{Content: "abc"}

	m.Update(paste)
	if len(s.msgs) != 1 {
		t.Fatalf("without a dialog the screen got %d messages, want the paste", len(s.msgs))
	}

	d := newDialog(m.env, "Comment", textField("Body", ""))
	m.openDialog(d)
	m.Update(paste)
	if len(s.msgs) != 1 {
		t.Error("a paste reached the screen behind the dialog")
	}
	if got := d.fields[0].value(); got != "abc" {
		t.Errorf("dialog field = %q, want the paste", got)
	}

	// Results of background work still reach the screen.
	m.Update(struct{ done bool }{true})
	if len(s.msgs) != 2 {
		t.Error("a non-input message didn't reach the screen while a dialog was open")
	}
}

func TestTabClickIgnoredWhileDialogOpen(t *testing.T) {
	t.Parallel()
	m := newTestModel(t, Deps{})
	m.openDialog(newDialog(m.env, "Name", lineField("Name", "")))
	m.Update(tabClickedMsg{tab: tabSettings})
	if m.top().Kind() != kindProjects || m.dialog == nil {
		t.Errorf("stack = %s, dialog open = %v; a tab click got past the dialog", crumbs(m), m.dialog != nil)
	}
}

func TestFollowUpDialogStaysOpen(t *testing.T) {
	t.Parallel()
	m := newTestModel(t, Deps{})
	second := newConfirm(m.env, "Really?", "", func() (tea.Cmd, error) { return nil, nil })
	first := newDialog(m.env, "First", lineField("A", ""))
	first.onSubmit = func(dialogResult) (tea.Cmd, error) { return m.openDialog(second), nil }
	m.openDialog(first)
	m.Update(keyEnter)
	if m.dialog != second {
		t.Error("the dialog opened by a submit handler was closed with the first one")
	}
}

func TestShortTerminalKeepsHeaderAndFooter(t *testing.T) {
	t.Parallel()
	m := newTestModel(t, Deps{})
	tall := &fakeScreen{kind: kindBoard, crumb: "PROJ"}
	stackOf(m, tall)
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 3}) // header, gap and footer leave no body rows
	view := m.View().Content
	if lines := strings.Count(view, "\n") + 1; lines > 3 {
		t.Errorf("view has %d lines in a 3-line terminal:\n%s", lines, view)
	}
	if strings.Contains(view, "fake PROJ") || !strings.Contains(view, appName) {
		t.Errorf("want the header and no body, got:\n%s", view)
	}
}

func TestReloadErrorShowsMessage(t *testing.T) {
	t.Parallel()
	m := newTestModel(t, Deps{})
	s := &fakeScreen{kind: kindBoard, crumb: "PROJ", reloadErr: errors.New("tasks row \"PROJ-3\": invalid status")}
	stackOf(m, s)
	m.Update(dataChangedMsg{})
	if m.top() != s || !m.statusErr || !strings.Contains(m.status, "PROJ-3") {
		t.Errorf("stack = %s, status = %q (err %v); want the error shown and the screen kept", crumbs(m), m.status, m.statusErr)
	}
}

func TestDeletedElsewhereGoesBack(t *testing.T) {
	t.Parallel()
	m := newTestModel(t, Deps{})
	notFound := fmt.Errorf("task %q: %w", "PROJ-2", tracker.ErrNotFound)
	board := &fakeScreen{kind: kindBoard, crumb: "PROJ"}
	task := &fakeScreen{kind: kindTask, crumb: "PROJ-2", unsaved: true, reloadErr: notFound}
	stackOf(m, board, task)
	m.openDialog(newDialog(m.env, "Add comment", textField("Body", "")))

	m.Update(dataChangedMsg{})
	if m.top() != board {
		t.Fatalf("stack = %s, want back on the board", crumbs(m))
	}
	if board.reloads != 1 {
		t.Errorf("board reloads = %d, want 1", board.reloads)
	}
	if m.dialog != nil {
		t.Error("the deleted task's dialog is still open")
	}
	if !m.statusErr || !strings.Contains(m.status, "PROJ-2 was deleted") {
		t.Errorf("status = %q, want it to say PROJ-2 was deleted", m.status)
	}

	// The project goes too: back to Projects, which never pops.
	board.reloadErr = fmt.Errorf("project %q: %w", "PROJ", tracker.ErrNotFound)
	m.Update(dataChangedMsg{})
	if len(m.stack) != 1 || !strings.Contains(m.status, "PROJ was deleted") {
		t.Errorf("stack = %s, status = %q; want Projects and a message", crumbs(m), m.status)
	}
}

func TestDeletedMessageKeptWhenScreenBelowFails(t *testing.T) {
	t.Parallel()
	m := newTestModel(t, Deps{})
	board := &fakeScreen{kind: kindBoard, crumb: "PROJ", reloadErr: errors.New("tasks row \"PROJ-3\": invalid status")}
	task := &fakeScreen{kind: kindTask, crumb: "PROJ-2", reloadErr: fmt.Errorf("task: %w", tracker.ErrNotFound)}
	stackOf(m, board, task)

	m.Update(dataChangedMsg{})
	if m.top() != board {
		t.Fatalf("stack = %s, want back on the board", crumbs(m))
	}
	for _, want := range []string{"PROJ-2 was deleted", "PROJ-3"} {
		if !strings.Contains(m.status, want) {
			t.Errorf("status = %q, want it to contain %q", m.status, want)
		}
	}
}

func TestClosingScreensClosesDialog(t *testing.T) {
	t.Parallel()
	m := newTestModel(t, Deps{})
	board := &fakeScreen{kind: kindBoard, crumb: "PROJ"}
	stackOf(m, board, &fakeScreen{kind: kindTask, crumb: "PROJ-1"})
	m.openDialog(newDialog(m.env, "Add comment", textField("Body", "")))

	// A screen going back by itself, such as after a delete, takes its dialog with it.
	m.back()
	if m.top() != board || m.dialog != nil {
		t.Errorf("stack = %s, dialog open = %v; want the board and no dialog", crumbs(m), m.dialog != nil)
	}

	// Going nowhere keeps the dialog.
	m.openDialog(newDialog(m.env, "Rename", lineField("Name", "")))
	m.truncate(len(m.stack) - 1)
	if m.dialog == nil {
		t.Error("the dialog closed although no screen did")
	}
}

func TestEscGoesBack(t *testing.T) {
	t.Parallel()
	m := newTestModel(t, Deps{})
	board := &fakeScreen{kind: kindBoard, crumb: "PROJ"}
	task := &fakeScreen{kind: kindTask, crumb: "PROJ-1", text: true}
	settings := &fakeScreen{kind: kindSettings, crumb: "Settings"}
	stackOf(m, board, task)
	m.push(settings) // s opens Settings on top

	m.Update(keyEsc)
	if m.top() != task || task.reloads != 1 {
		t.Fatalf("stack = %s, reloads = %d; want back on PROJ-1, reloaded", crumbs(m), task.reloads)
	}
	// esc works with a text field focused too.
	m.Update(keyEsc)
	m.Update(keyEsc)
	if len(m.stack) != 1 {
		t.Fatalf("stack = %s, want Projects", crumbs(m))
	}
	// On Projects esc does nothing.
	m.Update(keyEsc)
	if len(m.stack) != 1 || m.top().Kind() != kindProjects {
		t.Errorf("stack = %s after esc on Projects", crumbs(m))
	}
}

func TestLeavingUnsavedScreenAsks(t *testing.T) {
	t.Parallel()
	m := newTestModel(t, Deps{})
	board := &fakeScreen{kind: kindBoard, crumb: "PROJ"}
	task := &fakeScreen{kind: kindTask, crumb: "PROJ-1", unsaved: true}
	stackOf(m, board, task)

	for _, leave := range []tea.Msg{keyEsc, tabClickedMsg{tab: tabProjects}, tabClickedMsg{tab: tabBoard}} {
		m.Update(leave)
		if m.dialog == nil || m.dialog.title != "Discard unsaved changes?" {
			t.Fatalf("%v: no discard question", leave)
		}
		m.Update(keyRune('n'))
		if m.dialog != nil || m.top() != task {
			t.Fatalf("%v then n: stack = %s, dialog = %v; want to stay", leave, crumbs(m), m.dialog != nil)
		}
	}

	m.Update(keyEsc)
	m.Update(keyCtrl('s'))
	if m.dialog == nil || m.top() != task {
		t.Fatalf("ctrl+s: stack = %s, dialog = %v; want the question still open", crumbs(m), m.dialog != nil)
	}
	m.Update(keyEsc)

	m.Update(tabClickedMsg{tab: tabProjects})
	m.Update(keyRune('y'))
	if len(m.stack) != 1 {
		t.Errorf("stack = %s after discarding, want Projects", crumbs(m))
	}
}

func TestSettingsOpensOnTop(t *testing.T) {
	t.Parallel()
	m := newTestModel(t, Deps{})
	board := &fakeScreen{kind: kindBoard, crumb: "PROJ"}
	stackOf(m, board)

	m.Update(keyRune('s'))
	if m.top().Kind() != kindSettings || len(m.stack) != 3 {
		t.Fatalf("stack = %s, want Settings on top of the board", crumbs(m))
	}
	m.Update(keyRune('s'))
	m.Update(tabClickedMsg{tab: tabSettings})
	if len(m.stack) != 3 {
		t.Errorf("stack = %s; Settings opened twice", crumbs(m))
	}
	m.Update(keyEsc)
	if m.top() != board {
		t.Errorf("stack = %s, want back on the board", crumbs(m))
	}
}

func TestTabs(t *testing.T) {
	t.Parallel()
	m := newTestModel(t, Deps{})

	// [Board] does nothing while no project is open.
	m.Update(tabClickedMsg{tab: tabSettings})
	m.Update(tabClickedMsg{tab: tabBoard})
	if m.top().Kind() != kindSettings {
		t.Fatalf("stack = %s; [Board] did something with no project open", crumbs(m))
	}

	board := &fakeScreen{kind: kindBoard, crumb: "PROJ"}
	task := &fakeScreen{kind: kindTask, crumb: "PROJ-1"}
	stackOf(m, board, task)
	m.Update(tabClickedMsg{tab: tabSettings})
	m.Update(tabClickedMsg{tab: tabBoard})
	if m.top() != board {
		t.Fatalf("stack = %s, [Board] should return to the board", crumbs(m))
	}
	m.Update(tabClickedMsg{tab: tabProjects})
	if len(m.stack) != 1 {
		t.Errorf("stack = %s, [Projects] should return to the start", crumbs(m))
	}
}

func TestTabClickWithMouse(t *testing.T) {
	t.Parallel()
	m := newTestModel(t, Deps{})
	x, y := zonePos(t, m, tabZone(tabSettings))
	m.Update(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
	if m.top().Kind() != kindSettings {
		t.Errorf("stack = %s after clicking [Settings]", crumbs(m))
	}
}

func TestHeaderShowsBreadcrumbAndTabs(t *testing.T) {
	t.Parallel()
	m := newTestModel(t, Deps{})
	stackOf(m, &fakeScreen{kind: kindBoard, crumb: "PROJ"}, &fakeScreen{kind: kindTask, crumb: "PROJ-1"})
	header, _, _ := strings.Cut(m.View().Content, "\n")
	for _, want := range []string{appName, "Projects › PROJ › PROJ-1", tabProjects, tabBoard, tabSettings} {
		if !strings.Contains(header, want) {
			t.Errorf("header %q is missing %q", header, want)
		}
	}
}

func TestQuit(t *testing.T) {
	t.Parallel()
	t.Run("q without unsaved changes", func(t *testing.T) {
		m := newTestModel(t, Deps{})
		if _, cmd := m.Update(keyRune('q')); !isQuit(cmd) {
			t.Error("q didn't quit")
		}
	})
	t.Run("ctrl+c with a text field focused", func(t *testing.T) {
		m := newTestModel(t, Deps{})
		stackOf(m, &fakeScreen{kind: kindTask, crumb: "PROJ-1", text: true})
		if _, cmd := m.Update(keyCtrl('c')); !isQuit(cmd) {
			t.Error("ctrl+c didn't quit")
		}
	})
	t.Run("unsaved: asks, n stays, y quits", func(t *testing.T) {
		m := newTestModel(t, Deps{})
		stackOf(m, &fakeScreen{kind: kindTask, crumb: "PROJ-1", unsaved: true})
		if _, cmd := m.Update(keyRune('q')); isQuit(cmd) {
			t.Fatal("q quit with unsaved changes")
		}
		if m.dialog == nil || m.dialog.title != "Discard unsaved changes and quit?" {
			t.Fatal("no quit question")
		}
		m.Update(keyRune('n'))
		if m.dialog != nil {
			t.Fatal("n didn't close the question")
		}
		m.Update(keyCtrl('c'))
		if _, cmd := m.Update(keyRune('y')); !isQuit(cmd) {
			t.Error("y didn't quit")
		}
	})
	t.Run("unsaved: n brings back the open dialog", func(t *testing.T) {
		m := newTestModel(t, Deps{})
		stackOf(m, &fakeScreen{kind: kindTask, crumb: "PROJ-1", unsaved: true})
		comment := newDialog(m.env, "Add comment", textField("Body", ""))
		m.openDialog(comment)
		m.Update(keyRune('h'))
		m.Update(keyRune('i'))

		m.Update(keyCtrl('c'))
		if m.dialog == nil || m.dialog.id != quitDialogID {
			t.Fatal("ctrl+c didn't ask before quitting")
		}
		// The terminal reports a light background while the question is open.
		m.Update(tea.BackgroundColorMsg{Color: lightBackground{}})
		_, cmd := m.Update(keyRune('n'))
		if m.dialog != comment || comment.fields[0].value() != "hi" {
			t.Fatal("after n the comment dialog is gone or lost its text")
		}
		if !reflect.DeepEqual(comment.fields[0].area.Styles(), textarea.DefaultStyles(false)) {
			t.Error("the restored dialog kept its dark styles")
		}
		if cmd == nil || !comment.fields[0].area.Focused() {
			t.Error("the restored dialog's field isn't focused with a running cursor")
		}
	})
	t.Run("unsaved: ctrl+c twice quits", func(t *testing.T) {
		m := newTestModel(t, Deps{})
		stackOf(m, &fakeScreen{kind: kindTask, crumb: "PROJ-1", unsaved: true})
		if _, cmd := m.Update(keyCtrl('c')); isQuit(cmd) {
			t.Fatal("ctrl+c quit with unsaved changes")
		}
		if _, cmd := m.Update(keyCtrl('c')); !isQuit(cmd) {
			t.Error("ctrl+c in the quit question didn't quit")
		}
	})
}

func TestStartupUpdateCheck(t *testing.T) {
	t.Parallel()
	newer := update.Result{Latest: "v1.2.0", URL: "https://example.test/r/v1.2.0", Newer: true}
	tests := []struct {
		name       string
		enabled    bool
		checker    *fakeChecker
		wantCalls  int
		wantBanner bool
	}{
		{"newer release shows the banner", true, &fakeChecker{res: newer}, 1, true},
		{"up to date stays silent", true, &fakeChecker{res: update.Result{Latest: "v1.0.0"}}, 1, false},
		{"error stays silent", true, &fakeChecker{err: errors.New("offline")}, 1, false},
		{"not configured stays silent", true, &fakeChecker{err: update.ErrNotConfigured}, 1, false},
		{"turned off", false, &fakeChecker{res: newer}, 0, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := newTestModel(t, Deps{Checker: tt.checker, Startup: config.Settings{CheckUpdatesOnStartup: tt.enabled}})
			runBatch(m, m.Init())
			if tt.checker.calls != tt.wantCalls {
				t.Fatalf("checker calls = %d, want %d", tt.checker.calls, tt.wantCalls)
			}
			if m.status != "" {
				t.Errorf("status = %q, want none", m.status)
			}
			view := m.View().Content
			if got := strings.Contains(view, "Update available: v1.2.0"); got != tt.wantBanner {
				t.Errorf("banner shown = %v, want %v", got, tt.wantBanner)
			}
			if tt.wantBanner && !strings.Contains(view, newer.URL) {
				t.Error("the banner doesn't show the release URL")
			}
		})
	}
}

func TestManualUpdateResultReachesScreen(t *testing.T) {
	t.Parallel()
	m := newTestModel(t, Deps{})
	s := &fakeScreen{kind: kindSettings, crumb: "Settings"}
	stackOf(m, s)
	msg := updateResultMsg{err: errors.New("offline")}
	m.Update(msg)
	if len(s.msgs) != 1 || s.msgs[0].(updateResultMsg).err == nil {
		t.Errorf("screen got %v, want the result", s.msgs)
	}
}

// runBatch runs cmd, and every command of a batch, feeding the messages to m. Init's commands don't block when Deps
// has no Changes channel.
func runBatch(m *Model, cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	switch msg := cmd().(type) {
	case tea.BatchMsg:
		for _, c := range msg {
			runBatch(m, c)
		}
	case nil:
	default:
		m.Update(msg)
	}
}

func TestBackgroundColourSwitchesStyles(t *testing.T) {
	t.Parallel()
	m := newTestModel(t, Deps{})
	d := newDialog(m.env, "Edit", lineField("Title", ""), textField("Body", ""))
	m.openDialog(d)
	m.Update(tea.BackgroundColorMsg{Color: lightBackground{}})
	if m.env.styles.isDark {
		t.Error("styles are still dark on a light background")
	}
	if !reflect.DeepEqual(d.fields[0].input.Styles(), textinput.DefaultStyles(false)) {
		t.Error("the open dialog's line field kept its dark styles")
	}
	if !reflect.DeepEqual(d.fields[1].area.Styles(), textarea.DefaultStyles(false)) {
		t.Error("the open dialog's text field kept its dark styles")
	}
}

// lightBackground is a white color.Color.
type lightBackground struct{}

func (lightBackground) RGBA() (r, g, b, a uint32) { return 0xffff, 0xffff, 0xffff, 0xffff }
