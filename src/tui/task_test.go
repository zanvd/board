package tui

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"

	"charm.land/bubbles/v2/textarea"
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"

	"board/tracker"
)

// newTaskFixture creates project PROJ with one task per given status (see newBoardFixture), gives the model a comment
// author and a data folder, and opens PROJ-1 from the board.
func newTaskFixture(t *testing.T, statuses ...tracker.Status) *fixture {
	t.Helper()
	f := newBoardFixture(t, statuses...)
	f.m.env.deps.Author = "john"
	f.m.env.deps.DataDir = t.TempDir()
	f.openTask(t, "PROJ-1")
	return f
}

// openTask opens task id from the board, as enter on its card does.
func (f *fixture) openTask(t *testing.T, id string) {
	t.Helper()
	f.board().openTask(id, false)
	if ts, ok := f.m.top().(*taskScreen); !ok || ts.id != id {
		t.Fatalf("stack = %s, want %s open", crumbs(f.m), id)
	}
}

// task is the task view on top of the stack.
func (f *fixture) task() *taskScreen { return f.m.top().(*taskScreen) }

func (f *fixture) stored(t *testing.T, id string) tracker.TaskDetail {
	t.Helper()
	d, err := f.svc.Task(id)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

// updateElsewhere changes task id as another window would: a second later, followed by the watch signal.
func (f *fixture) updateElsewhere(t *testing.T, id string, change func(*tracker.TaskPatch)) {
	t.Helper()
	p := tracker.TaskPatch{BaseUpdatedAt: f.stored(t, id).Task.UpdatedAt}
	change(&p)
	f.clock.Advance(time.Second)
	if _, err := f.svc.PatchTask(id, p); err != nil {
		t.Fatal(err)
	}
	f.send(dataChangedMsg{})
}

func (f *fixture) link(t *testing.T, id string, kind tracker.LinkKind, other string) {
	t.Helper()
	if err := f.svc.AddLink(id, kind, other); err != nil {
		t.Fatal(err)
	}
}

func (f *fixture) comment(t *testing.T, id, body string) tracker.Comment {
	t.Helper()
	c, err := f.svc.AddComment(id, "bob", body)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// selectedKey is the key of the task view's selected right-pane item, or "".
func (f *fixture) selectedItem() string {
	if it, ok := f.task().selected(); ok {
		return it.key()
	}
	return ""
}

func TestTaskOpensFromBoard(t *testing.T) {
	t.Parallel()
	f := newBoardFixture(t, todo, todo)
	f.send(keyRune('j'))
	f.send(keyEnter)
	ts, ok := f.m.top().(*taskScreen)
	if !ok || ts.id != "PROJ-2" {
		t.Fatalf("stack = %s, want PROJ-2 open", crumbs(f.m))
	}
	if ts.focus != focusPane || ts.TextFocused() {
		t.Errorf("an existing task opened with focus %d, want the right pane", ts.focus)
	}
	if ts.summary.Value() != "Summary 2" || ts.status != todo || ts.Unsaved() {
		t.Errorf("summary %q, status %s, unsaved %v; want the stored task", ts.summary.Value(), ts.status, ts.Unsaved())
	}
	if v := f.view(); !strings.Contains(v, "> Summary 2") || !strings.Contains(v, "Links (0)") {
		t.Errorf("view is missing the summary or the links:\n%s", v)
	}
}

func TestTaskCreatedOpensWithFocusInDescription(t *testing.T) {
	t.Parallel()
	f := newBoardFixture(t)
	f.send(keyRune('n'))
	f.typeKeys("New")
	f.send(keyEnter)
	ts := f.task()
	if ts.focus != focusDescription || !ts.TextFocused() {
		t.Fatalf("a created task opened with focus %d, want Description", ts.focus)
	}
	f.typeKeys("qs?")
	if ts.desc.Value() != "qs?" || f.m.top() != ts || f.m.showFullHelp {
		t.Errorf("description %q, stack %s; the letters should be typed, not act as keys", ts.desc.Value(), crumbs(f.m))
	}
}

func TestTaskFocusOrder(t *testing.T) {
	t.Parallel()
	f := newTaskFixture(t, todo)
	ts := f.task()
	want := []taskFocus{focusSummary, focusStatus, focusDescription, focusPane, focusSummary}
	for _, w := range want {
		f.send(keyTab)
		if ts.focus != w {
			t.Fatalf("tab: focus %d, want %d", ts.focus, w)
		}
		if got := ts.TextFocused(); got != (w == focusSummary || w == focusDescription) {
			t.Errorf("focus %d: TextFocused = %v", w, got)
		}
	}
	for _, w := range []taskFocus{focusPane, focusDescription, focusStatus, focusSummary} {
		f.send(keyShiftTab)
		if ts.focus != w {
			t.Fatalf("shift+tab: focus %d, want %d", ts.focus, w)
		}
	}
}

func TestTaskStatusKeys(t *testing.T) {
	t.Parallel()
	f := newTaskFixture(t, todo)
	ts := f.task()
	ts.setFocus(focusStatus)
	f.send(keyRight)
	f.send(keyRight)
	if ts.status != inReview {
		t.Fatalf("status %s, want in_review", ts.status)
	}
	f.send(keyRight)
	f.send(keyRight)
	if ts.status != done {
		t.Errorf("status %s, want done at the right end", ts.status)
	}
	for range 5 {
		f.send(keyLeft)
	}
	if ts.status != todo {
		t.Errorf("status %s, want todo at the left end", ts.status)
	}
	// ←/→ only change the status while it has focus.
	ts.setFocus(focusPane)
	f.send(keyRight)
	if ts.status != todo {
		t.Errorf("→ in the right pane changed the status to %s", ts.status)
	}
}

func TestTaskSave(t *testing.T) {
	t.Parallel()
	f := newTaskFixture(t, todo, inProgress)
	ts := f.task()
	ts.setFocus(focusStatus)
	f.send(keyRight)
	ts.setFocus(focusDescription)
	f.typeKeys("Line one")
	f.send(keyEnter)
	f.typeKeys("Line two")
	ts.setFocus(focusSummary)
	f.typeKeys(" edited")
	if !ts.Unsaved() || !strings.Contains(f.view(), "Unsaved changes") {
		t.Fatal("the edits don't show as unsaved")
	}
	if got := f.stored(t, "PROJ-1").Task.Summary; got != "Summary 1" {
		t.Fatalf("stored summary %q before saving", got)
	}

	f.send(keyCtrl('s')) // works with a text field focused
	got := f.stored(t, "PROJ-1").Task
	if got.Summary != "Summary 1 edited" || got.Description != "Line one\nLine two" || got.Status != inProgress {
		t.Errorf("stored %q %q %s, want the draft", got.Summary, got.Description, got.Status)
	}
	if ts.Unsaved() || strings.Contains(f.view(), "Unsaved changes") {
		t.Error("still unsaved after saving")
	}
	if f.m.status != "Saved PROJ-1" || f.m.statusErr {
		t.Errorf("status = %q", f.m.status)
	}
	// A status change moves the card to the end of its new column.
	f.send(keyEsc)
	if got, want := f.columns(t), "todo: in_progress:PROJ-2,PROJ-1 in_review: done:"; got != want {
		t.Errorf("columns = %s, want %s", got, want)
	}
	if f.sel() != "PROJ-1" {
		t.Errorf("the board selected %s, want PROJ-1", f.sel())
	}
}

func TestTaskSaveShowsTheSavedLinksAndCommentsWithoutReadingThemBack(t *testing.T) {
	t.Parallel()
	f := newTaskFixture(t, todo, todo)
	ts := f.task()
	// Added elsewhere, with no watch signal yet, so the right pane doesn't list them yet.
	f.link(t, "PROJ-1", tracker.LinkBlocks, "PROJ-2")
	c := f.comment(t, "PROJ-1", "Hello")
	if len(ts.items) != 0 {
		t.Fatalf("the pane lists %d items before the save", len(ts.items))
	}
	ts.setFocus(focusSummary)
	f.typeKeys("!")

	// PatchTask's transaction ends with the save, so any store call after it is a read-back.
	var saved bool
	var after []string
	f.store.FailOn(func(op, arg string) error {
		if saved {
			after = append(after, op+" "+arg)
		}
		saved = saved || op == "SaveTask"
		return nil
	})
	f.send(keyCtrl('s'))
	f.store.FailOn(nil)
	if !saved || len(after) != 0 {
		t.Errorf("saved %v, store calls after the save %q; want a save and nothing read back", saved, after)
	}
	if f.m.status != "Saved PROJ-1" || f.m.statusErr {
		t.Errorf("status = %q", f.m.status)
	}
	var keys []string
	for _, it := range ts.items {
		keys = append(keys, it.key())
	}
	want := []string{paneItem{isLink: true, link: f.stored(t, "PROJ-1").Links[0]}.key(), paneItem{comment: c}.key()}
	if !reflect.DeepEqual(keys, want) {
		t.Errorf("pane items %q, want %q", keys, want)
	}
}

func TestTaskCommandLettersAreTypedInTextFields(t *testing.T) {
	t.Parallel()
	f := newTaskFixture(t, todo, todo)
	f.link(t, "PROJ-1", tracker.LinkBlocks, "PROJ-2")
	f.comment(t, "PROJ-1", "Hello")
	f.send(dataChangedMsg{})
	ts := f.task()
	for _, focus := range []taskFocus{focusSummary, focusDescription} {
		ts.setFocus(focus)
		f.typeKeys("acexjk")
		f.send(keyEnter)
		if f.m.dialog != nil || f.m.top() != ts {
			t.Fatalf("focus %d: typing opened %v, stack %s", focus, f.m.dialog, crumbs(f.m))
		}
	}
	if ts.summary.Value() != "Summary 1acexjk" || ts.desc.Value() != "acexjk\n" {
		t.Errorf("summary %q, description %q; want the letters typed", ts.summary.Value(), ts.desc.Value())
	}
	if d := f.stored(t, "PROJ-1"); len(d.Links) != 1 || len(d.Task.Comments) != 1 {
		t.Errorf("typing removed a link or comment: %d links, %d comments", len(d.Links), len(d.Task.Comments))
	}
}

func TestTaskRefreshWhileTypingKeepsTheSummary(t *testing.T) {
	t.Parallel()
	// A space alone is no unsaved change, since saving trims it, but a refresh must not take it away.
	tests := []struct {
		name string
		home bool // type at the start of the summary
		want string
	}{
		{"at the end", false, "Summary 1 more"},
		{"at the start", true, " moreSummary 1"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newTaskFixture(t, todo, todo)
			ts := f.task()
			ts.setFocus(focusSummary)
			if tt.home {
				f.send(tea.KeyPressMsg{Code: tea.KeyHome})
			}
			f.typeKeys(" ")
			f.comment(t, "PROJ-2", "unrelated") // any commit sends the watch signal
			f.send(dataChangedMsg{})
			f.typeKeys("more")
			if got := ts.summary.Value(); got != tt.want {
				t.Errorf("summary %q after a refresh while typing, want %q", got, tt.want)
			}
		})
	}
}

func TestTaskSaveWithoutUnsavedChangesShowsStoredValues(t *testing.T) {
	t.Parallel()
	f := newTaskFixture(t, todo)
	ts := f.task()
	ts.setFocus(focusSummary)
	f.typeKeys("!")
	f.updateElsewhere(t, "PROJ-1", func(p *tracker.TaskPatch) { p.Description = new("theirs") })
	f.send(tea.KeyPressMsg{Code: tea.KeyBackspace}) // the draft equals its base again
	if ts.Unsaved() {
		t.Fatal("the draft is unsaved after undoing the edit")
	}
	f.send(keyCtrl('s'))
	if f.m.dialog != nil {
		t.Fatalf("ctrl+s with nothing to save opened %q", f.m.dialog.title)
	}
	if ts.desc.Value() != "theirs" || ts.changedElsewhere() || strings.Contains(f.view(), "Changed in another window") {
		t.Errorf("description %q; want the stored values shown without the note", ts.desc.Value())
	}
	if got := f.stored(t, "PROJ-1").Task.Description; got != "theirs" {
		t.Errorf("stored description %q, want the other window's change kept", got)
	}
}

func TestTaskSummarySpacesAreNoChange(t *testing.T) {
	t.Parallel()
	f := newTaskFixture(t, todo)
	ts := f.task()
	ts.setFocus(focusSummary)
	f.typeKeys("  ")
	if ts.Unsaved() {
		t.Error("trailing spaces count as an unsaved change, but saving trims them")
	}
}

func TestTaskSaveRejectsEmptySummary(t *testing.T) {
	t.Parallel()
	f := newTaskFixture(t, todo)
	ts := f.task()
	ts.setFocus(focusSummary)
	f.send(keyCtrl('u')) // deletes everything before the cursor
	ts.setFocus(focusPane)
	f.send(keyCtrl('s'))
	if !f.m.statusErr || !strings.Contains(f.m.status, "summary must not be empty") {
		t.Errorf("status = %q, want the empty summary error", f.m.status)
	}
	if ts.focus != focusSummary {
		t.Errorf("focus %d, want Summary", ts.focus)
	}
	if got := f.stored(t, "PROJ-1").Task.Summary; got != "Summary 1" {
		t.Errorf("stored summary %q", got)
	}
}

func TestTaskDescriptionWithTabsIsNotAChange(t *testing.T) {
	t.Parallel()
	f := newBoardFixture(t)
	const desc = "a\tb\r\nc"
	if _, err := f.svc.CreateTask("PROJ", tracker.NewTask{Summary: "Tabs", Description: desc, Status: todo}); err != nil {
		t.Fatal(err)
	}
	f.send(dataChangedMsg{})
	f.m.env.deps.DataDir = t.TempDir()
	f.openTask(t, "PROJ-1")
	ts := f.task()
	if ts.Unsaved() {
		t.Fatalf("the task opens with unsaved changes; the field shows %q", ts.desc.Value())
	}
	ts.setFocus(focusStatus)
	f.send(keyRight)
	f.send(keyCtrl('s'))
	if got := f.stored(t, "PROJ-1").Task; got.Description != desc || got.Status != inProgress {
		t.Errorf("stored description %q, status %s; want the description unchanged", got.Description, got.Status)
	}
}

func TestTaskConflictDialog(t *testing.T) {
	t.Parallel()
	// setup opens PROJ-1, adds " mine" to its summary, and changes its description in another window.
	setup := func(t *testing.T) (*fixture, *taskScreen) {
		f := newTaskFixture(t, todo)
		ts := f.task()
		ts.setFocus(focusSummary)
		f.typeKeys(" mine")
		ts.setFocus(focusPane)
		f.updateElsewhere(t, "PROJ-1", func(p *tracker.TaskPatch) { p.Description = new("theirs") })
		if ts.summary.Value() != "Summary 1 mine" || ts.desc.Value() != "" {
			t.Fatalf("the refresh changed the draft: %q %q", ts.summary.Value(), ts.desc.Value())
		}
		if !strings.Contains(f.view(), "Changed in another window") {
			t.Fatal("no 'changed in another window' note")
		}
		f.send(keyCtrl('s'))
		d := f.m.dialog
		if d == nil || d.title != "PROJ-1 changed in another window" {
			t.Fatalf("dialog = %v, want the conflict dialog", d)
		}
		if b, _ := d.focusedButton(); b.label != "Cancel" {
			t.Errorf("focus on %q, want Cancel", b.label)
		}
		return f, ts
	}

	t.Run("overwrite", func(t *testing.T) {
		f, ts := setup(t)
		f.send(keyTab) // from Cancel round to Overwrite
		f.send(keyEnter)
		if f.m.dialog != nil {
			t.Fatalf("the dialog is still open: %s", f.m.dialog.err)
		}
		got := f.stored(t, "PROJ-1").Task
		if got.Summary != "Summary 1 mine" || got.Description != "" {
			t.Errorf("stored %q %q, want the draft saved over the other version", got.Summary, got.Description)
		}
		if ts.Unsaved() || ts.changedElsewhere() {
			t.Errorf("unsaved %v, changed elsewhere %v after overwriting", ts.Unsaved(), ts.changedElsewhere())
		}
	})
	t.Run("reload", func(t *testing.T) {
		f, ts := setup(t)
		f.send(keyShiftTab) // from Cancel back to Reload
		f.send(keyEnter)
		got := f.stored(t, "PROJ-1").Task
		if got.Summary != "Summary 1" || got.Description != "theirs" {
			t.Errorf("stored %q %q, want the other version kept", got.Summary, got.Description)
		}
		if ts.summary.Value() != "Summary 1" || ts.desc.Value() != "theirs" || ts.Unsaved() || ts.changedElsewhere() {
			t.Errorf("draft %q %q, unsaved %v; want the stored task", ts.summary.Value(), ts.desc.Value(), ts.Unsaved())
		}
		if strings.Contains(f.view(), "Changed in another window") {
			t.Error("the note is still shown")
		}
	})
	t.Run("cancel keeps the draft and asks again", func(t *testing.T) {
		f, ts := setup(t)
		f.send(keyEnter)
		if f.m.dialog != nil {
			t.Fatal("cancel didn't close the dialog")
		}
		if ts.summary.Value() != "Summary 1 mine" || !ts.Unsaved() {
			t.Errorf("draft %q, unsaved %v; want it kept", ts.summary.Value(), ts.Unsaved())
		}
		if got := f.stored(t, "PROJ-1").Task.Summary; got != "Summary 1" {
			t.Errorf("stored summary %q, want nothing saved", got)
		}
		f.send(keyCtrl('s'))
		if f.m.dialog == nil || !strings.Contains(f.m.dialog.title, "changed in another window") {
			t.Error("the next save didn't ask again")
		}
	})
	t.Run("ctrl+s in the dialog does nothing", func(t *testing.T) {
		f, _ := setup(t)
		f.send(keyCtrl('s'))
		if f.m.dialog == nil {
			t.Fatal("ctrl+s closed the conflict dialog")
		}
		if got := f.stored(t, "PROJ-1").Task.Summary; got != "Summary 1" {
			t.Errorf("stored summary %q", got)
		}
	})
}

func TestTaskLiveRefreshWithoutUnsavedChangesShowsStoredValues(t *testing.T) {
	t.Parallel()
	f := newTaskFixture(t, todo, todo)
	ts := f.task()
	f.updateElsewhere(t, "PROJ-1", func(p *tracker.TaskPatch) {
		p.Summary, p.Description, p.Status = new("Renamed"), new("New text"), new(done)
	})
	if ts.summary.Value() != "Renamed" || ts.desc.Value() != "New text" || ts.status != done {
		t.Errorf("draft %q %q %s, want the stored values", ts.summary.Value(), ts.desc.Value(), ts.status)
	}
	if ts.Unsaved() || strings.Contains(f.view(), "Changed in another window") {
		t.Error("an adopted change shows as unsaved or as a conflict")
	}

	// Links and comments refresh too.
	f.link(t, "PROJ-2", tracker.LinkParent, "PROJ-1")
	f.comment(t, "PROJ-1", "From elsewhere")
	f.send(dataChangedMsg{})
	v := f.view()
	if !strings.Contains(v, "Child       PROJ-2") || !strings.Contains(v, "From elsewhere") {
		t.Errorf("the link or comment from another window is missing:\n%s", v)
	}
}

func TestTaskLinkAndCommentChangesKeepTheDraft(t *testing.T) {
	t.Parallel()
	f := newTaskFixture(t, todo, todo)
	ts := f.task()
	ts.setFocus(focusSummary)
	f.typeKeys(" draft")
	ts.setFocus(focusPane)

	// Every write gets a later time, so a change to UpdatedAt would make the save conflict.
	f.clock.Advance(time.Minute)
	f.send(keyRune('c'))
	f.typeKeys("A comment")
	f.send(keyCtrl('s'))
	if f.m.dialog != nil {
		t.Fatalf("the comment dialog is still open: %s", f.m.dialog.err)
	}
	f.clock.Advance(time.Minute)
	f.send(keyRune('a'))
	f.send(keyTab)
	f.typeKeys("2")
	f.send(keyEnter)
	if f.m.dialog != nil {
		t.Fatalf("the link dialog is still open: %s", f.m.dialog.err)
	}
	f.send(dataChangedMsg{}) // the watch signal for both writes
	if ts.summary.Value() != "Summary 1 draft" || !ts.Unsaved() || ts.changedElsewhere() {
		t.Fatalf("draft %q, unsaved %v, changed elsewhere %v; want the draft kept", ts.summary.Value(), ts.Unsaved(), ts.changedElsewhere())
	}

	f.clock.Advance(time.Minute)
	f.send(keyCtrl('s'))
	if f.m.dialog != nil {
		t.Fatalf("saving after a link and a comment opened %q", f.m.dialog.title)
	}
	d := f.stored(t, "PROJ-1")
	if d.Task.Summary != "Summary 1 draft" || len(d.Task.Comments) != 1 || len(d.Links) != 1 {
		t.Errorf("stored %q with %d comments and %d links", d.Task.Summary, len(d.Task.Comments), len(d.Links))
	}
}

func TestTaskLeavingWithUnsavedChangesAsks(t *testing.T) {
	t.Parallel()
	f := newTaskFixture(t, todo)
	ts := f.task()
	ts.setFocus(focusSummary)
	f.typeKeys("!")

	f.send(keyEsc)
	if f.m.dialog == nil || f.m.dialog.title != "Discard unsaved changes?" {
		t.Fatal("esc didn't ask")
	}
	f.send(keyRune('n'))
	if f.m.top() != ts || ts.summary.Value() != "Summary 1!" {
		t.Fatalf("n: stack %s, summary %q; want to stay with the draft", crumbs(f.m), ts.summary.Value())
	}
	f.send(tabClickedMsg{tab: tabBoard})
	f.send(keyRune('y'))
	if f.m.top().Kind() != kindBoard {
		t.Fatalf("stack = %s, want the board after discarding", crumbs(f.m))
	}
	if got := f.stored(t, "PROJ-1").Task.Summary; got != "Summary 1" {
		t.Errorf("stored summary %q, want the draft dropped", got)
	}

	// Without unsaved changes esc goes straight back.
	f.openTask(t, "PROJ-1")
	f.send(keyEsc)
	if f.m.dialog != nil || f.m.top().Kind() != kindBoard {
		t.Errorf("stack %s, dialog %v; want the board without a question", crumbs(f.m), f.m.dialog != nil)
	}
}

func TestTaskQuittingWithUnsavedChangesAsks(t *testing.T) {
	t.Parallel()
	f := newTaskFixture(t, todo)
	ts := f.task()
	ts.setFocus(focusStatus)
	f.send(keyRight)

	if _, cmd := f.m.Update(keyRune('q')); isQuit(cmd) {
		t.Fatal("q quit with unsaved changes")
	}
	if f.m.dialog == nil || f.m.dialog.title != "Discard unsaved changes and quit?" {
		t.Fatal("q didn't ask")
	}
	f.send(keyRune('n'))
	if f.m.dialog != nil || ts.status != inProgress {
		t.Fatal("n didn't keep the draft")
	}

	// ctrl+c works with a text field focused, and a second ctrl+c quits anyway.
	ts.setFocus(focusSummary)
	if _, cmd := f.m.Update(keyCtrl('c')); isQuit(cmd) || f.m.dialog == nil {
		t.Fatal("ctrl+c didn't ask")
	}
	if _, cmd := f.m.Update(keyCtrl('c')); !isQuit(cmd) {
		t.Error("ctrl+c in the question didn't quit")
	}
}

func TestTaskOpenLinkedTask(t *testing.T) {
	t.Parallel()
	f := newTaskFixture(t, todo, todo, todo)
	f.link(t, "PROJ-1", tracker.LinkBlocks, "PROJ-2")
	f.link(t, "PROJ-2", tracker.LinkRelated, "PROJ-3")
	f.send(dataChangedMsg{})

	f.send(keyEnter) // the first link: Blocks PROJ-2
	if crumbs(f.m) != "Projects > PROJ > PROJ-2" {
		t.Fatalf("stack = %s, want PROJ-2 in place of PROJ-1", crumbs(f.m))
	}
	if v := f.view(); !strings.Contains(v, "Blocked by  PROJ-1") {
		t.Errorf("PROJ-2 doesn't show the inverse link:\n%s", v)
	}
	if f.task().focus != focusPane {
		t.Error("the linked task didn't open with focus on the right pane")
	}

	// With the mouse: a click selects a link, and a click on the selected link opens it.
	ts := f.task()
	f.click(t, linkZone(tracker.LinkRelated, "PROJ-3"))
	if f.m.top() != ts || f.selectedItem() != linkZone(tracker.LinkRelated, "PROJ-3") {
		t.Fatalf("first click: stack %s, selected %q", crumbs(f.m), f.selectedItem())
	}
	f.click(t, linkZone(tracker.LinkRelated, "PROJ-3"))
	if crumbs(f.m) != "Projects > PROJ > PROJ-3" {
		t.Errorf("second click: stack = %s, want PROJ-3 open", crumbs(f.m))
	}

	// However many tasks were visited, esc goes back to the board.
	f.send(keyEsc)
	if f.m.top().Kind() != kindBoard {
		t.Errorf("esc: stack = %s, want the board", crumbs(f.m))
	}
}

func TestTaskOpenLinkedTaskWithUnsavedChangesAsks(t *testing.T) {
	t.Parallel()
	// setup opens PROJ-1, which blocks PROJ-2, adds "!" to its summary, and presses enter on the link.
	setup := func(t *testing.T) (*fixture, *taskScreen) {
		f := newTaskFixture(t, todo, todo)
		f.link(t, "PROJ-1", tracker.LinkBlocks, "PROJ-2")
		f.send(dataChangedMsg{})
		ts := f.task()
		ts.setFocus(focusSummary)
		f.typeKeys("!")
		ts.setFocus(focusPane)
		f.send(keyEnter)
		d := f.m.dialog
		if d == nil || d.title != "Save changes to PROJ-1?" {
			t.Fatalf("dialog = %v, want the save question", d)
		}
		if b, _ := d.focusedButton(); b.label != "Cancel" {
			t.Errorf("focus on %q, want Cancel", b.label)
		}
		return f, ts
	}

	t.Run("save", func(t *testing.T) {
		f, _ := setup(t)
		f.send(dialogButtonMsg{label: "Save"})
		if got := f.stored(t, "PROJ-1").Task.Summary; got != "Summary 1!" {
			t.Errorf("stored summary %q, want the draft saved", got)
		}
		if f.m.dialog != nil || crumbs(f.m) != "Projects > PROJ > PROJ-2" {
			t.Errorf("stack = %s, dialog %v; want PROJ-2 in place of PROJ-1", crumbs(f.m), f.m.dialog != nil)
		}
	})
	t.Run("discard", func(t *testing.T) {
		f, _ := setup(t)
		f.send(dialogButtonMsg{label: "Discard"})
		if got := f.stored(t, "PROJ-1").Task.Summary; got != "Summary 1" {
			t.Errorf("stored summary %q, want the draft dropped", got)
		}
		if f.m.dialog != nil || crumbs(f.m) != "Projects > PROJ > PROJ-2" {
			t.Errorf("stack = %s, dialog %v; want PROJ-2 in place of PROJ-1", crumbs(f.m), f.m.dialog != nil)
		}
	})
	t.Run("cancel", func(t *testing.T) {
		f, ts := setup(t)
		f.send(keyEnter) // [Cancel] has focus
		if f.m.dialog != nil || f.m.top() != ts || ts.summary.Value() != "Summary 1!" {
			t.Errorf("stack %s, summary %q; want to stay with the draft", crumbs(f.m), ts.summary.Value())
		}
	})
	t.Run("save with an empty summary stays", func(t *testing.T) {
		f, ts := setup(t)
		f.send(keyEsc)
		ts.summary.SetValue("  ")
		f.send(keyEnter)
		f.send(dialogButtonMsg{label: "Save"})
		if f.m.top() != ts || ts.focus != focusSummary || !strings.Contains(f.m.status, "Not saved") {
			t.Errorf("stack %s, focus %v, status %q; want PROJ-1 with focus on its summary",
				crumbs(f.m), ts.focus, f.m.status)
		}
	})
	t.Run("save with a conflict stays", func(t *testing.T) {
		f, ts := setup(t)
		f.send(keyEsc)
		f.updateElsewhere(t, "PROJ-1", func(p *tracker.TaskPatch) { p.Description = new("theirs") })
		f.send(keyEnter)
		f.send(dialogButtonMsg{label: "Save"})
		if f.m.top() != ts || f.m.dialog == nil || f.m.dialog.title != "PROJ-1 changed in another window" {
			t.Errorf("stack %s, dialog %v; want PROJ-1 with the conflict dialog", crumbs(f.m), f.m.dialog)
		}
	})
}

func TestTaskSaveQuestionWhenATaskIsDeletedElsewhere(t *testing.T) {
	t.Parallel()
	// setup opens PROJ-1, which blocks PROJ-2, adds "!" to its summary, and asks to open PROJ-2.
	setup := func(t *testing.T) (*fixture, *taskScreen) {
		f := newTaskFixture(t, todo, todo)
		f.link(t, "PROJ-1", tracker.LinkBlocks, "PROJ-2")
		f.send(dataChangedMsg{})
		ts := f.task()
		ts.setFocus(focusSummary)
		f.typeKeys("!")
		ts.setFocus(focusPane)
		f.send(keyEnter)
		if f.m.dialog == nil || f.m.dialog.title != "Save changes to PROJ-1?" {
			t.Fatalf("dialog = %v, want the save question", f.m.dialog)
		}
		return f, ts
	}

	for _, button := range []string{"Save", "Discard"} {
		t.Run(button+" after the linked task is gone", func(t *testing.T) {
			f, ts := setup(t)
			if err := f.svc.DeleteTask("PROJ-2"); err != nil {
				t.Fatal(err)
			}
			f.send(dialogButtonMsg{label: button})
			if f.m.dialog != nil || f.m.top() != ts {
				t.Fatalf("stack = %s, dialog %v; want PROJ-1 still open", crumbs(f.m), f.m.dialog != nil)
			}
			if !strings.Contains(f.m.status, "PROJ-2 no longer exists") {
				t.Errorf("status = %q", f.m.status)
			}
			want := map[string]string{"Save": "Summary 1!", "Discard": "Summary 1"}[button]
			if got := f.stored(t, "PROJ-1").Task.Summary; got != want {
				t.Errorf("stored summary %q, want %q", got, want)
			}
		})
	}

	t.Run("this task is deleted while the question is open", func(t *testing.T) {
		f, _ := setup(t)
		if err := f.svc.DeleteTask("PROJ-1"); err != nil {
			t.Fatal(err)
		}
		f.send(dataChangedMsg{})
		if f.m.dialog != nil || f.m.top().Kind() != kindBoard {
			t.Errorf("stack = %s, dialog %v; want the board without the question", crumbs(f.m), f.m.dialog != nil)
		}
	})

	t.Run("this task is deleted right after saving", func(t *testing.T) {
		// Nothing is read back after the save, so the next step runs. The deletion arrives with the next watch signal,
		// like any other change made elsewhere.
		f, _ := setup(t)
		f.send(dialogButtonMsg{label: "Save"})
		if got := f.stored(t, "PROJ-1").Task.Summary; got != "Summary 1!" {
			t.Errorf("stored summary %q, want the draft saved", got)
		}
		if f.m.status != "Saved PROJ-1" || f.m.statusErr {
			t.Errorf("status = %q, want Saved PROJ-1", f.m.status)
		}
		if f.m.dialog != nil || crumbs(f.m) != "Projects > PROJ > PROJ-2" {
			t.Fatalf("stack = %s, dialog %v; want PROJ-2 in place of PROJ-1", crumbs(f.m), f.m.dialog != nil)
		}
		if len(f.task().items) != 1 {
			t.Fatalf("PROJ-2's pane lists %d items, want its link to PROJ-1", len(f.task().items))
		}
		if err := f.svc.DeleteTask("PROJ-1"); err != nil {
			t.Fatal(err)
		}
		f.send(dataChangedMsg{})
		if crumbs(f.m) != "Projects > PROJ > PROJ-2" {
			t.Errorf("stack = %s, want PROJ-2 still open", crumbs(f.m))
		}
		if len(f.task().items) != 0 {
			t.Error("PROJ-2's pane still lists PROJ-1")
		}
	})
}

func TestTaskOpenLinkedTaskDeletedElsewhere(t *testing.T) {
	t.Parallel()
	f := newTaskFixture(t, todo, todo)
	f.link(t, "PROJ-1", tracker.LinkBlocks, "PROJ-2")
	f.send(dataChangedMsg{})
	if err := f.svc.DeleteTask("PROJ-2"); err != nil {
		t.Fatal(err)
	}
	f.send(keyEnter)
	if f.m.top() != f.task() || f.task().id != "PROJ-1" {
		t.Fatalf("stack = %s, want PROJ-1 on top", crumbs(f.m))
	}
	if !strings.Contains(f.m.status, "PROJ-2 no longer exists") {
		t.Errorf("status = %q", f.m.status)
	}
	if len(f.task().items) != 0 {
		t.Error("the link to the deleted task is still shown")
	}
}

func TestTaskClickInPaneFocusesIt(t *testing.T) {
	t.Parallel()
	f := newTaskFixture(t, todo, todo, todo)
	f.link(t, "PROJ-1", tracker.LinkBlocks, "PROJ-2")
	f.link(t, "PROJ-1", tracker.LinkBlocks, "PROJ-3")
	f.send(dataChangedMsg{})
	ts := f.task()
	ts.setFocus(focusSummary)
	f.click(t, linkZone(tracker.LinkBlocks, "PROJ-3"))
	if f.m.top() != ts || ts.focus != focusPane || f.selectedItem() != linkZone(tracker.LinkBlocks, "PROJ-3") {
		t.Errorf("stack %s, focus %d, selected %q; want the pane focused and the link selected", crumbs(f.m), ts.focus, f.selectedItem())
	}
}

func TestTaskAddLink(t *testing.T) {
	t.Parallel()
	f := newTaskFixture(t, todo, todo)
	f.send(keyRune('a'))
	d := f.m.dialog
	if d == nil || d.title != "Add link to PROJ-1" || d.fields[1].value() != "PROJ-" {
		t.Fatalf("dialog = %v, want the link form with PROJ- filled in", d)
	}
	for range 3 {
		f.send(keyRight) // Parent → Child → Blocks → Blocked by
	}
	f.send(keyTab)
	f.typeKeys("2")
	f.send(keyEnter)
	if f.m.dialog != nil {
		t.Fatalf("the dialog is still open: %s", f.m.dialog.err)
	}
	if got := f.stored(t, "PROJ-2").Task.Links.Blocks; len(got) != 1 || got[0] != "PROJ-1" {
		t.Errorf("PROJ-2 blocks %v, want PROJ-1", got)
	}
	if f.selectedItem() != linkZone(tracker.LinkBlockedBy, "PROJ-2") {
		t.Errorf("selected %q, want the new link", f.selectedItem())
	}
	if !strings.Contains(f.view(), "Blocked by  PROJ-2") {
		t.Error("the new link isn't shown")
	}
}

func TestTaskAddLinkErrors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		kind  int // index into the kind options
		id    string
		want  string
		setup func(*testing.T, *fixture)
	}{
		{id: "PROJ-", want: `task ID "PROJ-" must look like PROJ-12`},
		{id: "PROJ-9", want: "PROJ-9 doesn't exist"},
		{id: "PROJ-1", want: "cannot link to itself"},
		{id: "OTHER-1", want: "in another project", setup: func(t *testing.T, f *fixture) {
			if _, err := f.svc.CreateProject("OTHER", "Other"); err != nil {
				t.Fatal(err)
			}
			if _, err := f.svc.CreateTask("OTHER", tracker.NewTask{Summary: "x", Status: todo}); err != nil {
				t.Fatal(err)
			}
		}},
		{kind: 1, id: "PROJ-2", want: "would make a cycle", setup: func(t *testing.T, f *fixture) {
			f.link(t, "PROJ-1", tracker.LinkParent, "PROJ-2") // so PROJ-2 can't be PROJ-1's child
		}},
	}
	for _, tt := range tests {
		t.Run(tt.id, func(t *testing.T) {
			f := newTaskFixture(t, todo, todo)
			if tt.setup != nil {
				tt.setup(t, f)
			}
			f.send(keyRune('a'))
			for range tt.kind {
				f.send(keyRight)
			}
			f.send(keyTab)
			f.send(keyCtrl('u'))
			f.typeKeys(strings.ToLower(tt.id)) // the field uppercases it
			f.send(keyEnter)
			d := f.m.dialog
			if d == nil || !strings.Contains(d.err, tt.want) {
				t.Fatalf("dialog = %v, want an inline error containing %q", d, tt.want)
			}
			if strings.HasSuffix(d.err, ": invalid") || strings.HasSuffix(d.err, ": parent cycle") {
				t.Errorf("error %q ends in the sentinel", d.err)
			}
		})
	}
}

