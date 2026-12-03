package tui

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"charm.land/bubbles/v2/help"
	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"board/tracker"
)

const (
	appName   = "board"
	statusTTL = 4 * time.Second

	quitDialogID = "quit"
)

// The header tabs, in order.
const (
	tabProjects = "Projects"
	tabBoard    = "Board"
	tabSettings = "Settings"
)

var tabs = []string{tabProjects, tabBoard, tabSettings}

// Model is the root model. It owns the navigation stack, the open dialog, the header and the footer, and
// passes everything else to the screen on top of the stack.
type Model struct {
	env    *env
	stack  []screen // never empty; stack[0] is Projects
	dialog *dialog

	width, height int
	help          help.Model
	showFullHelp  bool

	status    string
	statusErr bool
	statusSeq int           // identifies the current status message, so an older clear timer can't clear it
	statusTTL time.Duration // how long a status message stays
	banner    string
}

func newModel(d Deps) *Model {
	st := newStyles(true) // until the terminal reports its background
	m := &Model{help: help.New(), statusTTL: statusTTL}
	m.help.Styles = st.help
	m.env = &env{deps: d, styles: &st, zones: newZones(), host: m}
	m.stack = []screen{newProjectsScreen(m.env)}
	return m
}

func (m *Model) Init() tea.Cmd {
	cmds := []tea.Cmd{tea.RequestBackgroundColor, m.waitForChange()}
	if m.env.deps.Startup.CheckUpdatesOnStartup {
		cmds = append(cmds, m.env.checkUpdates(true))
	}
	return tea.Batch(cmds...)
}

func (m *Model) top() screen { return m.stack[len(m.stack)-1] }

// waitForChange waits in the background for the next Watch signal.
func (m *Model) waitForChange() tea.Cmd {
	ch := m.env.deps.Changes
	if ch == nil {
		return nil
	}
	return func() tea.Msg {
		if _, ok := <-ch; !ok {
			// main cancels Watch only after the UI has exited, so a close while the UI runs means a
			// query failed.
			return watchStoppedMsg{}
		}
		return dataChangedMsg{}
	}
}

func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.help.SetWidth(msg.Width)
		return m, nil
	case tea.BackgroundColorMsg:
		*m.env.styles = newStyles(msg.IsDark())
		m.help.Styles = m.env.styles.help
		if m.dialog != nil {
			m.dialog.restyle()
		}
		for _, s := range m.stack {
			if r, ok := s.(restyler); ok {
				r.restyle()
			}
		}
		return m, nil
	case dataChangedMsg:
		return m, tea.Batch(m.reload(), m.waitForChange())
	case watchStoppedMsg:
		return m, m.setStatus("Live refresh stopped: changes from other windows won't show until board restarts", true)
	case clearStatusMsg:
		if msg.seq == m.statusSeq {
			m.status = ""
		}
		return m, nil
	case updateResultMsg:
		return m, m.handleUpdateResult(msg)
	case tabClickedMsg:
		if m.dialog != nil {
			return m, nil // the dialog is modal
		}
		return m, m.clickTab(msg.tab)
	case tea.KeyPressMsg:
		return m, m.handleKey(msg)
	case tea.MouseMsg:
		return m, m.handleMouse(msg)
	}

	// User input is for whatever has focus, and an open dialog is modal.
	if m.dialog != nil && isInput(msg) {
		return m, m.updateDialog(msg)
	}

	// Anything else, such as a cursor blink or a finished background command, goes to the dialog and the  screen;
	// each ignores what isn't meant for it.
	var cmds []tea.Cmd
	if m.dialog != nil {
		cmds = append(cmds, m.updateDialog(msg))
	}
	cmds = append(cmds, m.top().Update(msg))
	return m, tea.Batch(cmds...)
}

// isInput reports whether msg is user input other than key presses and mouse events, which are routed separately.
func isInput(msg tea.Msg) bool {
	switch msg.(type) {
	case tea.PasteMsg, tea.PasteStartMsg, tea.PasteEndMsg, tea.KeyReleaseMsg:
		return true
	}
	return false
}

func (m *Model) handleKey(msg tea.KeyPressMsg) tea.Cmd {
	g := keys.global
	if key.Matches(msg, g.Interrupt) {
		return m.quit(true)
	}
	if m.dialog != nil {
		return m.updateDialog(msg)
	}
	if key.Matches(msg, g.Back) {
		return m.back()
	}
	if !m.top().TextFocused() {
		switch {
		case key.Matches(msg, g.Help):
			m.showFullHelp = !m.showFullHelp
			return nil
		case key.Matches(msg, g.Quit):
			return m.quit(false)
		case key.Matches(msg, g.Settings):
			return m.openSettings()
		}
	}
	return m.top().Update(msg)
}

