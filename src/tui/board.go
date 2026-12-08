package tui

import (
	"fmt"
	"strings"

	"charm.land/bubbles/v2/help"
	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"board/tracker"
)

const (
	minBoardWidth     = 60
	columnGap         = 1
	columnHeaderLines = 2
	cardSummaryLines  = 2
	cardHeight        = 1 + cardSummaryLines + 2
	cardFrame         = 4
)

type boardScreen struct {
	env   *env
	key   string
	board tracker.Board

	// The selected column, and the selected card in it. row is 0 in an empty column.
	col, row int

	// The first visible card of each column. The wheel moves them without moving the selection, and the next key that
	// moves the selection scrolls back to it.
	offsets     []int
	wheelScroll bool // the wheel scrolled the selected column away from the selection
	visible     int  // cards that fit in a column, as of the last View; the wheel needs it to stay in range

	// pressed is the card the left button went down on, until it is released. Empty when none.
	pressed string
}

func newBoardScreen(e *env, key string) *boardScreen { return &boardScreen{env: e, key: key} }

// Reload reads the board again. The selection stays on the same task, even if it moved to another column. If the task
// is gone, the selection keeps its place, clamped to the column.
func (b *boardScreen) Reload() error {
	bd, err := b.env.deps.Service.Board(b.key)
	if err != nil {
		return err
	}
	prev, had := b.selected()
	b.board = bd
	if len(b.offsets) != len(bd.Columns) {
		b.offsets = make([]int, len(bd.Columns))
	}
	b.col = clamp(b.col, 0, len(bd.Columns)-1)
	b.row = clamp(b.row, 0, len(b.tasks(b.col))-1)
	if had {
		col := b.col
		b.selectID(prev.ID)
		if b.col != col {
			// The task moved elsewhere. The wheel scrolled the column it left, not the one it is in now.
			b.wheelScroll = false
		}
	}
	return nil
}

func (b *boardScreen) tasks(c int) []tracker.Task {
	if c < 0 || c >= len(b.board.Columns) {
		return nil
	}
	return b.board.Columns[c].Tasks
}

func (b *boardScreen) selected() (tracker.Task, bool) {
	ts := b.tasks(b.col)
	if b.row < 0 || b.row >= len(ts) {
		return tracker.Task{}, false
	}
	return ts[b.row], true
}

// find returns the column and row of the task with the given ID.
func (b *boardScreen) find(id string) (col, row int, ok bool) {
	for c, column := range b.board.Columns {
		for r, t := range column.Tasks {
			if t.ID == id {
				return c, r, true
			}
		}
	}
	return 0, 0, false
}

func (b *boardScreen) selectID(id string) {
	if c, r, ok := b.find(id); ok {
		b.col, b.row = c, r
	}
}

func (b *boardScreen) columnIndex(st tracker.Status) int {
	for c, column := range b.board.Columns {
		if column.Status == st {
			return c
		}
	}
	return -1
}

func (b *boardScreen) Update(msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case tea.KeyPressMsg:
		return b.handleKey(msg)
	case tea.MouseClickMsg:
		// A new press forgets the last one. Its release may never have reached the board, for example when a dialog
		// or the task view opened while the button was down, and a stale press would turn this click into a drop.
		b.pressed = ""
		if msg.Button != tea.MouseLeft {
			return nil
		}
		if hit := b.pressTarget(msg); hit != nil {
			return b.Update(hit)
		}
	case tea.MouseReleaseMsg:
		// Some terminals don't say which button was released, so any release ends the press.
		id := b.pressed
		b.pressed = ""
		if id == "" {
			return nil
		}
		if hit := b.dropTarget(msg, id); hit != nil {
			return b.Update(hit)
		}
	case tea.MouseWheelMsg:
		b.scroll(msg)
	case cardPressedMsg:
		b.pressed = msg.id
	case cardClickedMsg:
		// A click on the selected card opens it, so a double-click does too.
		if cur, ok := b.selected(); ok && cur.ID == msg.id {
			return b.openTask(msg.id, false)
		}
		b.selectID(msg.id)
		b.wheelScroll = false
	case cardDroppedMsg:
		return b.dropBefore(msg.id, msg.before)
	case columnDroppedMsg:
		c := b.columnIndex(msg.status)
		if c < 0 {
			return nil
		}
		return b.move(msg.id, msg.status, len(b.tasks(c)))
	case addClickedMsg:
		if c := b.columnIndex(msg.status); c >= 0 {
			b.selectColumn(c)
			return b.newTask()
		}
	}
	return nil
}

