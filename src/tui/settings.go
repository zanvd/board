package tui

import (
	"errors"
	"fmt"
	"strings"

	"charm.land/bubbles/v2/help"
	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"

	"board/config"
	"board/update"
)

// settingRow is an active row of the Settings screen.
type settingRow int

const (
	rowStartupCheck settingRow = iota // toggle: check for updates on startup
	rowCheckNow                       // run the update check now
	settingRows
)

// labelWidth is the width of the label column, so the values line up.
const labelWidth = 32

// settingsScreen shows the version, the database path and the update settings.
type settingsScreen struct {
	env      *env
	settings config.Settings
	cursor   settingRow

	// The outcome of the last "Check now". While checking is true there is no result yet.
	checking    bool
	checkResult string
	checkFailed bool
}

func newSettingsScreen(e *env) *settingsScreen { return &settingsScreen{env: e} }

func (s *settingsScreen) Reload() error {
	cur, err := config.Load(s.env.deps.Settings)
	if err != nil {
		return err
	}
	s.settings = cur
	return nil
}

func (s *settingsScreen) Update(msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case tea.KeyPressMsg:
		switch {
		case key.Matches(msg, keys.list.Up):
			s.cursor = max(s.cursor-1, 0)
		case key.Matches(msg, keys.list.Down):
			s.cursor = min(s.cursor+1, settingRows-1)
		case key.Matches(msg, keys.settings.Toggle):
			return s.activate()
		}
	case tea.MouseClickMsg:
		if msg.Button != tea.MouseLeft {
			return nil
		}
		for r := range settingRows {
			if s.env.zones.hit(msg, settingZone(r)) {
				return s.Update(settingClickedMsg{row: r})
			}
		}
	case settingClickedMsg:
		if msg.row == s.cursor {
			return s.activate()
		}
		s.cursor = msg.row
	case updateResultMsg:
		s.showCheck(msg)
	}
	return nil
}

func (s *settingsScreen) activate() tea.Cmd {
	switch s.cursor {
	case rowStartupCheck:
		next := s.settings
		next.CheckUpdatesOnStartup = !next.CheckUpdatesOnStartup
		if err := config.Save(s.env.deps.Settings, next); err != nil {
			return s.env.host.setStatus("Couldn't save the setting: "+err.Error(), true)
		}
		s.settings = next
	case rowCheckNow:
		if s.checking {
			return nil
		}
		cmd := s.env.checkUpdates(false)
		if cmd == nil {
			s.checkResult, s.checkFailed = "No update checker is available.", true
			return nil
		}
		s.checking, s.checkResult, s.checkFailed = true, "", false
		return cmd
	}
	return nil
}

func (s *settingsScreen) showCheck(msg updateResultMsg) {
	s.checking = false
	s.checkFailed = msg.err != nil
	switch {
	case errors.Is(msg.err, update.ErrNotConfigured):
		s.checkResult = "This build has no update repository configured. Build with REPO=owner/name to turn the check on."
	case msg.err != nil:
		s.checkResult = "Update check failed: " + msg.err.Error()
	case msg.result.Newer:
		s.checkResult = fmt.Sprintf("A newer version is available: %s\n%s\nPull and rebuild to update.", msg.result.Latest, msg.result.URL)
	default:
		s.checkResult = fmt.Sprintf("Up to date. This build: %s. Latest release: %s.", s.env.deps.Version, msg.result.Latest)
	}
}

func (s *settingsScreen) View(width, height int) string {
	st := s.env.styles

	startup := "off"
	if s.settings.CheckUpdatesOnStartup {
		startup = "on"
	}
	rows := []string{
		st.title.Render("board " + s.env.deps.Version),
		"",
		"  " + st.label.Render(padRight("Database", labelWidth)) + s.env.deps.DBPath,
		s.row(rowStartupCheck, "Check for updates on startup", st.value.Render(startup)),
		s.row(rowCheckNow, "Check for updates now", ""),
	}

	// The outcome goes under the rows, wrapped so a long URL stays on screen.
	result := s.checkResult
	if s.checking {
		result = "Checking…"
	}
	if result != "" {
		style := st.muted
		if s.checkFailed {
			style = st.errMsg
		}
		rows = append(rows, "", style.Width(max(width-2, 1)).Render(result))
	}
	return strings.Join(rows, "\n")
}

func (s *settingsScreen) row(r settingRow, label, value string) string {
	st := s.env.styles
	prefix := "  "
	l := st.label.Render(padRight(label, labelWidth))
	if r == s.cursor {
		prefix = "> "
		l = st.selected.Render(padRight(label, labelWidth))
	}
	return s.env.zones.mark(settingZone(r), prefix+l+value)
}

func (s *settingsScreen) TextFocused() bool { return false }
func (s *settingsScreen) Crumb() string     { return "Settings" }
func (s *settingsScreen) Kind() screenKind  { return kindSettings }

func (s *settingsScreen) Keys() help.KeyMap {
	b := []key.Binding{keys.list.Up, keys.settings.Toggle}
	return keyHelp{short: b, full: [][]key.Binding{b}}
}

func settingZone(r settingRow) string { return fmt.Sprintf("setting:%d", r) }
