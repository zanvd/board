package tui

import (
	"fmt"
	"strings"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/textarea"
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

const (
	dialogMaxWidth = 64
	textAreaHeight = 5
)

type fieldKind int

const (
	fieldLine   fieldKind = iota // single-line text
	fieldText                    // multi-line text
	fieldChoice                  // one of a few options
)

type field struct {
	kind     fieldKind
	label    string
	upper    bool               // uppercase what is typed (project keys, task IDs)
	validate func(string) error // checked on submit; the error is shown inline

	input   textinput.Model
	area    textarea.Model
	options []string
	choice  int
}

func lineField(label, value string) *field {
	in := textinput.New()
	in.Prompt = "> "
	in.SetValue(value)
	in.CursorEnd()
	return &field{kind: fieldLine, label: label, input: in}
}

// setInputWidth sets how many cells of text it shows. textinput.SetWidth only stores the width: the input works out
// which part of its text fits only when the text or the cursor changes. Text set before the width was known, or
// before the terminal got narrower, would otherwise run past the field and wrap. Setting the text again from empty
// makes the input work it out afresh, and the cursor goes back where it was.
func setInputWidth(in *textinput.Model, w int) {
	if in.Width() == w {
		return
	}
	in.SetWidth(w)
	value, pos := in.Value(), in.Position()
	in.SetValue("")
	in.SetValue(value)
	in.SetCursor(pos)
}

func textField(label, value string) *field {
	ta := textarea.New()
	ta.ShowLineNumbers = false
	// The default MaxHeight of 99 also stops typing at 99 lines. 0 lifts that. SetHeight still sets the visible height.
	ta.MaxHeight = 0
	ta.SetHeight(textAreaHeight)
	ta.SetValue(value)
	return &field{kind: fieldText, label: label, area: ta}
}

func choiceField(label string, options []string, selected int) *field {
	return &field{kind: fieldChoice, label: label, options: options, choice: clamp(selected, 0, len(options)-1)}
}

func (f *field) uppercased() *field {
	f.upper = true
	f.input.SetValue(strings.ToUpper(f.input.Value()))
	return f
}

// checked adds a validator that runs before the dialog is submitted.
func (f *field) checked(fn func(string) error) *field {
	f.validate = fn
	return f
}

func (f *field) value() string {
	switch f.kind {
	case fieldLine:
		return f.input.Value()
	case fieldText:
		return f.area.Value()
	default:
		if len(f.options) == 0 {
			return ""
		}
		return f.options[f.choice]
	}
}

func (f *field) focus() tea.Cmd {
	switch f.kind {
	case fieldLine:
		return f.input.Focus()
	case fieldText:
		return f.area.Focus()
	}
	return nil
}

func (f *field) blur() {
	f.input.Blur()
	f.area.Blur()
}

func (f *field) update(msg tea.Msg) tea.Cmd {
	var cmd tea.Cmd
	switch f.kind {
	case fieldLine:
		f.input, cmd = f.input.Update(msg)
		if f.upper {
			if v := f.input.Value(); v != strings.ToUpper(v) {
				pos := f.input.Position()
				f.input.SetValue(strings.ToUpper(v))
				f.input.SetCursor(pos)
			}
		}
	case fieldText:
		f.area, cmd = f.area.Update(msg)
	}
	return cmd
}

func (f *field) setStyles(isDark bool) {
	f.input.SetStyles(textinput.DefaultStyles(isDark))
	f.area.SetStyles(textarea.DefaultStyles(isDark))
}

// button is a dialog button. A cancel button closes the dialog without submitting it.
type button struct {
	label  string
	cancel bool
	// shortcut presses the button, but only in a dialog without text fields, where letters type nothing.
	shortcut key.Binding
}

type dialogResult struct {
	button string   // pressed button
	values []string // value of each field, by index
}

// dialog is the one modal component: confirmations, and forms with single-line, multi-line and choice fields.
// Focus moves through the fields first, then the buttons.
type dialog struct {
	env     *env
	id      string // lets the root recognise its own dialogs
	title   string
	text    string
	fields  []*field
	buttons []button
	focus   int
	err     string // inline validation message
	done    bool   // set when the dialog should close

	// onSubmit runs when a button that isn't a cancel button is pressed and every field validator passed.
	// A returned error is shown inline and the dialog stays open.
	onSubmit func(dialogResult) (tea.Cmd, error)
	// onCancel runs when the dialog is cancelled with esc or a cancel button.
	onCancel func() tea.Cmd
}

func okCancel() []button {
	return []button{{label: "OK"}, {label: "Cancel", cancel: true}}
}

// newDialog builds a form with [OK] [Cancel] buttons. Set buttons to change them.
func newDialog(e *env, title string, fields ...*field) *dialog {
	d := &dialog{env: e, title: title, fields: fields, buttons: okCancel()}
	d.restyle()
	d.setFocus(0)
	return d
}

// restyle applies the current light or dark styles to the text fields.
func (d *dialog) restyle() {
	for _, f := range d.fields {
		f.setStyles(d.env.styles.isDark)
	}
}

// newConfirm builds a y/n question with [Yes] [No] buttons. [No] has focus, so an accidental enter doesn't discard
// or delete anything.
func newConfirm(e *env, title, text string, yes func() (tea.Cmd, error)) *dialog {
	d := newDialog(e, title)
	d.text = text
	d.buttons = []button{
		{label: "Yes", shortcut: keys.dialog.Yes},
		{label: "No", cancel: true, shortcut: keys.dialog.No},
	}
	d.onSubmit = func(dialogResult) (tea.Cmd, error) { return yes() }
	d.setFocus(1)
	return d
}

// Init focuses the first stop. It returns the cursor command of a text field.
func (d *dialog) Init() tea.Cmd { return d.setFocus(d.focus) }

func (d *dialog) stops() int { return len(d.fields) + len(d.buttons) }

func (d *dialog) setFocus(i int) tea.Cmd {
	n := d.stops()
	if n == 0 {
		return nil
	}
	if f := d.focusedField(); f != nil {
		f.blur()
	}
	d.focus = ((i % n) + n) % n
	if f := d.focusedField(); f != nil {
		return f.focus()
	}
	return nil
}

func (d *dialog) focusedField() *field {
	if d.focus < len(d.fields) {
		return d.fields[d.focus]
	}
	return nil
}

func (d *dialog) focusedButton() (button, bool) {
	i := d.focus - len(d.fields)
	if i >= 0 && i < len(d.buttons) {
		return d.buttons[i], true
	}
	return button{}, false
}

func (d *dialog) TextFocused() bool {
	f := d.focusedField()
	return f != nil && f.kind != fieldChoice
}

func (d *dialog) hasTextField() bool {
	for _, f := range d.fields {
		if f.kind != fieldChoice {
			return true
		}
	}
	return false
}

// defaultButton is the one enter and ctrl+s press: the first button that isn't a cancel button.
func (d *dialog) defaultButton() (button, bool) {
	for _, b := range d.buttons {
		if !b.cancel {
			return b, true
		}
	}
	return button{}, false
}

func (d *dialog) Update(msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case tea.KeyPressMsg:
		return d.handleKey(msg)
	case tea.MouseClickMsg:
		if hit := d.hitTest(msg); hit != nil {
			return d.Update(hit)
		}
		return nil
	case tea.MouseMsg:
		return nil
	case dialogButtonMsg:
		return d.press(msg.label)
	case dialogFieldMsg:
		return d.setFocus(msg.field)
	case dialogOptionMsg:
		cmd := d.setFocus(msg.field)
		if f := d.focusedField(); f != nil && f.kind == fieldChoice {
			f.choice = clamp(msg.option, 0, len(f.options)-1)
		}
		return cmd
	}
	// Anything else, such as the cursor blink, goes to the focused field.
	if f := d.focusedField(); f != nil {
		return f.update(msg)
	}
	return nil
}

