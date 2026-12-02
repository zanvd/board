package tui

import (
	"context"

	tea "charm.land/bubbletea/v2"

	"board/config"
	"board/tracker"
	"board/update"
)

type UpdateChecker interface {
	Check(ctx context.Context) (update.Result, error)
}

type Deps struct {
	Service  *tracker.Service
	Settings config.Store
	Startup  config.Settings // settings loaded at startup
	Checker  UpdateChecker
	Changes  <-chan struct{} // signals commits by other connections; a nil channel turns live refresh off
	Author   string
	DBPath   string
	DataDir  string
	Version  string
}

// Run shows the UI until the user quits.
func Run(d Deps) error {
	m := newModel(d)
	defer m.env.zones.close()
	_, err := tea.NewProgram(m).Run()
	return err
}
