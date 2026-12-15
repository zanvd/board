package tui

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"board/tracker"
)

var (
	keyUp         = tea.KeyPressMsg{Code: tea.KeyUp}
	keyDown       = tea.KeyPressMsg{Code: tea.KeyDown}
	keyShiftLeft  = tea.KeyPressMsg{Code: tea.KeyLeft, Mod: tea.ModShift}
	keyShiftRight = tea.KeyPressMsg{Code: tea.KeyRight, Mod: tea.ModShift}
	keyShiftUp    = tea.KeyPressMsg{Code: tea.KeyUp, Mod: tea.ModShift}
	keyShiftDown  = tea.KeyPressMsg{Code: tea.KeyDown, Mod: tea.ModShift}
)

const (
	todo       = tracker.StatusTodo
	inProgress = tracker.StatusInProgress
	inReview   = tracker.StatusInReview
	done       = tracker.StatusDone
)

// newBoardFixture creates project PROJ with one task per given status, in order, so the tasks are PROJ-1, PROJ-2, ...
// with the summary "Summary <n>". Then it opens the board.
func newBoardFixture(t *testing.T, statuses ...tracker.Status) *fixture {
	t.Helper()
	f := newFixture(t, "PROJ")
	for i, st := range statuses {
		if _, err := f.svc.CreateTask("PROJ", tracker.NewTask{Summary: fmt.Sprintf("Summary %d", i+1), Status: st}); err != nil {
			t.Fatal(err)
		}
	}
	f.send(keyEnter)
	if f.m.top().Kind() != kindBoard {
		t.Fatalf("stack = %s, want the board on top", crumbs(f.m))
	}
	return f
}

func (f *fixture) board() *boardScreen {
	for _, s := range slices.Backward(f.m.stack) {
		if b, ok := s.(*boardScreen); ok {
			return b
		}
	}
	return nil
}

// sel is the selected task's ID, or "" with the column's status when the selected column is empty.
func (f *fixture) sel() string {
	b := f.board()
	if t, ok := b.selected(); ok {
		return t.ID
	}
	return "empty " + string(b.board.Columns[b.col].Status)
}

// columns lists the task IDs of each column as stored, as "todo: PROJ-1 PROJ-2 | in_progress: ...".
func (f *fixture) columns(t *testing.T) string {
	t.Helper()
	bd, err := f.svc.Board("PROJ")
	if err != nil {
		t.Fatal(err)
	}
	parts := make([]string, len(bd.Columns))
	for i, c := range bd.Columns {
		ids := make([]string, len(c.Tasks))
		for j, tk := range c.Tasks {
			ids[j] = tk.ID
		}
		parts[i] = string(c.Status) + ":" + strings.Join(ids, ",")
	}
	return strings.Join(parts, " ")
}

// press and release the left button at the top-left cell of each zone.
func (f *fixture) drag(t *testing.T, fromZone, toZone string) {
	t.Helper()
	x, y := zonePos(t, f.m, fromZone)
	tx, ty := zonePos(t, f.m, toZone)
	f.send(tea.MouseClickMsg{X: x + 1, Y: y + 1, Button: tea.MouseLeft})
	f.send(tea.MouseReleaseMsg{X: tx + 1, Y: ty + 1, Button: tea.MouseLeft})
}

func TestBoardShowsColumnsAndCards(t *testing.T) {
	t.Parallel()
	f := newBoardFixture(t, todo, todo, inProgress, done)
	v := f.view()
	for _, want := range []string{"To Do 2", "In Progress 1", "In Review 0", "Done 1", "PROJ-1", "Summary 1", "PROJ-4", "No tasks"} {
		if !strings.Contains(v, want) {
			t.Errorf("the board is missing %q:\n%s", want, v)
		}
	}
	if !strings.Contains(v, "Projects › PROJ") {
		t.Errorf("the breadcrumb doesn't name the project:\n%s", v)
	}
	for line := range strings.SplitSeq(v, "\n") {
		if w := lipgloss.Width(line); w > 120 {
			t.Errorf("line is %d cells wide, over the 120 available: %q", w, line)
		}
	}
}

func TestBoardTooSmall(t *testing.T) {
	t.Parallel()
	f := newBoardFixture(t, todo)
	f.send(tea.WindowSizeMsg{Width: 59, Height: 30})
	if v := f.view(); !strings.Contains(v, "Terminal too small") || strings.Contains(v, "PROJ-1") {
		t.Errorf("at 59 columns the board isn't replaced by the message:\n%s", v)
	}
	f.send(tea.WindowSizeMsg{Width: 60, Height: 30})
	v := f.view()
	if !strings.Contains(v, "In Progre… 0") {
		t.Errorf("a narrow column header doesn't keep its count:\n%s", v)
	}
	if strings.Contains(v, "Terminal too small") || !strings.Contains(v, "PROJ-1") {
		t.Errorf("at 60 columns the board isn't shown:\n%s", v)
	}
	for line := range strings.SplitSeq(v, "\n") {
		if w := lipgloss.Width(line); w > 60 {
			t.Errorf("line is %d cells wide, over the 60 available: %q", w, line)
		}
	}
}

