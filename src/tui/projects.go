package tui

import (
	"errors"
	"fmt"
	"strings"

	"charm.land/bubbles/v2/help"
	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"board/tracker"
)

// wheelStep is how many rows one tick of the mouse wheel scrolls.
const wheelStep = 3

// projectsScreen is the start screen: every project with its task counts.
type projectsScreen struct {
	env *env

	items  []tracker.ProjectSummary
	cursor int

	// The first visible row. The wheel moves it without moving the cursor, and the next key that moves the cursor
	// scrolls back to it.
	offset      int
	wheelScroll bool
	rows        int // rows that fit, as of the last View; the wheel needs it to stay in range
}

func newProjectsScreen(e *env) *projectsScreen { return &projectsScreen{env: e} }

func (p *projectsScreen) selected() (tracker.ProjectSummary, bool) {
	if p.cursor < 0 || p.cursor >= len(p.items) {
		return tracker.ProjectSummary{}, false
	}
	return p.items[p.cursor], true
}

// Reload reads the projects again. The selection stays on the same key, or keeps its index if that project is gone.
func (p *projectsScreen) Reload() error {
	items, err := p.env.deps.Service.ListProjects()
	if err != nil {
		return err
	}
	prev, had := p.selected()
	p.items = items
	p.cursor = clamp(p.cursor, 0, len(items)-1)
	if had {
		p.selectKey(prev.Project.Key)
	}
	return nil
}

// selectKey moves the cursor to the project with the given key, if it is there.
func (p *projectsScreen) selectKey(k string) {
	for i, it := range p.items {
		if it.Project.Key == k {
			p.cursor = i
			return
		}
	}
}

func (p *projectsScreen) Update(msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case tea.KeyPressMsg:
		return p.handleKey(msg)
	case tea.MouseClickMsg:
		if msg.Button != tea.MouseLeft {
			return nil
		}
		for _, it := range p.items {
			if p.env.zones.hit(msg, projectZone(it.Project.Key)) {
				return p.Update(projectClickedMsg{key: it.Project.Key})
			}
		}
	case tea.MouseWheelMsg:
		p.scroll(msg)
	case projectClickedMsg:
		// A click on the selected project opens it, so a double-click does too.
		if cur, ok := p.selected(); ok && cur.Project.Key == msg.key {
			return p.open()
		}
		p.selectKey(msg.key)
		p.wheelScroll = false
	}
	return nil
}

func (p *projectsScreen) handleKey(msg tea.KeyPressMsg) tea.Cmd {
	k := keys.projects
	switch {
	case key.Matches(msg, keys.list.Up):
		p.move(-1)
	case key.Matches(msg, keys.list.Down):
		p.move(1)
	case key.Matches(msg, k.Open):
		return p.open()
	case key.Matches(msg, k.New):
		return p.newProject()
	case key.Matches(msg, k.Rename):
		return p.rename()
	case key.Matches(msg, k.Delete):
		return p.delete()
	}
	return nil
}

func (p *projectsScreen) move(delta int) {
	p.cursor = clamp(p.cursor+delta, 0, len(p.items)-1)
	p.wheelScroll = false
}

func (p *projectsScreen) scroll(msg tea.MouseWheelMsg) {
	delta := 0
	switch msg.Button {
	case tea.MouseWheelUp:
		delta = -wheelStep
	case tea.MouseWheelDown:
		delta = wheelStep
	}
	if delta == 0 {
		return
	}
	p.offset = clamp(p.offset+delta, 0, len(p.items)-p.rows)
	p.wheelScroll = true
}

func (p *projectsScreen) open() tea.Cmd {
	it, ok := p.selected()
	if !ok {
		return nil
	}
	k := it.Project.Key
	b := newBoardScreen(p.env, k)
	if err := b.Reload(); err != nil {
		// Most likely the project was deleted in another window; the reload drops it from the list.
		return tea.Batch(p.env.host.setStatus(inlineError(err, "project "+k).Error(), true), p.env.host.reload())
	}
	p.env.host.push(b)
	return nil
}

func (p *projectsScreen) newProject() tea.Cmd {
	d := newDialog(p.env, "New project",
		lineField("Key (2-10 characters: A-Z first, then A-Z or 0-9)", "").uppercased().checked(validateKey),
		lineField("Name", "").checked(notEmpty("name")),
	)
	d.onSubmit = func(r dialogResult) (tea.Cmd, error) {
		pr, err := p.env.deps.Service.CreateProject(r.values[0], r.values[1])
		if err != nil {
			return nil, inlineError(err, "project "+r.values[0])
		}
		return p.reloadAndSelect(pr.Key, "Created project "+pr.Key), nil
	}
	return p.env.host.openDialog(d)
}

func (p *projectsScreen) rename() tea.Cmd {
	it, ok := p.selected()
	if !ok {
		return nil
	}
	k := it.Project.Key
	d := newDialog(p.env, "Rename project "+k, lineField("Name", it.Project.Name).checked(notEmpty("name")))
	d.onSubmit = func(r dialogResult) (tea.Cmd, error) {
		if err := p.env.deps.Service.RenameProject(k, r.values[0]); err != nil {
			return nil, inlineError(err, "project "+k)
		}
		return p.reloadAndSelect(k, "Renamed project "+k), nil
	}
	return p.env.host.openDialog(d)
}

