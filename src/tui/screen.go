package tui

import (
	"context"

	"charm.land/bubbles/v2/help"
	tea "charm.land/bubbletea/v2"
)

type screenKind int

const (
	kindProjects screenKind = iota
	kindBoard
	kindTask
	kindSettings
)

// screen is one entry of the navigation stack. Screens are pointers and change in place.
type screen interface {
	// Update handles a message the root didn't handle itself.
	Update(msg tea.Msg) tea.Cmd
	// View renders the screen into the body area.
	View(width, height int) string
	// Reload reads the screen's data again, keeping the selection where it can. An error wrapping tracker.ErrNotFound
	// means the screen's own project or task is gone, and the root goes back.
	Reload() error
	// TextFocused reports whether a text field has focus, which turns off the global letter keys.
	TextFocused() bool
	// Crumb is the screen's part of the breadcrumb.
	Crumb() string
	// Keys lists the screen's own bindings for the help.
	Keys() help.KeyMap
	Kind() screenKind
}

// unsavedScreen is implemented by screens that can hold unsaved changes. The root asks before such a screen is closed
// or the app quits.
type unsavedScreen interface {
	Unsaved() bool
}

// restyler is implemented by screens with text fields, which keep their own copy of the light or dark styles. The root
// calls it when the terminal reports its background.
type restyler interface {
	restyle()
}

// initScreen is implemented by screens with text fields. Init focuses the field that has focus and returns its cursor
// blink. The root calls it when such a screen shows again, because the blink stops while another screen covers it.
type initScreen interface {
	Init() tea.Cmd
}

// host is what a screen can ask of the root model.
type host interface {
	push(s screen)
	// replace puts s in place of the screen on top.
	replace(s screen)
	back() tea.Cmd
	openDialog(d *dialog) tea.Cmd
	setStatus(text string, isErr bool) tea.Cmd
	// reload refreshes the screen on top, going back if its project or task is gone, and shows any error.
	reload() tea.Cmd
}

// env is shared by the root model, its screens and its dialogs.
type env struct {
	deps   Deps
	styles *styles
	zones  *zones
	host   host
}

func (e *env) checkUpdates(startup bool) tea.Cmd {
	c := e.deps.Checker
	if c == nil {
		return nil
	}
	return func() tea.Msg {
		res, err := c.Check(context.Background())
		return updateResultMsg{result: res, err: err, startup: startup}
	}
}
