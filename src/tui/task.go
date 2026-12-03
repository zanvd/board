package tui

import (
	"charm.land/bubbles/v2/help"
	tea "charm.land/bubbletea/v2"
)

type taskScreen struct {
	env *env
	id  string
	// created marks a task that was just created from the board. Its view opens with focus in Description.
	created bool
}

func newTaskScreen(e *env, id string, created bool) *taskScreen {
	return &taskScreen{env: e, id: id, created: created}
}

func (t *taskScreen) Update(tea.Msg) tea.Cmd { return nil }

func (t *taskScreen) View(width, height int) string {
	return t.env.styles.muted.Render("The task view for " + t.id + " isn't built yet.")
}

func (t *taskScreen) Reload() error {
	_, err := t.env.deps.Service.Task(t.id)
	return err
}

func (t *taskScreen) TextFocused() bool { return false }
func (t *taskScreen) Crumb() string     { return t.id }
func (t *taskScreen) Keys() help.KeyMap { return keyHelp{} }
func (t *taskScreen) Kind() screenKind  { return kindTask }