func (m *Model) handleMouse(msg tea.MouseMsg) tea.Cmd {
	if m.dialog != nil {
		return m.updateDialog(msg)
	}
	if click, ok := msg.(tea.MouseClickMsg); ok && click.Button == tea.MouseLeft {
		for _, t := range tabs {
			if m.env.zones.hit(msg, tabZone(t)) {
				_, cmd := m.Update(tabClickedMsg{tab: t})
				return cmd
			}
		}
	}
	return m.top().Update(msg)
}

func (m *Model) updateDialog(msg tea.Msg) tea.Cmd {
	d := m.dialog
	cmd := d.Update(msg)
	// The dialog's handler may have opened another dialog; only close the one that finished.
	if d.done && m.dialog == d {
		m.dialog = nil
	}
	return cmd
}

// openDialog shows d on top of the screen, replacing any open dialog.
func (m *Model) openDialog(d *dialog) tea.Cmd {
	m.dialog = d
	return d.Init()
}

// setStatus shows a message in the footer for a few seconds.
func (m *Model) setStatus(text string, isErr bool) tea.Cmd {
	m.statusSeq++
	seq := m.statusSeq
	m.status, m.statusErr = text, isErr
	return tea.Tick(m.statusTTL, func(time.Time) tea.Msg { return clearStatusMsg{seq: seq} })
}

func (m *Model) handleUpdateResult(msg updateResultMsg) tea.Cmd {
	if msg.err == nil && msg.result.Newer {
		m.banner = fmt.Sprintf("Update available: %s  %s  (pull and rebuild)", msg.result.Latest, msg.result.URL)
	}
	if msg.startup {
		return nil // the startup check stays silent unless there is a newer release
	}
	return m.top().Update(msg)
}

// reload refreshes the screen on top. If its project or task was deleted elsewhere, it shows a message and goes back,
// and repeats that for the screen below.
func (m *Model) reload() tea.Cmd {
	var deleted string
	for {
		err := m.top().Reload()
		if err == nil {
			if deleted == "" {
				return nil
			}
			return m.setStatus(deleted, true)
		}
		if !errors.Is(err, tracker.ErrNotFound) || len(m.stack) == 1 {
			text := err.Error()
			if deleted != "" {
				// Keep saying why the screen closed, or the user is left wondering where it went.
				text = deleted + "; " + text
			}
			return m.setStatus(text, true)
		}
		deleted = m.top().Crumb() + " was deleted in another window"
		m.stack = m.stack[:len(m.stack)-1]
		// A dialog belonged to the screen that is gone.
		m.dialog = nil
	}
}

// push opens s on top of the stack.
func (m *Model) push(s screen) {
	m.stack = append(m.stack, s)
}

// replace puts s in place of the screen on top, so that moving between tasks doesn't pile up screens to go back
// through. The caller asks about unsaved changes first.
func (m *Model) replace(s screen) {
	m.stack[len(m.stack)-1] = s
}

// back closes the screen on top. On Projects it does nothing.
func (m *Model) back() tea.Cmd {
	return m.leaveTo(len(m.stack) - 2)
}

// leaveTo closes every screen above index i, asking first if one of them has unsaved changes.
func (m *Model) leaveTo(i int) tea.Cmd {
	if i < 0 || i >= len(m.stack)-1 {
		return nil
	}
	if m.unsavedAbove(i) {
		return m.openDialog(newConfirm(m.env, "Discard unsaved changes?", "", func() (tea.Cmd, error) {
			return m.truncate(i), nil
		}))
	}
	return m.truncate(i)
}

func (m *Model) truncate(i int) tea.Cmd {
	if i+1 < len(m.stack) {
		m.stack = m.stack[:i+1]
		// A dialog belongs to the screen on top, which is gone.
		m.dialog = nil
	}
	cmd := m.reload()
	if s, ok := m.top().(initScreen); ok {
		cmd = tea.Batch(cmd, s.Init())
	}
	return cmd
}

// unsavedAbove reports whether a screen above index i has unsaved changes.
func (m *Model) unsavedAbove(i int) bool {
	for _, s := range m.stack[i+1:] {
		if u, ok := s.(unsavedScreen); ok && u.Unsaved() {
			return true
		}
	}
	return false
}