func TestBoardCardWrapsSummaryToTwoLines(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "PROJ")
	long := "alpha bravo charlie delta echo foxtrot golf hotel india juliet kilo lima mike november oscar papa"
	if _, err := f.svc.CreateTask("PROJ", tracker.NewTask{Summary: long, Status: todo}); err != nil {
		t.Fatal(err)
	}
	f.send(keyEnter)
	v := f.view()
	if !strings.Contains(v, "alpha bravo") || !strings.Contains(v, "…") || strings.Contains(v, "papa") {
		t.Errorf("the summary isn't wrapped to two lines and cut off with …:\n%s", v)
	}
}

func TestWrapText(t *testing.T) {
	t.Parallel()
	tests := []struct {
		s    string
		w, n int
		want []string
	}{
		{"short", 10, 2, []string{"short"}},
		{"one two three", 7, 2, []string{"one two", "three"}},
		{"one two three four", 7, 2, []string{"one two", "three…"}},
		{"one two three fourteen", 7, 2, []string{"one two", "three…"}},
		{"abcdefghij", 4, 2, []string{"abcd", "efg…"}},
		{"abcdefgh", 4, 2, []string{"abcd", "efgh"}},
		{"  spaced   out  ", 20, 2, []string{"spaced out"}},
		{"日本語テキスト", 4, 2, []string{"日本", "語…"}},
		{"日本", 1, 2, []string{"日", "本"}},
		{"", 5, 2, nil},
	}
	for _, tt := range tests {
		got := wrapText(tt.s, tt.w, tt.n)
		if !slices.Equal(got, tt.want) {
			t.Errorf("wrapText(%q, %d, %d) = %q, want %q", tt.s, tt.w, tt.n, got, tt.want)
		}
	}
}

func TestBoardNavigation(t *testing.T) {
	t.Parallel()
	// To Do: 1, 2, 3 · In Progress: (empty) · In Review: 4 · Done: 5, 6
	f := newBoardFixture(t, todo, todo, todo, inReview, done, done)
	steps := []struct {
		key  tea.KeyPressMsg
		want string
	}{
		{keyRune('k'), "PROJ-1"}, // stays at the top
		{keyRune('j'), "PROJ-2"},
		{keyDown, "PROJ-3"},
		{keyRune('j'), "PROJ-3"}, // stays at the bottom
		{keyRune('h'), "PROJ-3"}, // stays in the first column
		{keyRune('l'), "empty in_progress"},
		{keyRune('j'), "empty in_progress"},
		{keyRune('l'), "PROJ-4"},
		{keyRight, "PROJ-5"},
		{keyRune('j'), "PROJ-6"},
		{keyRune('l'), "PROJ-6"}, // stays in the last column
		{keyLeft, "PROJ-4"},      // the row is clamped to the shorter column
		{keyUp, "PROJ-4"},
		{keyRune('h'), "empty in_progress"},
		{keyRune('h'), "PROJ-1"},
	}
	for _, s := range steps {
		f.send(s.key)
		if got := f.sel(); got != s.want {
			t.Fatalf("after %s: selected %s, want %s", s.key, got, s.want)
		}
	}
}

func TestBoardShiftRightMovesCardToEndOfNextColumn(t *testing.T) {
	t.Parallel()
	f := newBoardFixture(t, todo, todo, inProgress, inProgress)
	f.send(keyShiftRight) // PROJ-1
	if got, want := f.columns(t), "todo:PROJ-2 in_progress:PROJ-3,PROJ-4,PROJ-1 in_review: done:"; got != want {
		t.Fatalf("columns = %s, want %s", got, want)
	}
	if f.sel() != "PROJ-1" || f.board().col != 1 {
		t.Errorf("selected %s in column %d; the selection didn't follow the card", f.sel(), f.board().col)
	}

	f.send(keyRune('L'))
	f.send(keyRune('L'))
	f.send(keyRune('L')) // already in the last column: nothing happens
	if got, want := f.columns(t), "todo:PROJ-2 in_progress:PROJ-3,PROJ-4 in_review: done:PROJ-1"; got != want {
		t.Fatalf("columns = %s, want %s", got, want)
	}

	f.send(keyShiftLeft)
	if got, want := f.columns(t), "todo:PROJ-2 in_progress:PROJ-3,PROJ-4 in_review:PROJ-1 done:"; got != want {
		t.Fatalf("after shift+←: columns = %s, want %s", got, want)
	}
	f.send(keyRune('H'))
	f.send(keyRune('H'))
	f.send(keyRune('H')) // already in the first column
	if got, want := f.columns(t), "todo:PROJ-2,PROJ-1 in_progress:PROJ-3,PROJ-4 in_review: done:"; got != want {
		t.Fatalf("after H: columns = %s, want %s", got, want)
	}
	if f.sel() != "PROJ-1" {
		t.Errorf("selected %s, want PROJ-1", f.sel())
	}

	// In an empty column the keys do nothing.
	f.send(keyRune('l'))
	f.send(keyRune('l'))
	f.send(keyShiftRight)
	if got, want := f.columns(t), "todo:PROJ-2,PROJ-1 in_progress:PROJ-3,PROJ-4 in_review: done:"; got != want {
		t.Errorf("a move from an empty column changed the board: %s", got)
	}
}

