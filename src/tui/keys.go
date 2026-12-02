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

var keys = struct {
	global globalKeys
	dialog dialogKeys
}{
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