func TestTaskRemoveLinkDoesNotAsk(t *testing.T) {
	t.Parallel()
	f := newTaskFixture(t, todo, todo, todo)
	f.link(t, "PROJ-1", tracker.LinkBlocks, "PROJ-2")
	f.link(t, "PROJ-3", tracker.LinkBlocks, "PROJ-1")
	f.send(dataChangedMsg{})
	f.send(keyRune('x'))
	if f.m.dialog != nil {
		t.Fatal("removing a link asked")
	}
	d := f.stored(t, "PROJ-1")
	if len(d.Links) != 1 || d.Links[0].ID != "PROJ-3" {
		t.Errorf("links = %+v, want only Blocked by PROJ-3", d.Links)
	}
	// The cursor keeps its place, so the next link is selected.
	if f.selectedItem() != linkZone(tracker.LinkBlockedBy, "PROJ-3") {
		t.Errorf("selected %q", f.selectedItem())
	}
	if !strings.Contains(f.m.status, "Removed link: Blocks PROJ-2") {
		t.Errorf("status = %q", f.m.status)
	}
}

// commentHead matches the first line of a comment as the right pane shows it.
func commentHead(author string, at time.Time, edited bool) *regexp.Regexp {
	s := regexp.QuoteMeta(author + " · " + at.Local().Format(commentTime))
	if edited {
		s += ` \(edited\)`
	}
	return regexp.MustCompile(`(?m)(> |  )` + s + `\s*$`)
}