func TestBoardReorder(t *testing.T) {
	t.Parallel()
	f := newBoardFixture(t, todo, todo, todo)
	f.send(keyShiftUp) // PROJ-1 is at the top already
	if got, want := f.columns(t), "todo:PROJ-1,PROJ-2,PROJ-3 in_progress: in_review: done:"; got != want {
		t.Fatalf("columns = %s, want %s", got, want)
	}
	f.send(keyShiftDown)
	if got, want := f.columns(t), "todo:PROJ-2,PROJ-1,PROJ-3 in_progress: in_review: done:"; got != want {
		t.Fatalf("after shift+↓: columns = %s, want %s", got, want)
	}
	f.send(keyRune('J'))
	if got, want := f.columns(t), "todo:PROJ-2,PROJ-3,PROJ-1 in_progress: in_review: done:"; got != want {
		t.Fatalf("after J: columns = %s, want %s", got, want)
	}
	f.send(keyRune('J')) // at the bottom already
	if got, want := f.columns(t), "todo:PROJ-2,PROJ-3,PROJ-1 in_progress: in_review: done:"; got != want {
		t.Fatalf("J at the bottom: columns = %s, want %s", got, want)
	}
	if f.sel() != "PROJ-1" || f.board().row != 2 {
		t.Errorf("selected %s at row %d, want PROJ-1 at row 2", f.sel(), f.board().row)
	}
	f.send(keyRune('K'))
	if got, want := f.columns(t), "todo:PROJ-2,PROJ-1,PROJ-3 in_progress: in_review: done:"; got != want {
		t.Fatalf("after K: columns = %s, want %s", got, want)
	}
	if f.sel() != "PROJ-1" {
		t.Errorf("selected %s, want PROJ-1", f.sel())
	}
}

func TestBoardDrop(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		msg  tea.Msg
		want string
	}{
		{"before a card in another column", cardDroppedMsg{id: "PROJ-1", before: "PROJ-4"},
			"todo:PROJ-2,PROJ-3 in_progress:PROJ-1,PROJ-4 in_review: done:"},
		{"before a later card in the same column", cardDroppedMsg{id: "PROJ-1", before: "PROJ-3"},
			"todo:PROJ-2,PROJ-1,PROJ-3 in_progress:PROJ-4 in_review: done:"},
		{"before an earlier card in the same column", cardDroppedMsg{id: "PROJ-3", before: "PROJ-1"},
			"todo:PROJ-3,PROJ-1,PROJ-2 in_progress:PROJ-4 in_review: done:"},
		{"on another column", columnDroppedMsg{id: "PROJ-2", status: inProgress},
			"todo:PROJ-1,PROJ-3 in_progress:PROJ-4,PROJ-2 in_review: done:"},
		{"on an empty column", columnDroppedMsg{id: "PROJ-2", status: done},
			"todo:PROJ-1,PROJ-3 in_progress:PROJ-4 in_review: done:PROJ-2"},
		{"on its own column", columnDroppedMsg{id: "PROJ-1", status: todo},
			"todo:PROJ-2,PROJ-3,PROJ-1 in_progress:PROJ-4 in_review: done:"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newBoardFixture(t, todo, todo, todo, inProgress)
			f.send(tt.msg)
			if got := f.columns(t); got != tt.want {
				t.Errorf("columns = %s, want %s", got, tt.want)
			}
			var moved string
			switch m := tt.msg.(type) {
			case cardDroppedMsg:
				moved = m.id
			case columnDroppedMsg:
				moved = m.id
			}
			if f.sel() != moved {
				t.Errorf("selected %s, want the dropped card %s", f.sel(), moved)
			}
		})
	}
}

