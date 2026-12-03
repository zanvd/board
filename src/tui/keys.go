package tui

import (
	"charm.land/bubbles/v2/help"
	"charm.land/bubbles/v2/key"
)

// Every key binding of the app is defined here, once. The help in the footer is generated from these same
// bindings, so what it shows always matches what the keys do.
//
// A pair such as ←/→ is two bindings. Only the first carries help text for the pair, and only that one is
// listed in a help.KeyMap, so the help shows the pair as one entry.

type globalKeys struct {
	Interrupt key.Binding // works with any focus
	Back      key.Binding // works with any focus
	Help      key.Binding // only when no text field has focus
	Quit      key.Binding // only when no text field has focus
	Settings  key.Binding // only when no text field has focus
}

type dialogKeys struct {
	Next        key.Binding
	Prev        key.Binding
	Confirm     key.Binding // in a multi-line field, enter inserts a newline instead
	Submit      key.Binding // confirms from any field
	Cancel      key.Binding
	ChoiceLeft  key.Binding // help text covers ChoiceRight too
	ChoiceRight key.Binding
	Yes         key.Binding // y/n confirmations only
	No          key.Binding
}

// listKeys move a cursor through a list. They are shared by every screen that has one.
type listKeys struct {
	Up   key.Binding
	Down key.Binding
}

type projectsKeys struct {
	Open   key.Binding
	New    key.Binding
	Rename key.Binding
	Delete key.Binding
}

type boardKeys struct {
	Left      key.Binding // help text covers Right too
	Right     key.Binding
	Open      key.Binding
	New       key.Binding
	MoveLeft  key.Binding // help text covers MoveRight too
	MoveRight key.Binding
	MoveUp    key.Binding // help text covers MoveDown too
	MoveDown  key.Binding
	Delete    key.Binding
	Reload    key.Binding
}

type taskKeys struct {
	Next        key.Binding // help text covers Prev too
	Prev        key.Binding
	StatusLeft  key.Binding // help text covers StatusRight too
	StatusRight key.Binding
	Save        key.Binding // works with any focus
	Editor      key.Binding // works with any focus
	AddLink     key.Binding // only when no text field has focus
	AddComment  key.Binding // only when no text field has focus
	Open        key.Binding // the rest work in the right pane only
	Edit        key.Binding
	Remove      key.Binding
}

type settingsKeys struct {
	Toggle key.Binding
}

