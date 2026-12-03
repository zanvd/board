package tui

import (
	"context"
	"fmt"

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
	DataDir  string // the description's temp file goes here; without it the external editor is off
	Version  string
	Editor   EditorLauncher // nil turns the external editor off
}

// Run shows the UI until the user quits.
func Run(d Deps) error {
	m := newModel(d)
	defer m.env.zones.close()
	// Fail before the UI starts if the data can't be read. Showing an empty list would look like lost data.
	if err := m.top().Reload(); err != nil {
		return fmt.Errorf("load projects: %w", err)
	}
	_, err := tea.NewProgram(m).Run()
	return err
}
