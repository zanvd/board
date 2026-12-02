package tui

import (
	"charm.land/bubbles/v2/help"
	tea "charm.land/bubbletea/v2"
)

// projectsScreen is the start screen.
type projectsScreen struct {
	env *env
}

func newProjectsScreen(e *env) *projectsScreen { return &projectsScreen{env: e} }

func (p *projectsScreen) Update(tea.Msg) tea.Cmd { return nil }

func (p *projectsScreen) View(width, height int) string {
	return p.env.styles.muted.Render("No projects yet.")
}

func (p *projectsScreen) Reload() error     { return nil }
func (p *projectsScreen) TextFocused() bool { return false }
func (p *projectsScreen) Crumb() string     { return "Projects" }
func (p *projectsScreen) Keys() help.KeyMap { return keyHelp{} }
func (p *projectsScreen) Kind() screenKind  { return kindProjects }