// delete asks for the project's key, because it removes the project and all its tasks for good.
func (p *projectsScreen) delete() tea.Cmd {
	it, ok := p.selected()
	if !ok {
		return nil
	}
	k := it.Project.Key
	d := newDialog(p.env, "Delete project "+k,
		lineField("Type "+k+" to confirm", "").uppercased().checked(func(v string) error {
			if v != k {
				return fmt.Errorf("type %s to delete the project", k)
			}
			return nil
		}),
	)
	d.text = fmt.Sprintf("This permanently deletes %s (%s) and its %s. It can't be undone.",
		k, it.Project.Name, plural(totalTasks(it), "task"))
	d.buttons = []button{{label: "Delete"}, {label: "Cancel", cancel: true}}
	d.onSubmit = func(dialogResult) (tea.Cmd, error) {
		if err := p.env.deps.Service.DeleteProject(k); err != nil {
			return nil, inlineError(err, "project "+k)
		}
		return p.reloadAndSelect("", "Deleted project "+k), nil
	}
	return p.env.host.openDialog(d)
}

// reloadAndSelect reloads the list after a change made here, then selects key if it is there.
func (p *projectsScreen) reloadAndSelect(k, status string) tea.Cmd {
	if err := p.Reload(); err != nil {
		return p.env.host.setStatus(err.Error(), true)
	}
	p.selectKey(k)
	p.wheelScroll = false
	return p.env.host.setStatus(status, false)
}

func (p *projectsScreen) View(width, height int) string {
	s := p.env.styles
	if len(p.items) == 0 {
		return s.muted.Render("No projects yet. Press n to create your first project.")
	}
	p.rows = height

	// Keep the cursor visible, unless the wheel has scrolled away from it.
	if !p.wheelScroll {
		p.offset = clamp(p.offset, p.cursor-height+1, p.cursor)
	}
	p.offset = clamp(p.offset, 0, len(p.items)-height)
	end := min(p.offset+height, len(p.items))

	keyW := 0
	for _, it := range p.items {
		keyW = max(keyW, lipgloss.Width(it.Project.Key))
	}

	lines := make([]string, 0, end-p.offset)
	for i := p.offset; i < end; i++ {
		lines = append(lines, p.row(p.items[i], i == p.cursor, keyW, width))
	}
	return strings.Join(lines, "\n")
}

// row renders one project: "> KEY  Name        To Do 3  In Progress 1 ...", exactly width cells wide.
func (p *projectsScreen) row(it tracker.ProjectSummary, selected bool, keyW, width int) string {
	s := p.env.styles
	counts := countsText(it, false)
	prefix := "  "
	if selected {
		prefix = "> "
	}
	nameW := width - lipgloss.Width(prefix) - keyW - 2 - lipgloss.Width(counts) - 2
	if nameW < 10 {
		// Too narrow for the labels: show the numbers only.
		counts = countsText(it, true)
		nameW = max(width-lipgloss.Width(prefix)-keyW-2-lipgloss.Width(counts)-2, 0)
	}
	name := truncate(it.Project.Name, nameW)
	gap := max(width-lipgloss.Width(prefix)-keyW-2-lipgloss.Width(name)-lipgloss.Width(counts), 1)

	line := prefix + padRight(it.Project.Key, keyW) + "  " + name + strings.Repeat(" ", gap) + counts
	line = truncate(line, width)
	if selected {
		line = s.selected.Render(line)
	}
	return p.env.zones.mark(projectZone(it.Project.Key), line)
}

func (p *projectsScreen) TextFocused() bool { return false }
func (p *projectsScreen) Crumb() string     { return "Projects" }
func (p *projectsScreen) Kind() screenKind  { return kindProjects }

func (p *projectsScreen) Keys() help.KeyMap {
	k := keys.projects
	b := []key.Binding{keys.list.Up, k.Open, k.New, k.Rename, k.Delete}
	return keyHelp{short: b, full: [][]key.Binding{b}}
}

func projectZone(key string) string { return "project:" + key }

// countsText is the per-status task counts: "To Do 3  In Progress 1  ...", or just "3 1 0 2" when compact.
func countsText(it tracker.ProjectSummary, compact bool) string {
	parts := make([]string, len(tracker.Statuses))
	for i, st := range tracker.Statuses {
		if compact {
			parts[i] = fmt.Sprint(it.Counts[st])
		} else {
			parts[i] = fmt.Sprintf("%s %d", st.Label(), it.Counts[st])
		}
	}
	return strings.Join(parts, "  ")
}

func totalTasks(it tracker.ProjectSummary) int {
	n := 0
	for _, c := range it.Counts {
		n += c
	}
	return n
}

func plural(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return fmt.Sprintf("%d %ss", n, noun)
}

// truncate cuts s to at most w cells, ending in … when it had to cut.
func truncate(s string, w int) string {
	if lipgloss.Width(s) <= w {
		return s
	}
	if w <= 0 {
		return ""
	}
	r := []rune(s)
	for len(r) > 0 && lipgloss.Width(string(r))+1 > w {
		r = r[:len(r)-1]
	}
	return string(r) + "…"
}

func padRight(s string, w int) string {
	return s + strings.Repeat(" ", max(w-lipgloss.Width(s), 0))
}

// validateKey checks a project key as typed in a dialog. The message has no ErrInvalid suffix.
func validateKey(v string) error {
	if err := tracker.ValidateKey(v); err != nil {
		return errors.New(strings.TrimSuffix(err.Error(), ": "+tracker.ErrInvalid.Error()))
	}
	return nil
}

// notEmpty rejects text that is empty after trimming.
func notEmpty(what string) func(string) error {
	return func(v string) error {
		if strings.TrimSpace(v) == "" {
			return fmt.Errorf("%s must not be empty", what)
		}
		return nil
	}
}

// inlineError turns a service error into the short message a dialog shows. subject names what the operation was on,
// such as "project PROJ".
func inlineError(err error, subject string) error {
	switch {
	case errors.Is(err, tracker.ErrExists):
		return fmt.Errorf("%s already exists", subject)
	case errors.Is(err, tracker.ErrNotFound):
		return fmt.Errorf("%s no longer exists", subject)
	}
	return err
}