func (d *dialog) handleKey(msg tea.KeyPressMsg) tea.Cmd {
	k := keys.dialog
	switch {
	case key.Matches(msg, k.Cancel):
		return d.dismiss()
	case key.Matches(msg, k.Submit) && len(d.fields) > 0:
		// Only forms take ctrl+s. In a y/n question the default is [Yes], and ctrl+s pressed out of habit
		// must not discard anything.
		return d.pressDefault()
	case key.Matches(msg, k.Next):
		return d.setFocus(d.focus + 1)
	case key.Matches(msg, k.Prev):
		return d.setFocus(d.focus - 1)
	}

	if b, ok := d.focusedButton(); ok {
		if key.Matches(msg, k.Confirm) {
			return d.press(b.label)
		}
	}
	if !d.hasTextField() {
		for _, b := range d.buttons {
			if key.Matches(msg, b.shortcut) {
				return d.press(b.label)
			}
		}
	}

	f := d.focusedField()
	if f == nil {
		return nil
	}
	switch f.kind {
	case fieldLine:
		if key.Matches(msg, k.Confirm) {
			return d.pressDefault()
		}
	case fieldChoice:
		switch {
		case key.Matches(msg, k.Confirm):
			return d.pressDefault()
		case key.Matches(msg, k.ChoiceLeft):
			f.choice = max(f.choice-1, 0)
		case key.Matches(msg, k.ChoiceRight):
			f.choice = min(f.choice+1, len(f.options)-1)
		}
		return nil
	}
	// In a multi-line field enter reaches the textarea, which inserts a newline.
	d.err = ""
	return f.update(msg)
}

func (d *dialog) pressDefault() tea.Cmd {
	if b, ok := d.defaultButton(); ok {
		return d.press(b.label)
	}
	return nil
}