var keys = struct {
	global   globalKeys
	dialog   dialogKeys
	list     listKeys
	projects projectsKeys
	board    boardKeys
	task     taskKeys
	settings settingsKeys
}{
	list: listKeys{
		Up:   key.NewBinding(key.WithKeys("up", "k"), key.WithHelp("↑/↓", "move")),
		Down: key.NewBinding(key.WithKeys("down", "j")),
	},
	projects: projectsKeys{
		Open:   key.NewBinding(key.WithKeys("enter"), key.WithHelp("enter", "open")),
		New:    key.NewBinding(key.WithKeys("n"), key.WithHelp("n", "new")),
		Rename: key.NewBinding(key.WithKeys("r"), key.WithHelp("r", "rename")),
		Delete: key.NewBinding(key.WithKeys("d"), key.WithHelp("d", "delete")),
	},
	board: boardKeys{
		Left:      key.NewBinding(key.WithKeys("left", "h"), key.WithHelp("←/→", "column")),
		Right:     key.NewBinding(key.WithKeys("right", "l")),
		Open:      key.NewBinding(key.WithKeys("enter"), key.WithHelp("enter", "open")),
		New:       key.NewBinding(key.WithKeys("n"), key.WithHelp("n", "new task")),
		MoveLeft:  key.NewBinding(key.WithKeys("shift+left", "H"), key.WithHelp("shift+←/→", "move to column")),
		MoveRight: key.NewBinding(key.WithKeys("shift+right", "L")),
		MoveUp:    key.NewBinding(key.WithKeys("shift+up", "K"), key.WithHelp("shift+↑/↓", "reorder")),
		MoveDown:  key.NewBinding(key.WithKeys("shift+down", "J")),
		Delete:    key.NewBinding(key.WithKeys("d"), key.WithHelp("d", "delete")),
		Reload:    key.NewBinding(key.WithKeys("r"), key.WithHelp("r", "reload")),
	},
	task: taskKeys{
		Next:        key.NewBinding(key.WithKeys("tab"), key.WithHelp("tab/shift+tab", "focus")),
		Prev:        key.NewBinding(key.WithKeys("shift+tab")),
		StatusLeft:  key.NewBinding(key.WithKeys("left"), key.WithHelp("←/→", "status")),
		StatusRight: key.NewBinding(key.WithKeys("right")),
		Save:        key.NewBinding(key.WithKeys("ctrl+s"), key.WithHelp("ctrl+s", "save")),
		Editor:      key.NewBinding(key.WithKeys("ctrl+e"), key.WithHelp("ctrl+e", "description in $EDITOR")),
		AddLink:     key.NewBinding(key.WithKeys("a"), key.WithHelp("a", "add link")),
		AddComment:  key.NewBinding(key.WithKeys("c"), key.WithHelp("c", "add comment")),
		Open:        key.NewBinding(key.WithKeys("enter"), key.WithHelp("enter", "open linked task")),
		Edit:        key.NewBinding(key.WithKeys("e"), key.WithHelp("e", "edit comment")),
		Remove:      key.NewBinding(key.WithKeys("x"), key.WithHelp("x", "remove")),
	},
	settings: settingsKeys{
		Toggle: key.NewBinding(key.WithKeys("enter", "space"), key.WithHelp("enter/space", "toggle or check")),
	},
	global: globalKeys{
		Interrupt: key.NewBinding(key.WithKeys("ctrl+c"), key.WithHelp("ctrl+c", "quit")),
		Back:      key.NewBinding(key.WithKeys("esc"), key.WithHelp("esc", "back")),
		Help:      key.NewBinding(key.WithKeys("?"), key.WithHelp("?", "help")),
		Quit:      key.NewBinding(key.WithKeys("q"), key.WithHelp("q", "quit")),
		Settings:  key.NewBinding(key.WithKeys("s"), key.WithHelp("s", "settings")),
	},
	dialog: dialogKeys{
		Next:        key.NewBinding(key.WithKeys("tab"), key.WithHelp("tab", "next field")),
		Prev:        key.NewBinding(key.WithKeys("shift+tab"), key.WithHelp("shift+tab", "previous field")),
		Confirm:     key.NewBinding(key.WithKeys("enter"), key.WithHelp("enter", "confirm")),
		Submit:      key.NewBinding(key.WithKeys("ctrl+s"), key.WithHelp("ctrl+s", "confirm from any field")),
		Cancel:      key.NewBinding(key.WithKeys("esc"), key.WithHelp("esc", "cancel")),
		ChoiceLeft:  key.NewBinding(key.WithKeys("left"), key.WithHelp("←/→", "choose")),
		ChoiceRight: key.NewBinding(key.WithKeys("right")),
		Yes:         key.NewBinding(key.WithKeys("y"), key.WithHelp("y", "yes")),
		No:          key.NewBinding(key.WithKeys("n"), key.WithHelp("n", "no")),
	},
}

type keyHelp struct {
	short []key.Binding
	full  [][]key.Binding
}

func (k keyHelp) ShortHelp() []key.Binding  { return k.short }
func (k keyHelp) FullHelp() [][]key.Binding { return k.full }

// globalHelp lists the global keys that work right now. The letter keys are left out while a text field has focus.
func globalHelp(textFocused bool) keyHelp {
	g := keys.global
	if textFocused {
		return keyHelp{
			short: []key.Binding{g.Back, g.Interrupt},
			full:  [][]key.Binding{{g.Back, g.Interrupt}},
		}
	}
	return keyHelp{
		short: []key.Binding{g.Help, g.Quit},
		full:  [][]key.Binding{{g.Back, g.Settings, g.Help, g.Quit, g.Interrupt}},
	}
}

// joinHelp puts a screen's keys first and the global keys after them.
func joinHelp(screen help.KeyMap, global keyHelp) keyHelp {
	out := keyHelp{}
	if screen != nil {
		out.short = append(out.short, screen.ShortHelp()...)
		out.full = append(out.full, screen.FullHelp()...)
	}
	out.short = append(out.short, global.short...)
	out.full = append(out.full, global.full...)
	return out
}