func TestBoardDropOnItselfIsAClick(t *testing.T) {
	t.Parallel()
	f := newBoardFixture(t, todo, todo)
	f.send(cardDroppedMsg{id: "PROJ-2", before: "PROJ-2"})
	if f.sel() != "PROJ-2" || len(f.m.stack) != 2 {
		t.Fatalf("selected %s, stack %s; want PROJ-2 selected and nothing opened", f.sel(), crumbs(f.m))
	}
	f.send(cardDroppedMsg{id: "PROJ-2", before: "PROJ-2"})
	if f.m.top().Kind() != kindTask || f.m.top().Crumb() != "PROJ-2" {
		t.Errorf("stack = %s; a second click on the selected card should open it", crumbs(f.m))
	}
	if got, want := f.columns(t), "todo:PROJ-1,PROJ-2 in_progress: in_review: done:"; got != want {
		t.Errorf("columns = %s, want them unchanged", got)
	}
}

func TestBoardMouseDragAndDrop(t *testing.T) {
	t.Parallel()
	f := newBoardFixture(t, todo, todo, inProgress)
	f.drag(t, cardZone("PROJ-1"), cardZone("PROJ-3"))
	if got, want := f.columns(t), "todo:PROJ-2 in_progress:PROJ-1,PROJ-3 in_review: done:"; got != want {
		t.Fatalf("drop on a card: columns = %s, want %s", got, want)
	}
	if f.sel() != "PROJ-1" {
		t.Errorf("selected %s, want PROJ-1", f.sel())
	}

	// Released on the column header, outside any card: the card goes to the end.
	f.drag(t, cardZone("PROJ-2"), columnZone(inReview))
	if got, want := f.columns(t), "todo: in_progress:PROJ-1,PROJ-3 in_review:PROJ-2 done:"; got != want {
		t.Fatalf("drop on a column: columns = %s, want %s", got, want)
	}

	// Released outside the board: nothing moves.
	x, y := zonePos(t, f.m, cardZone("PROJ-3"))
	f.send(tea.MouseClickMsg{X: x + 1, Y: y + 1, Button: tea.MouseLeft})
	f.send(tea.MouseReleaseMsg{X: 0, Y: 0, Button: tea.MouseLeft})
	if got, want := f.columns(t), "todo: in_progress:PROJ-1,PROJ-3 in_review:PROJ-2 done:"; got != want {
		t.Errorf("a release outside the board moved a card: %s", got)
	}
	if f.board().pressed != "" {
		t.Error("the press wasn't forgotten after the release")
	}

	// A release without a press on a card does nothing.
	tx, ty := zonePos(t, f.m, columnZone(done))
	f.send(tea.MouseReleaseMsg{X: tx + 1, Y: ty + 1, Button: tea.MouseLeft})
	if got, want := f.columns(t), "todo: in_progress:PROJ-1,PROJ-3 in_review:PROJ-2 done:"; got != want {
		t.Errorf("a stray release moved a card: %s", got)
	}
}

func TestBoardClickSelectsThenOpens(t *testing.T) {
	t.Parallel()
	f := newBoardFixture(t, todo, inProgress)
	f.drag(t, cardZone("PROJ-2"), cardZone("PROJ-2"))
	if f.sel() != "PROJ-2" || len(f.m.stack) != 2 {
		t.Fatalf("first click: selected %s, stack %s; want PROJ-2 selected and nothing opened", f.sel(), crumbs(f.m))
	}
	f.drag(t, cardZone("PROJ-2"), cardZone("PROJ-2"))
	if f.m.top().Kind() != kindTask || f.m.top().Crumb() != "PROJ-2" {
		t.Errorf("second click: stack = %s, want PROJ-2 open", crumbs(f.m))
	}
	if got, want := f.columns(t), "todo:PROJ-1 in_progress:PROJ-2 in_review: done:"; got != want {
		t.Errorf("clicks moved a card: %s", got)
	}
}

func TestBoardOpenWithEnter(t *testing.T) {
	t.Parallel()
	f := newBoardFixture(t, todo, todo)
	f.send(keyRune('j'))
	f.send(keyEnter)
	if f.m.top().Kind() != kindTask || f.m.top().Crumb() != "PROJ-2" {
		t.Fatalf("stack = %s, want PROJ-2 open", crumbs(f.m))
	}
	if f.m.top().(*taskScreen).created {
		t.Error("an existing task was opened as just created")
	}
	f.send(keyEsc)
	if f.m.top().Kind() != kindBoard || f.sel() != "PROJ-2" {
		t.Errorf("esc: stack %s, selected %s; want the board with PROJ-2 selected", crumbs(f.m), f.sel())
	}

	// enter in an empty column does nothing.
	f.send(keyRune('l'))
	f.send(keyEnter)
	if len(f.m.stack) != 2 {
		t.Errorf("enter in an empty column opened %s", crumbs(f.m))
	}
}