func TestTaskComments(t *testing.T) {
	t.Parallel()
	f := newTaskFixture(t, todo)
	created := f.clock.Now()

	f.send(keyRune('c'))
	if f.m.dialog == nil || f.m.dialog.title != "Add comment to PROJ-1" {
		t.Fatalf("dialog = %v", f.m.dialog)
	}
	f.send(keyCtrl('s'))
	if f.m.dialog == nil || !strings.Contains(f.m.dialog.err, "comment must not be empty") {
		t.Fatal("an empty comment wasn't refused")
	}
	f.typeKeys("First line")
	f.send(keyEnter)
	f.typeKeys("second line")
	f.send(keyCtrl('s'))
	stored := f.stored(t, "PROJ-1").Task.Comments
	if len(stored) != 1 || stored[0].Body != "First line\nsecond line" || stored[0].Author != "john" {
		t.Fatalf("comments = %+v", stored)
	}
	v := f.view()
	// Author and time, and no ID.
	if !commentHead("john", created, false).MatchString(v) || !strings.Contains(v, "second line") {
		t.Fatalf("the comment isn't shown as expected:\n%s", v)
	}

	// e edits the selected comment.
	f.clock.Advance(time.Hour)
	f.send(keyRune('e'))
	if f.m.dialog == nil || f.m.dialog.fields[0].value() != "First line\nsecond line" {
		t.Fatalf("dialog = %v, want the comment's text to edit", f.m.dialog)
	}
	f.typeKeys("!")
	f.send(keyCtrl('s'))
	if got := f.stored(t, "PROJ-1").Task.Comments[0].Body; got != "First line\nsecond line!" {
		t.Errorf("body = %q", got)
	}
	if !commentHead("john", created, true).MatchString(f.view()) {
		t.Errorf("the edited comment isn't marked (edited):\n%s", f.view())
	}

	// x asks before deleting.
	f.send(keyRune('x'))
	if f.m.dialog == nil || f.m.dialog.title != "Delete comment?" {
		t.Fatal("x didn't ask")
	}
	f.send(keyRune('n'))
	if len(f.stored(t, "PROJ-1").Task.Comments) != 1 {
		t.Fatal("n deleted the comment")
	}
	f.send(keyRune('x'))
	f.send(keyRune('y'))
	if len(f.stored(t, "PROJ-1").Task.Comments) != 0 {
		t.Error("y didn't delete the comment")
	}
	if !strings.Contains(f.view(), "No comments") {
		t.Error("the deleted comment is still shown")
	}
}