// pressTarget turns a left-button press into the semantic message for what is under it, or nil.
func (b *boardScreen) pressTarget(msg tea.MouseClickMsg) tea.Msg {
	z := b.env.zones
	for _, column := range b.board.Columns {
		if z.hit(msg, addZone(column.Status)) {
			return addClickedMsg{status: column.Status}
		}
		for _, t := range column.Tasks {
			if z.hit(msg, cardZone(t.ID)) {
				return cardPressedMsg{id: t.ID}
			}
		}
	}
	return nil
}

// dropTarget turns the release that ends a press on card id into a click, a drop, or nil when it was released
// outside the board.
func (b *boardScreen) dropTarget(msg tea.MouseReleaseMsg, id string) tea.Msg {
	z := b.env.zones
	// Cards lie inside columns, so they are checked first.
	for _, column := range b.board.Columns {
		for _, t := range column.Tasks {
			if !z.hit(msg, cardZone(t.ID)) {
				continue
			}
			if t.ID == id {
				return cardClickedMsg{id: id}
			}
			return cardDroppedMsg{id: id, before: t.ID}
		}
	}
	for _, column := range b.board.Columns {
		if z.hit(msg, columnZone(column.Status)) {
			return columnDroppedMsg{id: id, status: column.Status}
		}
	}
	return nil
}

func (b *boardScreen) handleKey(msg tea.KeyPressMsg) tea.Cmd {
	k := keys.board
	switch {
	case key.Matches(msg, k.Left):
		b.selectColumn(b.col - 1)
	case key.Matches(msg, k.Right):
		b.selectColumn(b.col + 1)
	case key.Matches(msg, keys.list.Up):
		b.selectRow(b.row - 1)
	case key.Matches(msg, keys.list.Down):
		b.selectRow(b.row + 1)
	case key.Matches(msg, k.Open):
		if t, ok := b.selected(); ok {
			return b.openTask(t.ID, false)
		}
	case key.Matches(msg, k.New):
		return b.newTask()
	case key.Matches(msg, k.MoveLeft):
		return b.moveToColumn(b.col - 1)
	case key.Matches(msg, k.MoveRight):
		return b.moveToColumn(b.col + 1)
	case key.Matches(msg, k.MoveUp):
		return b.reorder(-1)
	case key.Matches(msg, k.MoveDown):
		return b.reorder(1)
	case key.Matches(msg, k.Delete):
		return b.delete()
	case key.Matches(msg, k.Reload):
		return b.env.host.reload()
	}
	return nil
}

// selectColumn moves the selection to column c, keeping the row where the column allows.
func (b *boardScreen) selectColumn(c int) {
	b.col = clamp(c, 0, len(b.board.Columns)-1)
	b.row = clamp(b.row, 0, len(b.tasks(b.col))-1)
	b.wheelScroll = false
}

func (b *boardScreen) selectRow(r int) {
	b.row = clamp(r, 0, len(b.tasks(b.col))-1)
	b.wheelScroll = false
}

// moveToColumn moves the selected card to the end of column c, and the selection follows it.
func (b *boardScreen) moveToColumn(c int) tea.Cmd {
	t, ok := b.selected()
	if !ok || c < 0 || c >= len(b.board.Columns) {
		return nil
	}
	return b.move(t.ID, b.board.Columns[c].Status, len(b.tasks(c)))
}

// reorder moves the selected card delta places up or down its column.
func (b *boardScreen) reorder(delta int) tea.Cmd {
	t, ok := b.selected()
	r := b.row + delta
	if !ok || r < 0 || r >= len(b.tasks(b.col)) {
		return nil
	}
	return b.move(t.ID, t.Status, r)
}

// dropBefore moves the card with ID id so it sits just above the card with ID before, which may be in another column.
// As in MoveTask, the position is counted without the moved card.
func (b *boardScreen) dropBefore(id, before string) tea.Cmd {
	if id == before {
		return b.Update(cardClickedMsg{id: id})
	}
	c, _, ok := b.find(before)
	if !ok {
		return nil
	}
	pos := 0
	for _, t := range b.tasks(c) {
		if t.ID == before {
			break
		}
		if t.ID != id {
			pos++
		}
	}
	return b.move(id, b.board.Columns[c].Status, pos)
}

// move puts task id at position pos of the status column, and selects it there.
func (b *boardScreen) move(id string, status tracker.Status, pos int) tea.Cmd {
	if err := b.env.deps.Service.MoveTask(id, status, pos); err != nil {
		return b.failed(err, "task "+id)
	}
	return b.refresh(id)
}

