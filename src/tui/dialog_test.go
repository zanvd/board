package tui

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

// recorder collects what a dialog's handlers were called with.
type recorder struct {
	submits   []dialogResult
	cancels   int
	submitErr error
}

func (r *recorder) attach(d *dialog) *dialog {
	d.onSubmit = func(res dialogResult) (tea.Cmd, error) {
		r.submits = append(r.submits, res)
		return nil, r.submitErr
	}
	d.onCancel = func() tea.Cmd {
		r.cancels++
		return nil
	}
	return d
}

func TestDialogTabMovesBetweenFieldsAndButtons(t *testing.T) {
	t.Parallel()
	e := testEnv(t)
	d := newDialog(e, "Form", lineField("A", ""), textField("B", ""), choiceField("C", []string{"x", "y"}, 0))
	// Tab stops: A, B, C, [OK], [Cancel].
	steps := []struct {
		key  tea.KeyPressMsg
		want int
	}{
		{keyTab, 1}, {keyTab, 2}, {keyTab, 3}, {keyTab, 4},
		{keyTab, 0}, // wraps to the first field
		{keyShiftTab, 4}, {keyShiftTab, 3}, {keyShiftTab, 2},
	}
	for i, s := range steps {
		d.Update(s.key)
		if d.focus != s.want {
			t.Fatalf("step %d (%s): focus = %d, want %d", i, s.key, d.focus, s.want)
		}
	}

	// Only the focused text field takes typed text.
	d.Update(keyShiftTab) // B
	typeText(d, "hi")
	if got := d.fields[1].value(); got != "hi" {
		t.Errorf("B = %q, want %q", got, "hi")
	}
	if got := d.fields[0].value(); got != "" {
		t.Errorf("A = %q, want it untouched", got)
	}
	if !d.TextFocused() {
		t.Error("TextFocused() = false on a multi-line field")
	}
	d.Update(keyTab) // C, a choice field
	if d.TextFocused() {
		t.Error("TextFocused() = true on a choice field")
	}
}

func TestDialogEnterSubmitsFromSingleLineField(t *testing.T) {
	t.Parallel()
	var r recorder
	d := r.attach(newDialog(testEnv(t), "Name", lineField("Name", "")))
	typeText(d, "Ada")
	d.Update(keyEnter)
	if !d.done || len(r.submits) != 1 {
		t.Fatalf("done = %v, submits = %d; want the dialog submitted once", d.done, len(r.submits))
	}
	if got := r.submits[0]; got.button != "OK" || !slices.Equal(got.values, []string{"Ada"}) {
		t.Errorf("submitted %+v, want OK with [Ada]", got)
	}
}

func TestDialogEnterInMultiLineFieldInsertsNewline(t *testing.T) {
	t.Parallel()
	var r recorder
	d := r.attach(newDialog(testEnv(t), "Comment", textField("Body", "")))
	typeText(d, "a")
	d.Update(keyEnter)
	typeText(d, "b")
	if d.done || len(r.submits) != 0 {
		t.Fatal("enter in a multi-line field submitted the dialog")
	}
	if got := d.fields[0].value(); got != "a\nb" {
		t.Errorf("value = %q, want %q", got, "a\nb")
	}

	d.Update(keyCtrl('s'))
	if !d.done || len(r.submits) != 1 || r.submits[0].values[0] != "a\nb" {
		t.Fatalf("ctrl+s: done = %v, submits = %+v; want one submit of %q", d.done, r.submits, "a\nb")
	}
}

func TestDialogCtrlSSubmitsFromAnyFocus(t *testing.T) {
	t.Parallel()
	var r recorder
	d := r.attach(newDialog(testEnv(t), "Form", lineField("A", "x"), choiceField("C", []string{"p", "q"}, 1)))
	d.Update(keyTab)
	d.Update(keyTab)
	d.Update(keyTab) // [Cancel]
	d.Update(keyCtrl('s'))
	if len(r.submits) != 1 || r.submits[0].button != "OK" {
		t.Fatalf("submits = %+v, want one OK", r.submits)
	}
	if got := r.submits[0].values; !slices.Equal(got, []string{"x", "q"}) {
		t.Errorf("values = %v, want [x q]", got)
	}
}

