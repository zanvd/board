package tui

import (
	"charm.land/bubbles/v2/help"
	tea "charm.land/bubbletea/v2"
)

type boardScreen struct {
	env *env
	key string
}

func newBoardScreen(e *env, key string) *boardScreen { return &boardScreen{env: e, key: key} }

func (b *boardScreen) Update(tea.Msg) tea.Cmd { return nil }

func (b *boardScreen) View(width, height int) string {
	return b.env.styles.muted.Render("The board for " + b.key + " isn't built yet.")
}

func (b *boardScreen) Reload() error {
	_, err := b.env.deps.Service.Board(b.key)
	return err
}

func (b *boardScreen) TextFocused() bool { return false }
func (b *boardScreen) Crumb() string     { return b.key }
func (b *boardScreen) Keys() help.KeyMap { return keyHelp{} }
func (b *boardScreen) Kind() screenKind  { return kindBoard }
