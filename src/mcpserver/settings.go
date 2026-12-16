package mcpserver

import (
	"context"
	"errors"
	"fmt"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"board/config"
	"board/update"
)

func (s *Server) addSettingsTools() {
	addTool(s, &mcp.Tool{
		Name:        "get_settings",
		Description: "Shows the board's settings.",
		Annotations: readOnly(),
	}, s.getSettings)

	addTool(s, &mcp.Tool{
		Name:        "update_settings",
		Description: "Changes the board's settings and returns them as saved. A setting left out keeps its value.",
		Annotations: writes(),
	}, s.updateSettings)

	checkAnnotations := readOnly()
	checkAnnotations.OpenWorldHint = new(true)
	addTool(s, &mcp.Tool{
		Name: "check_for_update",
		Description: "Asks GitHub for the latest release of board and says whether it's newer than the running " +
			"version. If no repository is configured, nothing is checked and configured is false.",
		Annotations: checkAnnotations,
	}, s.checkForUpdate)
}

func (s *Server) getSettings(context.Context, struct{}) (settingsJSON, error) {
	st, err := config.Load(s.deps.Settings)
	if err != nil {
		return settingsJSON{}, err
	}
	return toSettings(st), nil
}

type updateSettingsInput struct {
	CheckUpdatesOnStartup *bool `json:"check_updates_on_startup,omitempty" jsonschema:"Whether board checks for a newer release when it starts."`
}

// updateSettings keeps omitted fields. The last writer wins, as in the TUI.
func (s *Server) updateSettings(_ context.Context, in updateSettingsInput) (settingsJSON, error) {
	st, err := config.Load(s.deps.Settings)
	if err != nil {
		return settingsJSON{}, err
	}
	if in.CheckUpdatesOnStartup != nil {
		st.CheckUpdatesOnStartup = *in.CheckUpdatesOnStartup
	}
	if err := config.Save(s.deps.Settings, st); err != nil {
		return settingsJSON{}, err
	}
	return toSettings(st), nil
}

func (s *Server) checkForUpdate(ctx context.Context, _ struct{}) (updateResultJSON, error) {
	res, err := s.deps.Checker.Check(ctx)
	switch {
	case errors.Is(err, update.ErrNotConfigured):
		return updateResultJSON{Current: s.deps.Version}, nil
	case err != nil:
		return updateResultJSON{}, fmt.Errorf("%w: %v", errUpstream, err)
	}
	return toUpdateResult(s.deps.Version, res), nil
}