func TestDialogInlineValidation(t *testing.T) {
	t.Parallel()
	var r recorder
	errEmpty := errors.New("name must not be empty")
	d := r.attach(newDialog(testEnv(t), "Form",
		lineField("Key", "K"),
		lineField("Name", "").checked(func(s string) error {
			if strings.TrimSpace(s) == "" {
				return errEmpty
			}
			return nil
		}),
	))

	// A failing field validator keeps the dialog open, shows the message and focuses the field.
	d.pressDefault()
	if d.done || len(r.submits) != 0 {
		t.Fatal("a failing validator let the dialog submit")
	}
	if d.err != errEmpty.Error() || d.focus != 1 {
		t.Errorf("err = %q, focus = %d; want %q on field 1", d.err, d.focus, errEmpty)
	}
	if !strings.Contains(d.View(80), errEmpty.Error()) {
		t.Error("the view doesn't show the validation message")
	}

	// Typing clears the message.
	typeText(d, "Ada")
	if d.err != "" {
		t.Errorf("err = %q after typing, want it cleared", d.err)
	}

	// An error from the handler is shown inline too, and the dialog stays open.
	r.submitErr = errors.New("project key exists")
	d.Update(keyEnter)
	if d.done || d.err != "project key exists" {
		t.Errorf("done = %v, err = %q; want open with the handler's error", d.done, d.err)
	}

	r.submitErr = nil
	d.Update(keyEnter)
	if !d.done {
		t.Error("the dialog didn't close after a successful submit")
	}
}

func conflictDialog(e *env) *dialog {
	d := newDialog(e, "Changed in another window")
	d.buttons = []button{{label: "Overwrite"}, {label: "Reload"}, {label: "Cancel", cancel: true}}
	return d
}

func TestDialogCustomButtons(t *testing.T) {
	t.Parallel()
	t.Run("click", func(t *testing.T) {
		var r recorder
		d := r.attach(conflictDialog(testEnv(t)))
		d.Update(dialogButtonMsg{label: "Reload"})
		if !d.done || len(r.submits) != 1 || r.submits[0].button != "Reload" {
			t.Errorf("submits = %+v, want one Reload", r.submits)
		}
	})
	t.Run("enter on focused button", func(t *testing.T) {
		var r recorder
		d := r.attach(conflictDialog(testEnv(t)))
		if b, _ := d.focusedButton(); b.label != "Overwrite" {
			t.Fatalf("first focus on %q, want Overwrite", b.label)
		}
		d.Update(keyTab)
		d.Update(keyEnter)
		if len(r.submits) != 1 || r.submits[0].button != "Reload" {
			t.Errorf("submits = %+v, want one Reload", r.submits)
		}
	})
	t.Run("cancel button", func(t *testing.T) {
		var r recorder
		d := r.attach(conflictDialog(testEnv(t)))
		d.Update(dialogButtonMsg{label: "Cancel"})
		if !d.done || r.cancels != 1 || len(r.submits) != 0 {
			t.Errorf("done = %v, cancels = %d, submits = %d; want closed by cancel only", d.done, r.cancels, len(r.submits))
		}
	})
	t.Run("esc", func(t *testing.T) {
		var r recorder
		d := r.attach(conflictDialog(testEnv(t)))
		d.Update(keyEsc)
		if !d.done || r.cancels != 1 || len(r.submits) != 0 {
			t.Errorf("done = %v, cancels = %d, submits = %d; want closed by cancel only", d.done, r.cancels, len(r.submits))
		}
	})
	t.Run("unknown label", func(t *testing.T) {
		var r recorder
		d := r.attach(conflictDialog(testEnv(t)))
		d.Update(dialogButtonMsg{label: "OK"})
		if d.done || len(r.submits) != 0 {
			t.Error("a click on a button the dialog doesn't have did something")
		}
	})
}