func TestBoardOpenTaskDeletedElsewhere(t *testing.T) {
	t.Parallel()
	f := newBoardFixture(t, todo, todo)
	if err := f.svc.DeleteTask("PROJ-1"); err != nil {
		t.Fatal(err)
	}
	f.send(keyEnter)
	if len(f.m.stack) != 2 {
		t.Fatalf("stack = %s, want the board on top", crumbs(f.m))
	}
	if !strings.Contains(f.m.status, "PROJ-1 no longer exists") || !f.m.statusErr {
		t.Errorf("status = %q, want an error saying PROJ-1 is gone", f.m.status)
	}
	if f.sel() != "PROJ-2" {
		t.Errorf("selected %s; the board wasn't reloaded", f.sel())
	}
}

func TestBoardNewTask(t *testing.T) {
	t.Parallel()
	f := newBoardFixture(t, todo)
	f.send(keyRune('l')) // In Progress
	f.send(keyRune('n'))
	d := f.m.dialog
	if d == nil || !strings.Contains(d.title, "In Progress") {
		t.Fatalf("dialog = %v, want the new task form for In Progress", d)
	}

	f.send(keyEnter) // empty summary
	if f.m.dialog == nil || !strings.Contains(f.m.dialog.err, "summary must not be empty") {
		t.Fatalf("empty summary: dialog %v", f.m.dialog)
	}

	f.typeKeys("Write the board")
	f.send(keyEnter)
	if f.m.dialog != nil {
		t.Fatalf("the dialog is still open: %s", f.m.dialog.err)
	}
	if got, want := f.columns(t), "todo:PROJ-1 in_progress:PROJ-2 in_review: done:"; got != want {
		t.Fatalf("columns = %s, want %s", got, want)
	}
	ts, ok := f.m.top().(*taskScreen)
	if !ok || ts.id != "PROJ-2" || !ts.created {
		t.Fatalf("stack = %s, want the new task open as just created", crumbs(f.m))
	}
	f.send(keyEsc)
	if f.sel() != "PROJ-2" {
		t.Errorf("selected %s after closing the new task, want PROJ-2", f.sel())
	}
}