func TestTaskSecondClickOnCommentEditsIt(t *testing.T) {
	t.Parallel()
	f := newTaskFixture(t, todo, todo)
	f.link(t, "PROJ-1", tracker.LinkBlocks, "PROJ-2")
	c := f.comment(t, "PROJ-1", "Hello")
	f.send(dataChangedMsg{})
	f.click(t, commentZone(c.ID))
	if f.m.dialog != nil || f.selectedItem() != commentZone(c.ID) {
		t.Fatalf("first click: dialog %v, selected %q; want the comment selected", f.m.dialog != nil, f.selectedItem())
	}
	f.click(t, commentZone(c.ID))
	if f.m.dialog == nil || f.m.dialog.title != "Edit comment" || f.m.dialog.fields[0].value() != "Hello" {
		t.Errorf("second click: dialog = %v, want the edit dialog", f.m.dialog)
	}
}

func TestTaskEditCommentDeletedElsewhere(t *testing.T) {
	t.Parallel()
	f := newTaskFixture(t, todo)
	c := f.comment(t, "PROJ-1", "Hello")
	f.send(dataChangedMsg{})
	f.send(keyRune('e'))
	if err := f.svc.DeleteComment("PROJ-1", c.ID); err != nil {
		t.Fatal(err)
	}
	f.typeKeys("!")
	f.send(keyCtrl('s'))
	if f.m.dialog == nil || f.m.dialog.err != "the comment was deleted in another window" {
		t.Errorf("dialog = %v, want an inline error", f.m.dialog)
	}
}