func TestDialogMouseClickPressesButton(t *testing.T) {
	t.Parallel()
	m := newTestModel(t, Deps{})
	var r recorder
	d := r.attach(conflictDialog(m.env))
	m.openDialog(d)

	x, y := zonePos(t, m, buttonZone("Reload"))
	m.Update(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
	if len(r.submits) != 1 || r.submits[0].button != "Reload" {
		t.Fatalf("submits = %+v, want one Reload", r.submits)
	}
	if m.dialog != nil {
		t.Error("the dialog is still open")
	}
}

func TestDialogChoiceField(t *testing.T) {
	t.Parallel()
	var r recorder
	d := r.attach(newDialog(testEnv(t), "Link", choiceField("Kind", []string{"parent", "child", "blocks"}, 0)))
	d.Update(keyRight)
	d.Update(keyRight)
	d.Update(keyRight) // stays on the last option
	if got := d.fields[0].value(); got != "blocks" {
		t.Errorf("after →→→: %q, want blocks", got)
	}
	d.Update(keyLeft)
	if got := d.fields[0].value(); got != "child" {
		t.Errorf("after ←: %q, want child", got)
	}
	d.Update(dialogOptionMsg{field: 0, option: 0})
	if got := d.fields[0].value(); got != "parent" {
		t.Errorf("after clicking the first option: %q, want parent", got)
	}
	d.Update(keyEnter)
	if len(r.submits) != 1 || r.submits[0].values[0] != "parent" {
		t.Errorf("submits = %+v, want one with parent", r.submits)
	}
}

func TestDialogChoiceIgnoresLetters(t *testing.T) {
	t.Parallel()
	d := newDialog(testEnv(t), "Link", choiceField("Kind", []string{"parent", "child"}, 0))
	d.Update(keyRune('l'))
	if got := d.fields[0].value(); got != "parent" {
		t.Errorf("l changed the choice to %q; only ←/→ choose", got)
	}
}

func TestDialogMultiLineFieldHasNoLineLimit(t *testing.T) {
	t.Parallel()
	var r recorder
	d := r.attach(newDialog(testEnv(t), "Comment", textField("Body", "")))
	for range 110 {
		typeText(d, "x")
		d.Update(keyEnter)
	}
	d.Update(keyCtrl('s'))
	if len(r.submits) != 1 {
		t.Fatal("ctrl+s didn't submit")
	}
	if got := strings.Count(r.submits[0].values[0], "\n"); got != 110 {
		t.Errorf("typed 110 lines, the field kept %d", got)
	}
}

func TestDialogFieldClickFocuses(t *testing.T) {
	t.Parallel()
	d := newDialog(testEnv(t), "Form", lineField("A", ""), lineField("B", ""))
	d.Update(dialogFieldMsg{field: 1})
	if d.focus != 1 {
		t.Errorf("focus = %d, want 1", d.focus)
	}
}

func TestDialogUppercasedField(t *testing.T) {
	t.Parallel()
	d := newDialog(testEnv(t), "Project", lineField("Key", "").uppercased())
	typeText(d, "ab1")
	if got := d.fields[0].value(); got != "AB1" {
		t.Errorf("value = %q, want AB1", got)
	}
}

func TestConfirmDialog(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		key      tea.KeyPressMsg
		wantDone bool
		wantYes  bool
	}{
		{keyRune('y'), true, true},
		{keyRune('n'), true, false},
		{keyEnter, true, false},      // [No] has focus, so an accidental enter changes nothing
		{keyCtrl('s'), false, false}, // only forms take ctrl+s; a save out of habit must not answer yes
		{keyEsc, true, false},
	} {
		t.Run(tt.key.String(), func(t *testing.T) {
			yes := false
			d := newConfirm(testEnv(t), "Delete PROJ-1?", "", func() (tea.Cmd, error) {
				yes = true
				return nil, nil
			})
			d.Update(tt.key)
			if d.done != tt.wantDone || yes != tt.wantYes {
				t.Errorf("done = %v, yes = %v; want done = %v, yes = %v", d.done, yes, tt.wantDone, tt.wantYes)
			}
		})
	}
}

func TestDialogKeysHelp(t *testing.T) {
	t.Parallel()
	e := testEnv(t)
	has := func(k keyHelp, help string) bool {
		for _, b := range k.short {
			if b.Help().Key == help {
				return true
			}
		}
		return false
	}
	form := newDialog(e, "Form", lineField("A", ""), choiceField("C", []string{"x"}, 0)).Keys()
	for _, want := range []string{"tab", "shift+tab", "←/→", "enter", "ctrl+s", "esc"} {
		if !has(form, want) {
			t.Errorf("form help is missing %q", want)
		}
	}
	if has(form, "y") {
		t.Error("form help lists y")
	}
	confirm := newConfirm(e, "Sure?", "", func() (tea.Cmd, error) { return nil, nil }).Keys()
	for _, want := range []string{"y", "n", "enter", "esc"} {
		if !has(confirm, want) {
			t.Errorf("confirm help is missing %q", want)
		}
	}
	if has(confirm, "ctrl+s") {
		t.Error("confirm help lists ctrl+s")
	}
}

func TestSetInputWidthKeepsTextInsideTheField(t *testing.T) {
	t.Parallel()
	in := textinput.New()
	in.Prompt = "> "
	in.SetValue("BEGIN " + strings.Repeat("x", 60) + " END")
	for _, tt := range []struct {
		name  string
		width int
		pos   int
	}{
		{"cursor at the end", 20, len(in.Value())},
		{"narrower, cursor in the middle", 10, 30},
		{"cursor at the start", 15, 0},
	} {
		in.SetCursor(tt.pos)
		setInputWidth(&in, tt.width)
		v := plain(in.View())
		if w := lipgloss.Width(v); w > len(in.Prompt)+tt.width+1 {
			t.Errorf("%s: the input is %d cells wide, want at most %d: %q", tt.name, w, len(in.Prompt)+tt.width+1, v)
		}
		if in.Position() != tt.pos || in.Value() != "BEGIN "+strings.Repeat("x", 60)+" END" {
			t.Errorf("%s: cursor %d and value %q changed", tt.name, in.Position(), in.Value())
		}
	}
	if v := plain(in.View()); !strings.Contains(v, "BEGIN") {
		t.Errorf("with the cursor at the start, the start isn't shown: %q", v)
	}
}