// quit ends the app, asking first if there are unsaved changes. ctrl+c (interrupt) in that question quits anyway.
// Answering no brings back the dialog that was open before, with what was typed in it.
func (m *Model) quit(interrupt bool) tea.Cmd {
	if interrupt && m.dialog != nil && m.dialog.id == quitDialogID {
		return tea.Quit
	}
	if !m.unsavedAbove(-1) {
		return tea.Quit
	}
	d := newConfirm(m.env, "Discard unsaved changes and quit?", "", func() (tea.Cmd, error) {
		return tea.Quit, nil
	})
	d.id = quitDialogID
	if prev := m.dialog; prev != nil {
		d.onCancel = func() tea.Cmd {
			m.dialog = prev
			// The terminal may have reported its background meanwhile, and the cursor blink stopped when prev lost
			// focus to the question.
			prev.restyle()
			return prev.Init()
		}
	}
	return m.openDialog(d)
}

func (m *Model) openSettings() tea.Cmd {
	if m.top().Kind() == kindSettings {
		return nil
	}
	s := newSettingsScreen(m.env)
	if err := s.Reload(); err != nil {
		return m.setStatus(err.Error(), true)
	}
	m.push(s)
	return nil
}

// boardIndex is the stack index of the open board, or -1 when no project is open.
func (m *Model) boardIndex() int {
	for i, v := range slices.Backward(m.stack) {
		if v.Kind() == kindBoard {
			return i
		}
	}
	return -1
}

func (m *Model) clickTab(tab string) tea.Cmd {
	switch tab {
	case tabProjects:
		return m.leaveTo(0)
	case tabBoard:
		return m.leaveTo(m.boardIndex()) // does nothing when no board is open
	case tabSettings:
		return m.openSettings()
	}
	return nil
}

func tabZone(name string) string { return "tab:" + name }

func (m *Model) activeTab() string {
	switch m.top().Kind() {
	case kindBoard, kindTask:
		return tabBoard
	case kindSettings:
		return tabSettings
	default:
		return tabProjects
	}
}

// helpKeys lists the keys that work right now: the dialog's, or the screen's plus the global ones.
func (m *Model) helpKeys() help.KeyMap {
	if m.dialog != nil {
		k := m.dialog.Keys()
		return joinHelp(k, keyHelp{short: []key.Binding{keys.global.Interrupt}, full: [][]key.Binding{{keys.global.Interrupt}}})
	}
	return joinHelp(m.top().Keys(), globalHelp(m.top().TextFocused()))
}

func (m *Model) View() tea.View {
	v := tea.NewView(m.env.zones.scan(m.render()))
	v.AltScreen = true
	v.MouseMode = tea.MouseModeCellMotion
	return v
}

func (m *Model) render() string {
	if m.width == 0 || m.height == 0 {
		return ""
	}
	header := m.header()
	footer := m.footer()
	bodyH := max(m.height-lipgloss.Height(header)-lipgloss.Height(footer)-1, 0)

	var body string
	switch {
	case bodyH == 0:
		// Nothing fits, and a style's MaxHeight(0) wouldn't clip, so leave the body out.
		return lipgloss.JoinVertical(lipgloss.Left, header, "", footer)
	case m.dialog != nil:
		body = lipgloss.Place(m.width, bodyH, lipgloss.Center, lipgloss.Center, m.dialog.View(m.width))
	default:
		body = m.top().View(m.width, bodyH)
	}
	body = lipgloss.NewStyle().Width(m.width).Height(bodyH).MaxHeight(bodyH).Render(body)

	return lipgloss.JoinVertical(lipgloss.Left, header, "", body, footer)
}

func (m *Model) header() string {
	s := m.env.styles
	crumbs := make([]string, len(m.stack))
	for i, sc := range m.stack {
		crumbs[i] = sc.Crumb()
	}
	left := s.appName.Render(appName) + "  " + s.crumb.Render(strings.Join(crumbs, " › "))

	active := m.activeTab()
	hasBoard := m.boardIndex() >= 0
	rendered := make([]string, len(tabs))
	for i, t := range tabs {
		st := s.tab
		switch {
		case t == active:
			st = s.tabActive
		case t == tabBoard && !hasBoard:
			st = s.tabDimmed
		}
		rendered[i] = m.env.zones.mark(tabZone(t), st.Render(t))
	}
	right := strings.Join(rendered, " ")

	gap := max(m.width-lipgloss.Width(left)-lipgloss.Width(right), 1)
	return left + strings.Repeat(" ", gap) + right
}

func (m *Model) footer() string {
	s := m.env.styles
	var lines []string
	if m.status != "" {
		st := s.status
		if m.statusErr {
			st = s.errMsg
		}
		lines = append(lines, st.Width(m.width).Render(m.status))
	}
	if m.banner != "" {
		lines = append(lines, s.banner.Render(m.banner))
	}
	m.help.ShowAll = m.showFullHelp
	lines = append(lines, m.help.View(m.helpKeys()))
	return strings.Join(lines, "\n")
}
