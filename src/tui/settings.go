package tui

import (
	"strings"

	"charm.land/bubbles/v2/help"
	tea "charm.land/bubbletea/v2"
)

// settingsScreen shows the version and the database path.
type settingsScreen struct {
	env *env
}

func newSettingsScreen(e *env) *settingsScreen { return &settingsScreen{env: e} }

func (s *settingsScreen) Update(tea.Msg) tea.Cmd { return nil }

func (s *settingsScreen) View(width, height int) string {
	st := s.env.styles
	rows := []string{
		st.title.Render("board " + s.env.deps.Version),
		"",
		st.label.Render("Database") + "  " + s.env.deps.DBPath,
	}
	return strings.Join(rows, "\n")
}

func (s *settingsScreen) Reload() error     { return nil }
func (s *settingsScreen) TextFocused() bool { return false }
func (s *settingsScreen) Crumb() string     { return "Settings" }
func (s *settingsScreen) Keys() help.KeyMap { return keyHelp{} }
func (s *settingsScreen) Kind() screenKind  { return kindSettings }