func TestTaskDeletedElsewhereGoesBack(t *testing.T) {
	t.Parallel()
	f := newTaskFixture(t, todo, todo)
	ts := f.task()
	ts.setFocus(focusSummary)
	f.typeKeys("unsaved")
	if err := f.svc.DeleteTask("PROJ-1"); err != nil {
		t.Fatal(err)
	}
	f.send(dataChangedMsg{})
	if f.m.top().Kind() != kindBoard {
		t.Fatalf("stack = %s, want the board", crumbs(f.m))
	}
	if !strings.Contains(f.m.status, "PROJ-1 was deleted in another window") {
		t.Errorf("status = %q", f.m.status)
	}
}

func TestTaskDialogActionOnTaskDeletedElsewhere(t *testing.T) {
	t.Parallel()
	f := newTaskFixture(t, todo, todo)
	f.send(keyRune('c'))
	f.typeKeys("Too late")
	if err := f.svc.DeleteTask("PROJ-1"); err != nil {
		t.Fatal(err)
	}
	f.send(keyCtrl('s'))
	if f.m.dialog != nil || f.m.top().Kind() != kindBoard {
		t.Errorf("stack %s, dialog %v; want the dialog closed and the board on top", crumbs(f.m), f.m.dialog != nil)
	}
	if !strings.Contains(f.m.status, "PROJ-1 was deleted in another window") {
		t.Errorf("status = %q", f.m.status)
	}
}