func TestBoardNewTaskWithPlusButton(t *testing.T) {
	t.Parallel()
	f := newBoardFixture(t)
	x, y := zonePos(t, f.m, addZone(done))
	f.send(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
	if f.m.dialog == nil || !strings.Contains(f.m.dialog.title, "Done") {
		t.Fatalf("dialog = %v, want the new task form for Done", f.m.dialog)
	}
	if f.sel() != "empty done" {
		t.Errorf("selected %s, want the Done column", f.sel())
	}
	f.typeKeys("Finished")
	f.send(keyEnter)
	if got, want := f.columns(t), "todo: in_progress: in_review: done:PROJ-1"; got != want {
		t.Errorf("columns = %s, want %s", got, want)
	}
}

func TestBoardNewTaskProjectGoneElsewhere(t *testing.T) {
	t.Parallel()
	f := newBoardFixture(t)
	f.send(keyRune('n'))
	if err := f.svc.DeleteProject("PROJ"); err != nil {
		t.Fatal(err)
	}
	f.typeKeys("x")
	f.send(keyEnter)
	if f.m.dialog == nil || !strings.Contains(f.m.dialog.err, "project PROJ no longer exists") {
		t.Errorf("dialog = %v, want an inline 'no longer exists'", f.m.dialog)
	}
}

func TestBoardDeleteAsks(t *testing.T) {
	t.Parallel()
	f := newBoardFixture(t, todo, todo, todo)
	f.send(keyRune('j')) // PROJ-2
	f.send(keyRune('d'))
	if f.m.dialog == nil || !strings.Contains(f.view(), "Delete task PROJ-2?") {
		t.Fatalf("d didn't ask:\n%s", f.view())
	}
	f.send(keyRune('n'))
	if f.m.dialog != nil || f.columns(t) != "todo:PROJ-1,PROJ-2,PROJ-3 in_progress: in_review: done:" {
		t.Fatalf("n: dialog %v, columns %s; want nothing deleted", f.m.dialog != nil, f.columns(t))
	}

	f.send(keyRune('d'))
	f.send(keyEnter) // [No] has focus
	if f.columns(t) != "todo:PROJ-1,PROJ-2,PROJ-3 in_progress: in_review: done:" {
		t.Fatal("enter on [No] deleted the task")
	}

	f.send(keyRune('d'))
	f.send(keyRune('y'))
	if f.m.dialog != nil {
		t.Fatalf("the dialog is still open: %s", f.m.dialog.err)
	}
	if got, want := f.columns(t), "todo:PROJ-1,PROJ-3 in_progress: in_review: done:"; got != want {
		t.Fatalf("columns = %s, want %s", got, want)
	}
	if f.sel() != "PROJ-3" {
		t.Errorf("selected %s, want the next card, PROJ-3", f.sel())
	}
	if !strings.Contains(f.m.status, "Deleted PROJ-2") {
		t.Errorf("status = %q", f.m.status)
	}

	// In an empty column d does nothing.
	f.send(keyRune('l'))
	f.send(keyRune('d'))
	if f.m.dialog != nil {
		t.Error("d in an empty column asked")
	}
}

func TestBoardReloadKeepsSelection(t *testing.T) {
	t.Parallel()
	f := newBoardFixture(t, todo, todo, todo)
	f.send(keyRune('j')) // PROJ-2

	// A card is added above the selection elsewhere.
	if _, err := f.svc.CreateTask("PROJ", tracker.NewTask{Summary: "new", Status: todo}); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.MoveTask("PROJ-4", todo, 0); err != nil {
		t.Fatal(err)
	}
	f.send(dataChangedMsg{})
	if f.sel() != "PROJ-2" || f.board().row != 2 {
		t.Errorf("selected %s at row %d, want PROJ-2 at row 2", f.sel(), f.board().row)
	}

	// The selected card is moved to another column elsewhere: the selection follows it.
	if err := f.svc.MoveTask("PROJ-2", inReview, 0); err != nil {
		t.Fatal(err)
	}
	f.send(dataChangedMsg{})
	if f.sel() != "PROJ-2" || f.board().col != 2 {
		t.Errorf("selected %s in column %d, want PROJ-2 in In Review", f.sel(), f.board().col)
	}

	// The selected card is deleted elsewhere: the selection keeps its place, clamped to the column.
	f.send(keyRune('h'))
	f.send(keyRune('h'))
	f.send(keyRune('j'))
	f.send(keyRune('j')) // To Do: PROJ-4, PROJ-1, PROJ-3
	if f.sel() != "PROJ-3" {
		t.Fatalf("selected %s, want PROJ-3", f.sel())
	}
	if err := f.svc.DeleteTask("PROJ-3"); err != nil {
		t.Fatal(err)
	}
	f.send(dataChangedMsg{})
	if f.sel() != "PROJ-1" {
		t.Errorf("selected %s after the selection was deleted, want PROJ-1 (clamped)", f.sel())
	}

	// r reloads too.
	if err := f.svc.DeleteTask("PROJ-1"); err != nil {
		t.Fatal(err)
	}
	f.send(keyRune('r'))
	if f.sel() != "PROJ-4" {
		t.Errorf("selected %s after r, want PROJ-4", f.sel())
	}
}

func TestBoardProjectDeletedElsewhereGoesBack(t *testing.T) {
	t.Parallel()
	f := newBoardFixture(t, todo)
	f.send(keyEnter) // the task, on top of the board
	if err := f.svc.DeleteProject("PROJ"); err != nil {
		t.Fatal(err)
	}
	f.send(dataChangedMsg{})
	if len(f.m.stack) != 1 || f.m.top().Kind() != kindProjects {
		t.Fatalf("stack = %s, want only Projects", crumbs(f.m))
	}
	if !strings.Contains(f.m.status, "PROJ was deleted in another window") {
		t.Errorf("status = %q, want it to say the project was deleted", f.m.status)
	}
}

func TestBoardMoveOfTaskDeletedElsewhere(t *testing.T) {
	t.Parallel()
	f := newBoardFixture(t, todo, todo)
	if err := f.svc.DeleteTask("PROJ-1"); err != nil {
		t.Fatal(err)
	}
	f.send(keyShiftRight)
	if !strings.Contains(f.m.status, "task PROJ-1 no longer exists") || !f.m.statusErr {
		t.Errorf("status = %q, want an error saying PROJ-1 is gone", f.m.status)
	}
	if f.sel() != "PROJ-2" {
		t.Errorf("selected %s; the board wasn't reloaded", f.sel())
	}
}

func TestBoardOpenProjectDeletedElsewhere(t *testing.T) {
	t.Parallel()
	f := newFixture(t, "AA", "BB")
	if err := f.svc.DeleteProject("AA"); err != nil {
		t.Fatal(err)
	}
	f.send(keyEnter)
	if len(f.m.stack) != 1 {
		t.Fatalf("stack = %s, want only Projects", crumbs(f.m))
	}
	if !strings.Contains(f.m.status, "project AA no longer exists") {
		t.Errorf("status = %q", f.m.status)
	}
	if f.selectedKey() != "BB" {
		t.Errorf("selected %s; the list wasn't reloaded", f.selectedKey())
	}
}

// tallBoard is a board whose To Do column has more cards than fit.
func tallBoard(t *testing.T, n int) *fixture {
	t.Helper()
	sts := make([]tracker.Status, n)
	for i := range sts {
		sts[i] = todo
	}
	f := newBoardFixture(t, sts...)
	f.send(tea.WindowSizeMsg{Width: 80, Height: 24})
	f.view()
	if f.board().visible >= n {
		t.Fatalf("%d cards fit, the test needs a column that scrolls", f.board().visible)
	}
	return f
}

// cardShown reports whether the card with the given ID is drawn. PROJ-1 doesn't match PROJ-10.
func cardShown(v, id string) bool {
	return regexp.MustCompile(regexp.QuoteMeta(id) + `(\D|$)`).MatchString(v)
}

func TestBoardColumnScrollsToSelection(t *testing.T) {
	t.Parallel()
	f := tallBoard(t, 10)
	vis := f.board().visible
	if v := f.view(); !cardShown(v, "PROJ-1") || cardShown(v, "PROJ-10") || !strings.Contains(v, fmt.Sprintf("▼ %d", 10-vis)) {
		t.Fatalf("the column doesn't start at the top with a count of the hidden cards:\n%s", v)
	}
	for range 9 {
		f.send(keyRune('j'))
	}
	v := f.view()
	if !cardShown(v, "PROJ-10") || cardShown(v, "PROJ-1") || !strings.Contains(v, fmt.Sprintf("▲ %d", 10-vis)) {
		t.Errorf("the column didn't scroll to the last card:\n%s", v)
	}
}

func TestBoardColumnScrollsBackUp(t *testing.T) {
	t.Parallel()
	f := tallBoard(t, 10)
	for range 9 {
		f.send(keyRune('j'))
	}
	f.view()
	for range 9 {
		f.send(keyRune('k'))
	}
	if v := f.view(); f.sel() != "PROJ-1" || !cardShown(v, "PROJ-1") || strings.Contains(v, "▲") {
		t.Errorf("selected %s; the column didn't scroll back to the top:\n%s", f.sel(), v)
	}
}

func TestBoardReloadAfterWheelShowsSelectionInNewColumn(t *testing.T) {
	t.Parallel()
	sts := make([]tracker.Status, 0, 20)
	for range 10 {
		sts = append(sts, todo)
	}
	for range 10 {
		sts = append(sts, done)
	}
	f := newBoardFixture(t, sts...)
	f.send(tea.WindowSizeMsg{Width: 80, Height: 24})
	x, y := zonePos(t, f.m, columnZone(todo))
	f.send(tea.MouseWheelMsg{X: x + 1, Y: y + 3, Button: tea.MouseWheelDown})
	if !f.board().wheelScroll {
		t.Fatal("the wheel over the selected column didn't scroll it")
	}

	// Another window moves the selected card to the end of the long Done column.
	if err := f.svc.MoveTask("PROJ-1", done, 10); err != nil {
		t.Fatal(err)
	}
	f.send(dataChangedMsg{})
	if v := f.view(); f.sel() != "PROJ-1" || !cardShown(v, "PROJ-1") {
		t.Errorf("selected %s; the selection in its new column isn't visible:\n%s", f.sel(), v)
	}
}

func TestBoardStalePressDoesNotMoveCard(t *testing.T) {
	t.Parallel()
	// The release of a press can go elsewhere: here to the task view, opened while the button was down.
	f := newBoardFixture(t, todo, todo)
	x, y := zonePos(t, f.m, cardZone("PROJ-1"))
	dx, dy := zonePos(t, f.m, columnZone(done))
	f.send(tea.MouseClickMsg{X: x + 1, Y: y + 1, Button: tea.MouseLeft})
	f.send(keyEnter)
	f.send(tea.MouseReleaseMsg{X: x + 1, Y: y + 1, Button: tea.MouseLeft})
	f.send(keyEsc)
	if f.m.top().Kind() != kindBoard {
		t.Fatalf("stack = %s, want the board on top", crumbs(f.m))
	}

	// A click on empty space in Done must not drop PROJ-1 there.
	f.send(tea.MouseClickMsg{X: dx + 1, Y: dy + 5, Button: tea.MouseLeft})
	f.send(tea.MouseReleaseMsg{X: dx + 1, Y: dy + 5, Button: tea.MouseLeft})
	if got, want := f.columns(t), "todo:PROJ-1,PROJ-2 in_progress: in_review: done:"; got != want {
		t.Fatalf("a click after a lost release moved a card: %s", got)
	}

	// Nor a right-click, after the release went to a dialog.
	f.send(tea.MouseClickMsg{X: x + 1, Y: y + 1, Button: tea.MouseLeft})
	f.send(keyRune('d'))
	f.send(tea.MouseReleaseMsg{X: x + 1, Y: y + 1, Button: tea.MouseLeft})
	f.send(keyRune('n'))
	f.send(tea.MouseClickMsg{X: dx + 1, Y: dy + 5, Button: tea.MouseRight})
	f.send(tea.MouseReleaseMsg{X: dx + 1, Y: dy + 5, Button: tea.MouseRight})
	if got, want := f.columns(t), "todo:PROJ-1,PROJ-2 in_progress: in_review: done:"; got != want {
		t.Errorf("a right-click after a lost release moved a card: %s", got)
	}
}

func TestBoardRightClickOnCardDoesNothing(t *testing.T) {
	t.Parallel()
	f := newBoardFixture(t, todo, todo)
	x, y := zonePos(t, f.m, cardZone("PROJ-2"))
	tx, ty := zonePos(t, f.m, columnZone(done))
	for range 2 {
		f.send(tea.MouseClickMsg{X: x + 1, Y: y + 1, Button: tea.MouseRight})
		f.send(tea.MouseReleaseMsg{X: x + 1, Y: y + 1, Button: tea.MouseRight})
	}
	f.send(tea.MouseClickMsg{X: x + 1, Y: y + 1, Button: tea.MouseMiddle})
	f.send(tea.MouseReleaseMsg{X: tx + 1, Y: ty + 1, Button: tea.MouseMiddle})
	if f.sel() != "PROJ-1" || len(f.m.stack) != 2 {
		t.Errorf("selected %s, stack %s; other buttons should do nothing", f.sel(), crumbs(f.m))
	}
	if got, want := f.columns(t), "todo:PROJ-1,PROJ-2 in_progress: in_review: done:"; got != want {
		t.Errorf("a middle-button drag moved a card: %s", got)
	}
}

func TestBoardMouseDropInSameColumn(t *testing.T) {
	t.Parallel()
	f := newBoardFixture(t, todo, todo, todo)
	f.drag(t, cardZone("PROJ-3"), cardZone("PROJ-1"))
	if got, want := f.columns(t), "todo:PROJ-3,PROJ-1,PROJ-2 in_progress: in_review: done:"; got != want {
		t.Fatalf("drop before an earlier card: columns = %s, want %s", got, want)
	}
	f.drag(t, cardZone("PROJ-3"), cardZone("PROJ-2"))
	if got, want := f.columns(t), "todo:PROJ-1,PROJ-3,PROJ-2 in_progress: in_review: done:"; got != want {
		t.Fatalf("drop before a later card: columns = %s, want %s", got, want)
	}
}

func TestBoardWheelScrollsWithoutMovingSelection(t *testing.T) {
	t.Parallel()
	f := tallBoard(t, 10)
	x, y := zonePos(t, f.m, columnZone(todo))
	for range 20 {
		f.send(tea.MouseWheelMsg{X: x + 1, Y: y + 3, Button: tea.MouseWheelDown})
	}
	v := f.view()
	if f.sel() != "PROJ-1" {
		t.Errorf("selected %s after wheel scrolling, want PROJ-1", f.sel())
	}
	if cardShown(v, "PROJ-1") || !cardShown(v, "PROJ-10") {
		t.Errorf("the wheel didn't scroll the column to the end:\n%s", v)
	}

	// The wheel over another column leaves this one alone.
	off := f.board().offsets[0]
	ox, oy := zonePos(t, f.m, columnZone(done))
	f.send(tea.MouseWheelMsg{X: ox + 1, Y: oy + 3, Button: tea.MouseWheelUp})
	f.view()
	if got := f.board().offsets[0]; got != off {
		t.Errorf("the wheel over Done moved To Do from card %d to %d", off, got)
	}

	// The next key that moves the selection scrolls back to it.
	f.send(keyRune('j'))
	if v := f.view(); f.sel() != "PROJ-2" || !cardShown(v, "PROJ-2") {
		t.Errorf("selected %s; the column didn't scroll back to the selection:\n%s", f.sel(), v)
	}

	for range 20 {
		f.send(tea.MouseWheelMsg{X: x + 1, Y: y + 3, Button: tea.MouseWheelUp})
	}
	if v := f.view(); !cardShown(v, "PROJ-1") {
		t.Error("scrolling up didn't reach the top")
	}
}

func TestBoardHelpListsItsKeys(t *testing.T) {
	t.Parallel()
	f := newBoardFixture(t, todo)
	f.send(tea.WindowSizeMsg{Width: 200, Height: 40})
	f.send(keyRune('?'))
	v := f.view()
	var n int
	for _, group := range f.board().Keys().FullHelp() {
		for _, b := range group {
			n++
			if !helpShows(v, b) {
				t.Errorf("full help is missing %q %q", b.Help().Key, b.Help().Desc)
			}
		}
	}
	// column, card, open, new, move to column, reorder, delete, reload
	if n != 8 {
		t.Errorf("the board lists %d bindings, want 8", n)
	}
}