func (d *dialog) dismiss() tea.Cmd {
	d.done = true
	if d.onCancel != nil {
		return d.onCancel()
	}
	return nil
}

func (d *dialog) press(label string) tea.Cmd {
	var b button
	found := false
	for _, c := range d.buttons {
		if c.label == label {
			b, found = c, true
			break
		}
	}
	if !found {
		return nil
	}
	if b.cancel {
		return d.dismiss()
	}

	values := make([]string, len(d.fields))
	for i, f := range d.fields {
		values[i] = f.value()
		if f.validate == nil {
			continue
		}
		if err := f.validate(values[i]); err != nil {
			d.err = err.Error()
			return d.setFocus(i)
		}
	}
	if d.onSubmit == nil {
		d.done = true
		return nil
	}
	cmd, err := d.onSubmit(dialogResult{button: label, values: values})
	if err != nil {
		d.err = err.Error()
		return nil
	}
	d.done = true
	return cmd
}

// hitTest turns a click into the semantic message for whatever was clicked, or nil.
func (d *dialog) hitTest(msg tea.MouseClickMsg) tea.Msg {
	if msg.Button != tea.MouseLeft {
		return nil
	}
	z := d.env.zones
	for _, b := range d.buttons {
		if z.hit(msg, buttonZone(b.label)) {
			return dialogButtonMsg{label: b.label}
		}
	}
	for i, f := range d.fields {
		for j := range f.options {
			if z.hit(msg, optionZone(i, j)) {
				return dialogOptionMsg{field: i, option: j}
			}
		}
		if z.hit(msg, fieldZone(i)) {
			return dialogFieldMsg{field: i}
		}
	}
	return nil
}

func buttonZone(label string) string { return "btn:" + label }
func fieldZone(i int) string         { return fmt.Sprintf("field:%d", i) }
func optionZone(i, j int) string     { return fmt.Sprintf("opt:%d:%d", i, j) }

// Keys lists the keys that work in this dialog.
func (d *dialog) Keys() keyHelp {
	k := keys.dialog
	var b []key.Binding
	if d.stops() > 1 {
		b = append(b, k.Next, k.Prev)
	}
	for _, f := range d.fields {
		if f.kind == fieldChoice {
			b = append(b, k.ChoiceLeft)
			break
		}
	}
	b = append(b, k.Confirm)
	if len(d.fields) > 0 {
		b = append(b, k.Submit)
	}
	if !d.hasTextField() {
		for _, btn := range d.buttons {
			if len(btn.shortcut.Keys()) > 0 {
				b = append(b, btn.shortcut)
			}
		}
	}
	b = append(b, k.Cancel)
	return keyHelp{short: b, full: [][]key.Binding{b}}
}

// View renders the dialog box, at most maxWidth columns wide.
func (d *dialog) View(maxWidth int) string {
	s := d.env.styles
	z := d.env.zones
	// The box adds a border and one column of padding on each side.
	inner := max(min(dialogMaxWidth, maxWidth-4)-4, 10)

	var parts []string
	parts = append(parts, s.title.Render(d.title))
	if d.text != "" {
		parts = append(parts, lipgloss.NewStyle().Width(inner).Render(d.text))
	}
	for i, f := range d.fields {
		label := s.label
		if i == d.focus {
			label = s.labelFocused
		}
		var body string
		switch f.kind {
		case fieldLine:
			setInputWidth(&f.input, inner-lipgloss.Width(f.input.Prompt)-1)
			body = f.input.View()
		case fieldText:
			f.area.SetWidth(inner)
			body = f.area.View()
		case fieldChoice:
			opts := make([]string, len(f.options))
			for j, o := range f.options {
				st := s.option
				if j == f.choice {
					st = s.optionSelected
				}
				opts[j] = z.mark(optionZone(i, j), st.Render(o))
			}
			body = lipgloss.JoinHorizontal(lipgloss.Top, opts...)
		}
		parts = append(parts, "", z.mark(fieldZone(i), label.Render(f.label)+"\n"+body))
	}
	if d.err != "" {
		parts = append(parts, "", s.errMsg.Width(inner).Render(d.err))
	}

	btns := make([]string, len(d.buttons))
	for i, b := range d.buttons {
		st := s.button
		if d.focus == len(d.fields)+i {
			st = s.buttonFocused
		}
		btns[i] = z.mark(buttonZone(b.label), st.Render(b.label))
		if i < len(d.buttons)-1 {
			btns[i] += " "
		}
	}
	parts = append(parts, "", lipgloss.JoinHorizontal(lipgloss.Top, btns...))

	return s.dialog.Width(inner + 4).Render(strings.Join(parts, "\n"))
}

func clamp(v, lo, hi int) int {
	if hi < lo {
		return lo
	}
	return min(max(v, lo), hi)
}