func TestTaskReloadKeepsSelection(t *testing.T) {
	t.Parallel()
	f := newTaskFixture(t, todo, todo, todo, todo)
	f.link(t, "PROJ-1", tracker.LinkBlocks, "PROJ-2")
	c1 := f.comment(t, "PROJ-1", "one")
	c2 := f.comment(t, "PROJ-1", "two")
	f.send(dataChangedMsg{})
	f.send(keyRune('j'))
	if f.selectedItem() != commentZone(c1.ID) {
		t.Fatalf("selected %q, want the first comment", f.selectedItem())
	}

	// A parent link sorts first, so every item moves down one place.
	f.link(t, "PROJ-1", tracker.LinkParent, "PROJ-3")
	f.send(dataChangedMsg{})
	if f.selectedItem() != commentZone(c1.ID) {
		t.Errorf("selected %q after a link was added elsewhere, want the same comment", f.selectedItem())
	}

	// When the selected item is gone, the selection keeps its index.
	if err := f.svc.DeleteComment("PROJ-1", c1.ID); err != nil {
		t.Fatal(err)
	}
	f.send(dataChangedMsg{})
	if f.selectedItem() != commentZone(c2.ID) {
		t.Errorf("selected %q after the comment was deleted, want the next one", f.selectedItem())
	}
}