// refresh reloads the board after a change made here, and selects the task with the given ID.
func (b *boardScreen) refresh(id string) tea.Cmd {
	if err := b.Reload(); err != nil {
		// The root shows the error, or goes back if the project is gone.
		return b.env.host.reload()
	}
	b.selectID(id)
	b.wheelScroll = false
	return nil
}

// failed shows why a change didn't happen, and reloads the board, because the error usually means it changed elsewhere.
// If the project itself is gone, the root goes back and says so instead.
func (b *boardScreen) failed(err error, subject string) tea.Cmd {
	status := b.env.host.setStatus(inlineError(err, subject).Error(), true)
	return tea.Batch(status, b.env.host.reload())
}

// openTask opens the task view on top of the board. created marks a task that was just created here.
func (b *boardScreen) openTask(id string, created bool) tea.Cmd {
	s := newTaskScreen(b.env, id, created)
	if err := s.Reload(); err != nil {
		return b.failed(err, "task "+id)
	}
	b.env.host.push(s)
	return s.Init()
}

// newTask asks for a summary, creates the task in the selected column and opens it, so there is never an unsaved
// new task.
func (b *boardScreen) newTask() tea.Cmd {
	if len(b.board.Columns) == 0 {
		return nil
	}
	st := b.board.Columns[b.col].Status
	d := newDialog(b.env, "New task in "+st.Label(), lineField("Summary", "").checked(notEmpty("summary")))
	d.onSubmit = func(r dialogResult) (tea.Cmd, error) {
		created, err := b.env.deps.Service.CreateTask(b.key, tracker.NewTask{Summary: r.values[0], Status: st})
		if err != nil {
			return nil, inlineError(err, "project "+b.key)
		}
		// The board is reloaded again when the task view closes, so a failure here would show then.
		if b.Reload() == nil {
			b.selectID(created.Task.ID)
			b.wheelScroll = false
		}
		return b.openTask(created.Task.ID, true), nil
	}
	return b.env.host.openDialog(d)
}

// delete asks before deleting the selected task.
func (b *boardScreen) delete() tea.Cmd {
	t, ok := b.selected()
	if !ok {
		return nil
	}
	id := t.ID
	text := fmt.Sprintf("This permanently deletes %s (%s) with its comments and links. It can't be undone.", id, t.Summary)
	d := newConfirm(b.env, "Delete task "+id+"?", text, func() (tea.Cmd, error) {
		if err := b.env.deps.Service.DeleteTask(id); err != nil {
			return nil, inlineError(err, "task "+id)
		}
		// The selection keeps its place, so the next card down is selected.
		if err := b.Reload(); err != nil {
			return b.env.host.reload(), nil
		}
		b.wheelScroll = false
		return b.env.host.setStatus("Deleted "+id, false), nil
	})
	return b.env.host.openDialog(d)
}

func (b *boardScreen) scroll(msg tea.MouseWheelMsg) {
	delta := 0
	switch msg.Button {
	case tea.MouseWheelUp:
		delta = -1
	case tea.MouseWheelDown:
		delta = 1
	}
	if delta == 0 {
		return
	}
	for c, column := range b.board.Columns {
		if b.env.zones.hit(msg, columnZone(column.Status)) {
			b.offsets[c] = clamp(b.offsets[c]+delta, 0, len(column.Tasks)-b.visible)
			if c == b.col {
				b.wheelScroll = true
			}
			return
		}
	}
}

func (b *boardScreen) View(width, height int) string {
	if width < minBoardWidth {
		return b.env.styles.muted.Render(fmt.Sprintf("Terminal too small: the board needs at least %d columns.", minBoardWidth))
	}
	n := len(b.board.Columns)
	if n == 0 {
		return ""
	}
	// One line under the cards is kept for the "more cards" indicator.
	b.visible = max((height-columnHeaderLines-1)/cardHeight, 0)

	inner := width - columnGap*(n-1)
	gap := lipgloss.NewStyle().Width(columnGap).Height(height).Render("")
	parts := make([]string, 0, 2*n-1)
	for c := range b.board.Columns {
		w := inner / n
		if c < inner%n {
			w++
		}
		if c > 0 {
			parts = append(parts, gap)
		}
		parts = append(parts, b.column(c, w, height))
	}
	return lipgloss.JoinHorizontal(lipgloss.Top, parts...)
}