func TestTaskMouseFocus(t *testing.T) {
	t.Parallel()
	f := newTaskFixture(t, todo)
	ts := f.task()
	f.click(t, summaryZone)
	if ts.focus != focusSummary {
		t.Errorf("summary click: focus %d", ts.focus)
	}
	f.click(t, chipZone(inReview))
	if ts.focus != focusStatus || ts.status != inReview {
		t.Errorf("chip click: focus %d, status %s", ts.focus, ts.status)
	}
	f.click(t, descriptionZone)
	if ts.focus != focusDescription {
		t.Errorf("description click: focus %d", ts.focus)
	}
	f.click(t, paneZone)
	if ts.focus != focusPane {
		t.Errorf("pane click: focus %d", ts.focus)
	}
}

func TestTaskWheelScrollsPaneWithoutMovingSelection(t *testing.T) {
	t.Parallel()
	f := newTaskFixture(t, todo)
	for i := range 15 {
		f.comment(t, "PROJ-1", fmt.Sprintf("comment %d", i))
	}
	f.send(dataChangedMsg{})
	f.send(tea.WindowSizeMsg{Width: 120, Height: 20})
	ts := f.task()
	x, y := zonePos(t, f.m, paneZone)
	f.send(tea.MouseWheelMsg{X: x + 2, Y: y + 2, Button: tea.MouseWheelDown})
	f.send(tea.MouseWheelMsg{X: x + 2, Y: y + 2, Button: tea.MouseWheelDown})
	v := f.view()
	if ts.cursor != 0 || ts.offset != 2*wheelStep {
		t.Fatalf("cursor %d, offset %d; want the pane scrolled and the cursor kept", ts.cursor, ts.offset)
	}
	if strings.Contains(v, "comment 0") {
		t.Error("the first comment is still shown after scrolling down")
	}
	// The next key that moves the cursor scrolls back to it.
	f.send(keyRune('j'))
	if v := f.view(); !strings.Contains(v, "comment 1") {
		t.Errorf("the selected comment isn't shown:\n%s", v)
	}

	// Moving down keeps the selected comment in view.
	for range 14 {
		f.send(keyRune('j'))
	}
	if v := f.view(); !strings.Contains(v, "comment 14") {
		t.Errorf("the last comment isn't shown:\n%s", v)
	}
}

func TestTaskScrollingUpShowsTheGroupHeading(t *testing.T) {
	t.Parallel()
	f := newTaskFixture(t, todo, todo, todo)
	f.link(t, "PROJ-1", tracker.LinkBlocks, "PROJ-2")
	f.link(t, "PROJ-1", tracker.LinkBlocks, "PROJ-3")
	for i := range 15 {
		f.comment(t, "PROJ-1", fmt.Sprintf("comment %d", i))
	}
	f.send(dataChangedMsg{})
	f.send(tea.WindowSizeMsg{Width: 120, Height: 20})
	for range 20 {
		f.send(keyRune('j'))
		f.view()
	}
	for range 14 {
		f.send(keyRune('k'))
		f.view()
	}
	if v := f.view(); !strings.Contains(v, "> bob") || !strings.Contains(v, "Comments (15)") {
		t.Errorf("the first comment is selected but its heading isn't shown:\n%s", v)
	}
	for range 6 {
		f.send(keyRune('k'))
		f.view()
	}
	if v := f.view(); f.task().cursor != 0 || !strings.Contains(v, "Links (2)") {
		t.Errorf("the first link is selected but its heading isn't shown:\n%s", v)
	}
}

func TestTaskCursorBlinksAgainWhenShownAgain(t *testing.T) {
	t.Parallel()
	f := newTaskFixture(t, todo)
	f.task().setFocus(focusSummary)
	f.send(tabClickedMsg{tab: tabSettings}) // the tab works with a text field focused
	if f.m.top().Kind() != kindSettings {
		t.Fatalf("stack = %s, want Settings on top", crumbs(f.m))
	}
	_, cmd := f.m.Update(keyEsc)
	if f.m.top().Kind() != kindTask || cmd == nil {
		t.Errorf("stack %s, command %v; want the task view back with its cursor focused again", crumbs(f.m), cmd != nil)
	}
}

func TestTaskPanesStackBelow100Columns(t *testing.T) {
	t.Parallel()
	f := newTaskFixture(t, todo)
	if v := f.view(); !strings.Contains(v, "│ Links (0)") {
		t.Errorf("at 120 columns the panes aren't side by side:\n%s", v)
	}
	f.send(tea.WindowSizeMsg{Width: 99, Height: 40})
	v := f.view()
	if strings.Contains(v, "│ Links (0)") || !strings.Contains(v, strings.Repeat("─", 99)) {
		t.Errorf("at 99 columns the panes aren't stacked:\n%s", v)
	}
	lines := strings.Split(v, "\n")
	summary, links := -1, -1
	for i, l := range lines {
		if strings.HasPrefix(l, "Summary") && summary < 0 {
			summary = i
		}
		if strings.HasPrefix(l, "Links (0)") {
			links = i
		}
	}
	if summary < 0 || links < summary {
		t.Errorf("the right pane isn't below the left one:\n%s", v)
	}
}

// fakeEditor stands in for the external editor.
type fakeEditor struct {
	path   string // the file it was asked to edit
	before string // the file's text when the editor started
	write  string // the text it saves
	err    error  // how it exits
	remove bool   // it deletes the file, so reading and removing it fail
}

func (e *fakeEditor) Edit(path string, done func(error) tea.Msg) tea.Cmd {
	e.path = path
	return func() tea.Msg {
		b, _ := os.ReadFile(path)
		e.before = string(b)
		if e.err == nil {
			_ = os.WriteFile(path, []byte(e.write), 0o600)
		}
		if e.remove {
			_ = os.Remove(path)
		}
		return done(e.err)
	}
}