// column renders column c exactly w cells wide and h lines tall.
func (b *boardScreen) column(c, w, h int) string {
	s := b.env.styles
	z := b.env.zones
	column := b.board.Columns[c]
	ts := column.Tasks
	isSel := c == b.col

	headSt := s.colHeader
	if isSel {
		headSt = s.colHeaderSelected
	}
	plus := z.mark(addZone(column.Status), s.addButton.Render("+"))
	// A narrow column cuts the status label, never the count.
	count := fmt.Sprint(len(ts))
	label := truncate(column.Status.Label(), w-lipgloss.Width(count)-3) + " " + count
	header := headSt.Render(label) + strings.Repeat(" ", max(w-lipgloss.Width(label)-1, 1)) + plus
	lines := []string{header, s.colRule.Render(strings.Repeat("─", w))}

	// Keep the selected card visible, unless the wheel has scrolled away from it.
	off := b.offsets[c]
	if isSel && !b.wheelScroll && len(ts) > 0 {
		off = clamp(off, b.row-b.visible+1, b.row)
	}
	off = clamp(off, 0, len(ts)-b.visible)
	b.offsets[c] = off
	end := min(off+b.visible, len(ts))

	for r := off; r < end; r++ {
		lines = append(lines, b.card(ts[r], isSel && r == b.row, w))
	}
	if len(ts) == 0 {
		lines = append(lines, s.muted.Render("No tasks"))
	}
	if more := moreText(off, len(ts)-end); more != "" {
		lines = append(lines, s.muted.Render(more))
	}

	block := lipgloss.NewStyle().Width(w).Height(h).Render(strings.Join(lines, "\n"))
	return z.mark(columnZone(column.Status), block)
}

// moreText says how many cards are scrolled out of view above and below, or "" when none are.
func moreText(above, below int) string {
	var parts []string
	if above > 0 {
		parts = append(parts, fmt.Sprintf("▲ %d", above))
	}
	if below > 0 {
		parts = append(parts, fmt.Sprintf("▼ %d", below))
	}
	return strings.Join(parts, "  ")
}

// card renders one task w cells wide: its ID and its summary wrapped to two lines.
func (b *boardScreen) card(t tracker.Task, selected bool, w int) string {
	s := b.env.styles
	box, idSt := s.card, s.cardID
	if selected {
		box, idSt = s.cardSelected, s.cardIDSelected
	}
	inner := max(w-cardFrame, 1)
	lines := wrapText(t.Summary, inner, cardSummaryLines)
	for len(lines) < cardSummaryLines {
		lines = append(lines, "")
	}
	content := idSt.Render(truncate(t.ID, inner)) + "\n" + strings.Join(lines, "\n")
	return b.env.zones.mark(cardZone(t.ID), box.Width(w).Render(content))
}

// wrapText wraps s at spaces into at most n lines of at most w cells. A word longer than a line is broken, and text
// that doesn't fit ends in "…".
func wrapText(s string, w, n int) []string {
	if w <= 0 || n <= 0 {
		return nil
	}
	var lines []string
	line := ""
	for word := range strings.FieldsSeq(s) {
		for lipgloss.Width(word) > w {
			if line != "" {
				lines = append(lines, line)
				line = ""
			}
			head, tail := splitWidth(word, w)
			lines = append(lines, head)
			word = tail
		}
		switch {
		case line == "":
			line = word
		case lipgloss.Width(line)+1+lipgloss.Width(word) <= w:
			line += " " + word
		default:
			lines = append(lines, line)
			line = word
		}
	}
	if line != "" {
		lines = append(lines, line)
	}
	if len(lines) > n {
		lines = lines[:n]
		lines[n-1] = truncate(lines[n-1]+"…", w)
	}
	return lines
}

// splitWidth splits s after the most runes that fit in w cells, but after at least one rune, so a wide rune in
// a narrow line still makes progress.
func splitWidth(s string, w int) (head, tail string) {
	r := []rune(s)
	i := 1
	for i < len(r) && lipgloss.Width(string(r[:i+1])) <= w {
		i++
	}
	return string(r[:i]), string(r[i:])
}

func (b *boardScreen) TextFocused() bool { return false }
func (b *boardScreen) Crumb() string     { return b.key }
func (b *boardScreen) Kind() screenKind  { return kindBoard }

func (b *boardScreen) Keys() help.KeyMap {
	k := keys.board
	return keyHelp{
		short: []key.Binding{k.Left, keys.list.Up, k.Open, k.New, k.MoveLeft, k.Delete},
		full: [][]key.Binding{
			{k.Left, keys.list.Up, k.Open, k.New},
			{k.MoveLeft, k.MoveUp, k.Delete, k.Reload},
		},
	}
}

func cardZone(id string) string           { return "card:" + id }
func columnZone(st tracker.Status) string { return "col:" + string(st) }
func addZone(st tracker.Status) string    { return "add:" + string(st) }