func TestTaskExternalEditor(t *testing.T) {
	t.Parallel()
	setup := func(t *testing.T, ed *fakeEditor) (*fixture, *taskScreen) {
		f := newTaskFixture(t, todo)
		f.m.env.deps.Editor = ed
		ts := f.task()
		ts.setFocus(focusDescription)
		f.typeKeys("old")
		return f, ts
	}
	// leftOver lists the files in the data folder.
	leftOver := func(t *testing.T, f *fixture) []string {
		entries, err := os.ReadDir(f.m.env.deps.DataDir)
		if err != nil {
			t.Fatal(err)
		}
		var names []string
		for _, e := range entries {
			names = append(names, e.Name())
		}
		return names
	}

	t.Run("edits the draft through a temp file in the data folder", func(t *testing.T) {
		ed := &fakeEditor{write: "new text\nsecond line\n\n"}
		f, ts := setup(t, ed)
		f.sendRun(keyCtrl('e')) // works with a text field focused
		if dir := filepath.Dir(ed.path); dir != f.m.env.deps.DataDir {
			t.Errorf("temp file in %s, want the data folder %s", dir, f.m.env.deps.DataDir)
		}
		if ok, _ := filepath.Match("description-*.md", filepath.Base(ed.path)); !ok {
			t.Errorf("temp file %s isn't named description-*.md", ed.path)
		}
		if ed.before != "old" {
			t.Errorf("the editor got %q, want the draft's description", ed.before)
		}
		if names := leftOver(t, f); len(names) != 0 {
			t.Errorf("the data folder still has %v", names)
		}
		if ts.desc.Value() != "new text\nsecond line" || !ts.Unsaved() {
			t.Errorf("description %q, unsaved %v; want the edited text without its trailing newlines", ts.desc.Value(), ts.Unsaved())
		}
		if got := f.stored(t, "PROJ-1").Task.Description; got != "" {
			t.Errorf("stored description %q, want nothing saved yet", got)
		}
	})
	t.Run("an editor error keeps the draft", func(t *testing.T) {
		ed := &fakeEditor{err: errors.New("exit status 1")}
		f, ts := setup(t, ed)
		f.sendRun(keyCtrl('e'))
		if ts.desc.Value() != "old" {
			t.Errorf("description %q, want the draft unchanged", ts.desc.Value())
		}
		if !f.m.statusErr || !strings.Contains(f.m.status, "exit status 1") {
			t.Errorf("status = %q, want the editor's error", f.m.status)
		}
		if names := leftOver(t, f); len(names) != 0 {
			t.Errorf("the data folder still has %v", names)
		}
	})
	t.Run("closing without changes changes nothing", func(t *testing.T) {
		ed := &fakeEditor{write: "Text\n"}
		f := newTaskFixture(t, todo)
		f.m.env.deps.Editor = ed
		f.updateElsewhere(t, "PROJ-1", func(p *tracker.TaskPatch) { p.Description = new("Text") })
		ts := f.task()
		if ts.desc.Value() != "Text" || ts.Unsaved() {
			t.Fatalf("description %q, unsaved %v; want the stored description", ts.desc.Value(), ts.Unsaved())
		}
		f.sendRun(keyCtrl('e'))
		if ed.before != "Text" || ts.Unsaved() {
			t.Errorf("the editor got %q; unsaved %v, want the trailing newline ignored", ed.before, ts.Unsaved())
		}
	})
	t.Run("a temp file that can't be read or removed", func(t *testing.T) {
		ed := &fakeEditor{write: "lost", remove: true}
		f, ts := setup(t, ed)
		f.sendRun(keyCtrl('e'))
		if ts.desc.Value() != "old" {
			t.Errorf("description %q, want the draft unchanged", ts.desc.Value())
		}
		if !f.m.statusErr || !strings.Contains(f.m.status, "The editor failed") ||
			!strings.Contains(f.m.status, "Couldn't remove the temp file") {
			t.Errorf("status = %q, want both errors", f.m.status)
		}
	})
	t.Run("the temp file is removed after the view closed", func(t *testing.T) {
		ed := &fakeEditor{write: "x"}
		f, _ := setup(t, ed)
		_, cmd := f.m.Update(keyCtrl('e'))
		f.m.stack = f.m.stack[:2] // the task view closes while the editor runs
		f.send(cmd())
		if names := leftOver(t, f); len(names) != 0 {
			t.Errorf("the data folder still has %v", names)
		}
	})
	t.Run("without an editor", func(t *testing.T) {
		f := newTaskFixture(t, todo)
		f.send(keyCtrl('e'))
		if !f.m.statusErr || !strings.Contains(f.m.status, "No external editor") {
			t.Errorf("status = %q", f.m.status)
		}
		if names := leftOver(t, f); len(names) != 0 {
			t.Errorf("the data folder has %v", names)
		}
	})
}

func TestEditorCommand(t *testing.T) {
	t.Parallel()
	tests := []struct {
		env  map[string]string
		want []string
	}{
		{map[string]string{"VISUAL": "code --wait", "EDITOR": "nano"}, []string{"code", "--wait", "/d/f.md"}},
		{map[string]string{"VISUAL": "  ", "EDITOR": "nano"}, []string{"nano", "/d/f.md"}},
		{map[string]string{"EDITOR": "emacs -nw"}, []string{"emacs", "-nw", "/d/f.md"}},
		{map[string]string{}, []string{"vi", "/d/f.md"}},
	}
	for _, tt := range tests {
		got := editorCmd(func(k string) string { return tt.env[k] }, "/d/f.md").Args
		if !reflect.DeepEqual(got, tt.want) {
			t.Errorf("env %v: args %q, want %q", tt.env, got, tt.want)
		}
	}
}

func TestTaskRestylesOnBackgroundChange(t *testing.T) {
	t.Parallel()
	f := newTaskFixture(t, todo)
	ts := f.task()
	f.send(tea.BackgroundColorMsg{Color: lightBackground{}})
	if !reflect.DeepEqual(ts.summary.Styles(), textinput.DefaultStyles(false)) ||
		!reflect.DeepEqual(ts.desc.Styles(), textarea.DefaultStyles(false)) {
		t.Error("the task view's fields kept their dark styles")
	}
}

func TestTaskHelpListsItsKeys(t *testing.T) {
	t.Parallel()
	tests := []struct {
		focus   taskFocus
		wantNum int
	}{
		{focusSummary, 3},     // focus, save, editor
		{focusDescription, 3}, // focus, save, editor
		{focusStatus, 6},      // focus, save, editor + status, add link, add comment
		{focusPane, 9},        // focus, save, editor + move, open, edit, remove, add link, add comment
	}
	for _, tt := range tests {
		f := newTaskFixture(t, todo)
		f.send(tea.WindowSizeMsg{Width: 200, Height: 40})
		f.task().setFocus(tt.focus)
		f.m.showFullHelp = true
		v := f.view()
		n := 0
		for _, group := range f.task().Keys().FullHelp() {
			for _, b := range group {
				n++
				if !helpShows(v, b) {
					t.Errorf("focus %d: full help is missing %q %q", tt.focus, b.Help().Key, b.Help().Desc)
				}
			}
		}
		if n != tt.wantNum {
			t.Errorf("focus %d: %d bindings, want %d", tt.focus, n, tt.wantNum)
		}
	}
}

func TestTaskLongSummaryStaysOnOneLine(t *testing.T) {
	t.Parallel()
	f := newBoardFixture(t, todo)
	long := "BEGIN " + strings.Repeat("word ", 30) + "END"
	cur := f.stored(t, "PROJ-1").Task
	if _, err := f.svc.PatchTask("PROJ-1", tracker.TaskPatch{Summary: new(long), BaseUpdatedAt: cur.UpdatedAt}); err != nil {
		t.Fatal(err)
	}
	f.openTask(t, "PROJ-1")
	v := f.view()
	if !strings.Contains(v, "END") || strings.Contains(v, "BEGIN") {
		t.Errorf("the summary field should show the end of the summary, where the cursor is, and only that:\n%s", v)
	}
}

func TestErrTextDropsTheSentinels(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		err  error
		want string
	}{
		{fmt.Errorf("summary must not be empty: %w", tracker.ErrInvalid), "summary must not be empty"},
		{fmt.Errorf("tasks row: bad: %w: %w", tracker.ErrInvalid, tracker.ErrCorrupt), "tasks row: bad"},
	} {
		if got := errText(tc.err); got != tc.want {
			t.Errorf("errText(%q) = %q, want %q", tc.err, got, tc.want)
		}
	}
}
