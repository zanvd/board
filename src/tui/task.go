package tui

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	"charm.land/bubbles/v2/help"
	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/textarea"
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"board/tracker"
)

const (
	// taskWideWidth is the narrowest body that shows the two panes side by side. Below it, they are stacked.
	taskWideWidth = 100
	paneSep       = " │ "
	commentTime   = "2006-01-02 15:04"
	// leftFixedLines counts the left pane's lines besides the description: the state line, a label and a line each for
	// Summary and Status with a blank line after each, and the Description label.
	leftFixedLines = 8
	minDescHeight  = 3
	// kindWidth fits the longest link label, "Blocked by".
	kindWidth = 10

	summaryZone     = "task:summary"
	descriptionZone = "task:description"
	paneZone        = "task:pane"
)

// taskFocus is what has focus in the task view. tab moves through them in this order.
type taskFocus int

const (
	focusSummary taskFocus = iota
	focusStatus
	focusDescription
	focusPane // the right pane: links and comments
	taskFocusStops
)

// linkLabel names a link as this task sees it. The add-link dialog offers the same words, so a link shows up under
// the kind it was added with.
func linkLabel(k tracker.LinkKind) string {
	switch k {
	case tracker.LinkParent:
		return "Parent"
	case tracker.LinkChild:
		return "Child"
	case tracker.LinkBlocks:
		return "Blocks"
	case tracker.LinkBlockedBy:
		return "Blocked by"
	case tracker.LinkRelated:
		return "Related"
	}
	return string(k)
}

// paneItem is one entry of the right pane: a link or a comment.
type paneItem struct {
	isLink  bool
	link    tracker.LinkedTask
	comment tracker.Comment
}

// key identifies the item across reloads. It is also the item's zone ID.
func (it paneItem) key() string {
	if it.isLink {
		return linkZone(it.link.Kind, it.link.ID)
	}
	return commentZone(it.comment.ID)
}

// shownText is text put into an input, and the value the input made of it. Inputs turn tabs into spaces and drop
// control characters, so the value can differ from the stored text although the user changed nothing. Such text
// is saved as it was stored, and doesn't count as a change.
type shownText struct{ source, shown string }

// draft is the text an input's current value stands for.
func (s shownText) draft(value string) string {
	if value == s.shown {
		return s.source
	}
	return value
}

// taskScreen edits one task. Summary, status and description are a draft that ctrl+s saves; links and comments are
// saved as soon as they change.
type taskScreen struct {
	env *env
	id  string
	// created marks a task that was just created from the board. Its view opens with focus in Description.
	created bool

	// detail is the task as last loaded. Its links and comments are shown as they are, its summary, description and
	// status only once the draft takes them.
	detail tracker.TaskDetail
	items  []paneItem
	loaded bool

	// The draft. base is the stored version it started from; a save sends base.UpdatedAt, so a change made elsewhere
	// in the meantime is a conflict.
	base       tracker.Task
	summary    textinput.Model
	desc       textarea.Model
	status     tracker.Status
	summarySrc shownText
	descSrc    shownText

	focus  taskFocus
	cursor int // the selected item of the right pane

	// The right pane's first visible line. The wheel moves it without moving the cursor, and the next key that moves
	// the cursor scrolls back to it.
	offset      int
	wheelScroll bool
	paneRows    int // lines of the pane that fit, as of the last View
	paneLines   int // lines of the pane's content, as of the last View
}

func newTaskScreen(e *env, id string, created bool) *taskScreen {
	in := textinput.New()
	in.Prompt = "> "
	ta := textarea.New()
	ta.ShowLineNumbers = false
	// The default MaxHeight of 99 also stops typing at 99 lines. 0 lifts that; View sets the visible height.
	ta.MaxHeight = 0
	ta.Placeholder = "No description"

	t := &taskScreen{env: e, id: id, created: created, summary: in, desc: ta, focus: focusPane}
	if created {
		t.focus = focusDescription
	}
	t.restyle()
	t.setFocus(t.focus)
	return t
}

// Init returns the cursor command of the focused field. Whoever pushes the screen returns it.
func (t *taskScreen) Init() tea.Cmd { return t.setFocus(t.focus) }

func (t *taskScreen) restyle() {
	t.summary.SetStyles(textinput.DefaultStyles(t.env.styles.isDark))
	t.desc.SetStyles(textarea.DefaultStyles(t.env.styles.isDark))
}

// Reload reads the task again. Links and comments are replaced, and the selection stays on the same item, or keeps
// its index if that item is gone. A draft with unsaved changes is kept; otherwise the fields take the stored values
// if they changed elsewhere.
func (t *taskScreen) Reload() error {
	d, err := t.env.deps.Service.Task(t.id)
	if err != nil {
		return err
	}
	t.apply(d)
	return nil
}

func (t *taskScreen) apply(d tracker.TaskDetail) {
	prev, had := t.selected()
	t.detail = d
	// Only a change made elsewhere is taken over. Resetting an unchanged draft would drop what is being typed but
	// doesn't count as a change yet, such as a space after the summary.
	if !t.loaded || (!t.Unsaved() && t.changedElsewhere()) {
		t.resetDraft(d.Task)
	}
	t.loaded = true

	t.items = make([]paneItem, 0, len(d.Links)+len(d.Task.Comments))
	for _, l := range d.Links {
		t.items = append(t.items, paneItem{isLink: true, link: l})
	}
	for _, c := range d.Task.Comments {
		t.items = append(t.items, paneItem{comment: c})
	}
	t.cursor = clamp(t.cursor, 0, len(t.items)-1)
	if had {
		t.selectKey(prev.key())
	}
}

// resetDraft makes task the draft's base and shows its values.
func (t *taskScreen) resetDraft(task tracker.Task) {
	t.base = task
	t.status = task.Status
	t.setSummary(task.Summary)
	t.setDescription(task.Description)
}

// setSummary puts text into the summary field. A field that already stands for text is left alone, so its cursor
// doesn't jump.
func (t *taskScreen) setSummary(text string) {
	if t.summarySrc.draft(t.summary.Value()) != text {
		t.summary.SetValue(text)
		t.summary.CursorEnd()
	}
	t.summarySrc = shownText{source: text, shown: t.summary.Value()}
}

// setDescription puts text into the description field, like setSummary.
func (t *taskScreen) setDescription(text string) {
	if t.descSrc.draft(t.desc.Value()) != text {
		// The textarea turns both \r and \n into a line break, so a Windows line end would show as two.
		t.desc.SetValue(strings.ReplaceAll(text, "\r\n", "\n"))
		t.desc.MoveToBegin()
	}
	t.descSrc = shownText{source: text, shown: t.desc.Value()}
}

// draft returns the summary and description as the user has them, untrimmed.
func (t *taskScreen) draft() (summary, description string) {
	return t.summarySrc.draft(t.summary.Value()), t.descSrc.draft(t.desc.Value())
}

// Unsaved reports whether the draft differs from its base. Spaces around the summary don't count, because saving trims
// them.
func (t *taskScreen) Unsaved() bool {
	summary, desc := t.draft()
	return strings.TrimSpace(summary) != t.base.Summary || desc != t.base.Description || t.status != t.base.Status
}

// changedElsewhere reports whether the stored task changed after the draft's base was loaded. Only a change to the
// summary, description or status moves UpdatedAt.
func (t *taskScreen) changedElsewhere() bool {
	return t.loaded && !t.detail.Task.UpdatedAt.Equal(t.base.UpdatedAt)
}

func (t *taskScreen) selected() (paneItem, bool) {
	if t.cursor < 0 || t.cursor >= len(t.items) {
		return paneItem{}, false
	}
	return t.items[t.cursor], true
}

// selectKey moves the cursor to the item with the given key, if it's there.
func (t *taskScreen) selectKey(k string) {
	if i := slices.IndexFunc(t.items, func(it paneItem) bool { return it.key() == k }); i >= 0 {
		t.cursor = i
	}
}

func (t *taskScreen) moveCursor(delta int) {
	t.cursor = clamp(t.cursor+delta, 0, len(t.items)-1)
	t.wheelScroll = false
}

func (t *taskScreen) setFocus(f taskFocus) tea.Cmd {
	t.focus = ((f % taskFocusStops) + taskFocusStops) % taskFocusStops
	t.summary.Blur()
	t.desc.Blur()
	switch t.focus {
	case focusSummary:
		return t.summary.Focus()
	case focusDescription:
		return t.desc.Focus()
	}
	return nil
}

func (t *taskScreen) Update(msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case tea.KeyPressMsg:
		return t.handleKey(msg)
	case tea.MouseClickMsg:
		if msg.Button != tea.MouseLeft {
			return nil
		}
		if hit := t.clickTarget(msg); hit != nil {
			return t.Update(hit)
		}
		return nil
	case tea.MouseWheelMsg:
		t.scroll(msg)
		return nil
	case tea.MouseMsg:
		return nil
	case taskFieldClickedMsg:
		return t.setFocus(msg.focus)
	case chipClickedMsg:
		t.status = msg.status
		return t.setFocus(focusStatus)
	case paneClickedMsg:
		return t.setFocus(focusPane)
	case paneItemClickedMsg:
		// A click on the selected item opens it, so a double-click does too.
		cmd := t.setFocus(focusPane)
		if cur, ok := t.selected(); ok && cur.key() == msg.key {
			return t.open(cur)
		}
		t.selectKey(msg.key)
		t.wheelScroll = false
		return cmd
	case editorDoneMsg:
		return t.editorDone(msg)
	}
	// Anything else, such as a cursor blink or a paste, goes to the focused text field.
	return t.updateField(msg)
}

func (t *taskScreen) updateField(msg tea.Msg) tea.Cmd {
	var cmd tea.Cmd
	switch t.focus {
	case focusSummary:
		t.summary, cmd = t.summary.Update(msg)
	case focusDescription:
		t.desc, cmd = t.desc.Update(msg)
	}
	return cmd
}

func (t *taskScreen) handleKey(msg tea.KeyPressMsg) tea.Cmd {
	k := keys.task
	switch {
	case key.Matches(msg, k.Save):
		return t.save()
	case key.Matches(msg, k.Editor):
		return t.openEditor()
	case key.Matches(msg, k.Next):
		return t.setFocus(t.focus + 1)
	case key.Matches(msg, k.Prev):
		return t.setFocus(t.focus - 1)
	}
	if t.TextFocused() {
		return t.updateField(msg)
	}

	switch {
	case key.Matches(msg, k.AddLink):
		return t.addLink()
	case key.Matches(msg, k.AddComment):
		return t.addComment()
	}
	if t.focus == focusStatus {
		switch {
		case key.Matches(msg, k.StatusLeft):
			t.shiftStatus(-1)
		case key.Matches(msg, k.StatusRight):
			t.shiftStatus(1)
		}
		return nil
	}

	switch {
	case key.Matches(msg, keys.list.Up):
		t.moveCursor(-1)
	case key.Matches(msg, keys.list.Down):
		t.moveCursor(1)
	case key.Matches(msg, k.Open):
		if it, ok := t.selected(); ok && it.isLink {
			return t.openLink(it.link.ID)
		}
	case key.Matches(msg, k.Edit):
		if it, ok := t.selected(); ok && !it.isLink {
			return t.editComment(it.comment)
		}
	case key.Matches(msg, k.Remove):
		return t.remove()
	}
	return nil
}

func (t *taskScreen) shiftStatus(delta int) {
	i := slices.Index(tracker.Statuses, t.status)
	t.status = tracker.Statuses[clamp(i+delta, 0, len(tracker.Statuses)-1)]
}

// clickTarget turns a left click into the semantic message for what is under it, or nil.
func (t *taskScreen) clickTarget(msg tea.MouseClickMsg) tea.Msg {
	z := t.env.zones
	for _, st := range tracker.Statuses {
		if z.hit(msg, chipZone(st)) {
			return chipClickedMsg{status: st}
		}
	}
	switch {
	case z.hit(msg, summaryZone):
		return taskFieldClickedMsg{focus: focusSummary}
	case z.hit(msg, descriptionZone):
		return taskFieldClickedMsg{focus: focusDescription}
	}
	// Items lie inside the pane, so they are checked first.
	for _, it := range t.items {
		if z.hit(msg, it.key()) {
			return paneItemClickedMsg{key: it.key()}
		}
	}
	if z.hit(msg, paneZone) {
		return paneClickedMsg{}
	}
	return nil
}

func (t *taskScreen) scroll(msg tea.MouseWheelMsg) {
	delta := 0
	switch msg.Button {
	case tea.MouseWheelUp:
		delta = -wheelStep
	case tea.MouseWheelDown:
		delta = wheelStep
	}
	if delta == 0 || !t.env.zones.hit(msg, paneZone) {
		return
	}
	t.offset = clamp(t.offset+delta, 0, t.paneLines-t.paneRows)
	t.wheelScroll = true
}

// open opens the selected item: a link opens its task, a comment its edit dialog.
func (t *taskScreen) open(it paneItem) tea.Cmd {
	if it.isLink {
		return t.openLink(it.link.ID)
	}
	return t.editComment(it.comment)
}

// openLink opens the linked task in place of this one, so going back returns to the board instead of through every
// task visited. With unsaved changes it asks first: [Save] [Discard] [Cancel].
func (t *taskScreen) openLink(id string) tea.Cmd {
	// Check the linked task exists before asking anything about this one.
	if _, err := t.loadTask(id); err != nil {
		return t.failed(err, "task "+id)
	}
	if !t.Unsaved() {
		return t.replaceWith(id)
	}
	d := newDialog(t.env, "Save changes to "+t.id+"?")
	d.text = "Opening " + id + " closes " + t.id + ". Discard drops your changes. Cancel stays here."
	d.buttons = []button{{label: "Save"}, {label: "Discard"}, {label: "Cancel", cancel: true}}
	d.onSubmit = func(r dialogResult) (tea.Cmd, error) {
		if r.button == "Discard" {
			return t.replaceWith(id), nil
		}
		// If the save doesn't happen (empty summary, conflict), this task stays open with the reason shown.
		return t.saveThen(func() tea.Cmd { return t.replaceWith(id) }), nil
	}
	// [Cancel] has focus, so an accidental enter changes nothing.
	d.setFocus(len(d.buttons) - 1)
	return t.env.host.openDialog(d)
}

// loadTask builds a task view for id with its data loaded.
func (t *taskScreen) loadTask(id string) (*taskScreen, error) {
	s := newTaskScreen(t.env, id, false)
	return s, s.Reload()
}

// replaceWith shows task id in place of this one. It loads the task again, because a dialog may have been open since
// openLink checked it.
func (t *taskScreen) replaceWith(id string) tea.Cmd {
	s, err := t.loadTask(id)
	if err != nil {
		return t.failed(err, "task "+id)
	}
	t.env.host.replace(s)
	return s.Init()
}

// save writes the draft. If the task changed elsewhere since the draft's base was loaded, it asks what to do.
func (t *taskScreen) save() tea.Cmd {
	return t.saveThen(nil)
}

// saveThen saves like save, and runs next only if the draft was saved.
func (t *taskScreen) saveThen(next func() tea.Cmd) tea.Cmd {
	if !t.Unsaved() {
		// The edits were undone after the task changed elsewhere, so the fields may still show the old values. They
		// take the stored ones instead of offering to overwrite them.
		if err := t.Reload(); err != nil {
			return t.env.host.reload()
		}
		return t.env.host.setStatus("No changes to save", false)
	}
	summary, _ := t.draft()
	if err := notEmpty("summary")(summary); err != nil {
		return tea.Batch(t.env.host.setStatus("Not saved: "+err.Error(), true), t.setFocus(focusSummary))
	}
	saved, err := t.update(t.base.UpdatedAt)
	switch {
	case errors.Is(err, tracker.ErrConflict):
		return t.askConflict()
	case err != nil:
		return t.failed(err, "task "+t.id)
	}
	cmd, ok := t.saved(saved)
	// If the task couldn't be read back, the root has already handled it (for a task deleted elsewhere, by closing
	// this view), so whatever next would replace is no longer this screen.
	if ok && next != nil {
		cmd = tea.Batch(cmd, next())
	}
	return cmd
}

// update saves the draft over the stored version whose UpdatedAt is base.
func (t *taskScreen) update(base time.Time) (tracker.Task, error) {
	summary, desc := t.draft()
	return t.env.deps.Service.UpdateTask(t.id, tracker.TaskUpdate{
		Summary:       summary,
		Description:   desc,
		Status:        t.status,
		BaseUpdatedAt: base,
	})
}

// saved makes the saved task the draft's new base, and refreshes the links and comments too. ok is false if the task
// couldn't be read back; the root then shows why, and goes back if the task is gone.
func (t *taskScreen) saved(task tracker.Task) (cmd tea.Cmd, ok bool) {
	t.resetDraft(task)
	if err := t.Reload(); err != nil {
		return t.env.host.reload(), false
	}
	return t.env.host.setStatus("Saved "+t.id, false), true
}

// askConflict offers [Overwrite] [Reload] [Cancel] for a draft whose task changed elsewhere. Cancel keeps the draft
// unsaved, so the next save asks again.
func (t *taskScreen) askConflict() tea.Cmd {
	d := newDialog(t.env, t.id+" changed in another window")
	d.text = "Its summary, description or status changed since you started editing. " +
		"Overwrite saves your version over it. Reload drops your changes and shows the stored task. " +
		"Cancel keeps your changes unsaved."
	d.buttons = []button{{label: "Overwrite"}, {label: "Reload"}, {label: "Cancel", cancel: true}}
	d.onSubmit = func(r dialogResult) (tea.Cmd, error) {
		if r.button == "Reload" {
			return t.discard()
		}
		return t.overwrite()
	}
	// [Cancel] has focus, so an accidental enter changes nothing.
	d.setFocus(len(d.buttons) - 1)
	return t.env.host.openDialog(d)
}

func (t *taskScreen) overwrite() (tea.Cmd, error) {
	cur, err := t.env.deps.Service.Task(t.id)
	if err != nil {
		return t.dialogFailed(err)
	}
	saved, err := t.update(cur.Task.UpdatedAt)
	if errors.Is(err, tracker.ErrConflict) {
		return nil, errors.New("it changed again in the meantime; try again")
	}
	if err != nil {
		return t.dialogFailed(err)
	}
	cmd, _ := t.saved(saved)
	return cmd, nil
}

// discard drops the draft and shows the stored task.
func (t *taskScreen) discard() (tea.Cmd, error) {
	d, err := t.env.deps.Service.Task(t.id)
	if err != nil {
		return t.dialogFailed(err)
	}
	t.resetDraft(d.Task)
	t.apply(d)
	return t.env.host.setStatus("Reloaded "+t.id+" and dropped your changes", false), nil
}

func (t *taskScreen) addLink() tea.Cmd {
	labels := make([]string, len(tracker.LinkKinds))
	for i, k := range tracker.LinkKinds {
		labels[i] = linkLabel(k)
	}
	project := t.detail.Task.ProjectKey
	d := newDialog(t.env, "Add link to "+t.id,
		choiceField("Kind", labels, 0),
		lineField("Task ID", project+"-").uppercased().checked(validateTaskID),
	)
	d.text = fmt.Sprintf("Links stay inside %s. The other task shows the inverse link: if %s blocks it, it is blocked by %s.",
		project, t.id, t.id)
	d.onSubmit = func(r dialogResult) (tea.Cmd, error) {
		kind := tracker.LinkKinds[slices.Index(labels, r.values[0])]
		other := r.values[1]
		if err := t.env.deps.Service.AddLink(t.id, kind, other); err != nil {
			if t.gone() {
				return t.env.host.reload(), nil
			}
			if errors.Is(err, tracker.ErrNotFound) {
				return nil, fmt.Errorf("%s doesn't exist", other)
			}
			return nil, errors.New(errText(err))
		}
		return t.refresh(linkZone(kind, other), fmt.Sprintf("Linked %s: %s %s", t.id, linkLabel(kind), other)), nil
	}
	return t.env.host.openDialog(d)
}

func (t *taskScreen) addComment() tea.Cmd {
	d := newDialog(t.env, "Add comment to "+t.id, textField("Comment", "").checked(notEmpty("comment")))
	d.onSubmit = func(r dialogResult) (tea.Cmd, error) {
		c, err := t.env.deps.Service.AddComment(t.id, t.env.deps.Author, r.values[0])
		if err != nil {
			return t.dialogFailed(err)
		}
		return t.refresh(commentZone(c.ID), "Added a comment"), nil
	}
	return t.env.host.openDialog(d)
}

func (t *taskScreen) editComment(c tracker.Comment) tea.Cmd {
	d := newDialog(t.env, "Edit comment", textField("Comment", c.Body).checked(notEmpty("comment")))
	d.onSubmit = func(r dialogResult) (tea.Cmd, error) {
		if err := t.env.deps.Service.EditComment(t.id, c.ID, r.values[0]); err != nil {
			if !t.gone() && errors.Is(err, tracker.ErrNotFound) {
				return nil, errors.New("the comment was deleted in another window")
			}
			return t.dialogFailed(err)
		}
		return t.refresh(commentZone(c.ID), "Edited the comment"), nil
	}
	return t.env.host.openDialog(d)
}

// remove removes the selected link straight away, since it is easy to add again, and asks before deleting the selected
// comment.
func (t *taskScreen) remove() tea.Cmd {
	it, ok := t.selected()
	if !ok {
		return nil
	}
	svc := t.env.deps.Service
	if it.isLink {
		l := it.link
		if err := svc.RemoveLink(t.id, l.Kind, l.ID); err != nil {
			return t.failed(err, "the link")
		}
		return t.refresh("", fmt.Sprintf("Removed link: %s %s", linkLabel(l.Kind), l.ID))
	}
	c := it.comment
	text := fmt.Sprintf("This permanently deletes the comment by %s from %s. It can't be undone.",
		c.Author, c.CreatedAt.Local().Format(commentTime))
	d := newConfirm(t.env, "Delete comment?", text, func() (tea.Cmd, error) {
		if err := svc.DeleteComment(t.id, c.ID); err != nil {
			return t.failed(err, "the comment"), nil
		}
		// The cursor keeps its place, so the next item is selected.
		return t.refresh("", "Deleted the comment"), nil
	})
	return t.env.host.openDialog(d)
}

// refresh reloads the task after a change made here, selects the item with the given key if there is one, and shows
// status.
func (t *taskScreen) refresh(key, status string) tea.Cmd {
	if err := t.Reload(); err != nil {
		// The root shows the error, or goes back if the task is gone.
		return t.env.host.reload()
	}
	if key != "" {
		t.selectKey(key)
		t.wheelScroll = false
	}
	return t.env.host.setStatus(status, false)
}

// failed shows why a change didn't happen, and reloads, because the error usually means the task changed elsewhere.
// If the task itself is gone, the root goes back and says so instead.
func (t *taskScreen) failed(err error, subject string) tea.Cmd {
	return tea.Batch(t.env.host.setStatus(errText(inlineError(err, subject)), true), t.env.host.reload())
}

// dialogFailed ends a dialog's action that failed. If the task is gone, the dialog closes and the root goes back and
// says so. Otherwise, the error is shown in the dialog, which keeps what was typed.
func (t *taskScreen) dialogFailed(err error) (tea.Cmd, error) {
	if t.gone() {
		return t.env.host.reload(), nil
	}
	return nil, errors.New(errText(err))
}

// gone reports whether the task no longer exists.
func (t *taskScreen) gone() bool {
	_, err := t.env.deps.Service.Task(t.id)
	return errors.Is(err, tracker.ErrNotFound)
}

// openEditor edits the draft's description in the external editor, through a temp file in the data folder.
func (t *taskScreen) openEditor() tea.Cmd {
	ed, dir := t.env.deps.Editor, t.env.deps.DataDir
	if ed == nil || dir == "" {
		// Without the data folder the temp file would land outside it.
		return t.env.host.setStatus("No external editor is available", true)
	}
	_, desc := t.draft()
	path, err := writeTemp(dir, desc)
	if err != nil {
		return t.env.host.setStatus("Couldn't start the editor: "+err.Error(), true)
	}
	id := t.id
	cmd := ed.Edit(path, func(runErr error) tea.Msg { return finishEdit(id, path, runErr) })
	if cmd == nil {
		_ = os.Remove(path)
		return t.env.host.setStatus("Couldn't start the editor", true)
	}
	return cmd
}

// writeTemp writes text to a new description-*.md file in dir and returns its path.
// On failure, it leaves no file behind.
func writeTemp(dir, text string) (string, error) {
	f, err := os.CreateTemp(dir, "description-*.md")
	if err != nil {
		return "", err
	}
	_, werr := f.WriteString(text)
	if err := errors.Join(werr, f.Close()); err != nil {
		_ = os.Remove(f.Name())
		return "", err
	}
	return f.Name(), nil
}

// finishEdit reads what the editor saved and removes the temp file. It runs as soon as the editor exits, before the
// message reaches a screen, so the file is removed even if the task view has closed by then.
func finishEdit(id, path string, runErr error) tea.Msg {
	msg := editorDoneMsg{id: id, err: runErr}
	if runErr == nil {
		b, err := os.ReadFile(path)
		msg.text, msg.err = string(b), err
	}
	msg.removeErr = os.Remove(path)
	return msg
}

func (t *taskScreen) editorDone(msg editorDoneMsg) tea.Cmd {
	if msg.id != t.id {
		return nil
	}
	var problems []string
	if msg.err != nil {
		problems = append(problems, "The editor failed, so the description is unchanged: "+msg.err.Error())
	} else {
		// Editors end the file with a newline. Text that differs only in trailing newlines stays as it was, so opening
		// and closing the editor changes nothing.
		text := strings.TrimRight(msg.text, "\r\n")
		if _, desc := t.draft(); text != strings.TrimRight(desc, "\r\n") {
			t.setDescription(text)
		}
	}
	if msg.removeErr != nil {
		problems = append(problems, "Couldn't remove the temp file: "+msg.removeErr.Error())
	}
	if len(problems) > 0 {
		return t.env.host.setStatus(strings.Join(problems, "; "), true)
	}
	return nil
}

func (t *taskScreen) View(width, height int) string {
	if width >= taskWideWidth {
		leftW := (width - lipgloss.Width(paneSep)) / 2
		rightW := width - lipgloss.Width(paneSep) - leftW
		sep := make([]string, height)
		for i := range sep {
			sep[i] = t.env.styles.colRule.Render(paneSep)
		}
		return lipgloss.JoinHorizontal(lipgloss.Top,
			t.leftPane(leftW, height, max(height-leftFixedLines, 1)),
			strings.Join(sep, "\n"),
			t.rightPane(rightW, height),
		)
	}
	// Stacked: the description gets about half of the height the panes share, the right pane the rest.
	descH := max((height-leftFixedLines-1)/2, minDescHeight)
	parts := []string{
		t.leftPane(width, leftFixedLines+descH, descH),
		t.env.styles.colRule.Render(strings.Repeat("─", width)),
	}
	if rightH := height - leftFixedLines - descH - 1; rightH > 0 {
		parts = append(parts, t.rightPane(width, rightH))
	}
	return strings.Join(parts, "\n")
}

// leftPane renders the draft w cells wide and h lines tall, with a description descH lines tall.
func (t *taskScreen) leftPane(w, h, descH int) string {
	s := t.env.styles
	z := t.env.zones
	label := func(f taskFocus, text string) string {
		if t.focus == f {
			return s.labelFocused.Render(text)
		}
		return s.label.Render(text)
	}
	oneLine := lipgloss.NewStyle().MaxWidth(w)

	setInputWidth(&t.summary, max(w-lipgloss.Width(t.summary.Prompt)-1, 1))
	t.desc.SetWidth(w)
	t.desc.SetHeight(descH)

	chips := make([]string, len(tracker.Statuses))
	for i, st := range tracker.Statuses {
		style := s.option
		if st == t.status {
			style = s.optionSelected
		}
		chips[i] = z.mark(chipZone(st), style.Render(st.Label()))
	}

	lines := []string{
		oneLine.Render(t.stateLine()),
		z.mark(summaryZone, label(focusSummary, "Summary")+"\n"+t.summary.View()),
		"",
		label(focusStatus, "Status"),
		oneLine.Render(lipgloss.JoinHorizontal(lipgloss.Top, chips...)),
		"",
		z.mark(descriptionZone, label(focusDescription, "Description")+"\n"+t.desc.View()),
	}
	return lipgloss.NewStyle().Width(w).Height(h).MaxHeight(h).Render(strings.Join(lines, "\n"))
}

// stateLine says whether the draft has unsaved changes and whether the task changed in another window.
func (t *taskScreen) stateLine() string {
	s := t.env.styles
	var parts []string
	if t.Unsaved() {
		parts = append(parts, s.selected.Render("Unsaved changes"))
	}
	if t.changedElsewhere() {
		parts = append(parts, s.errMsg.Render("Changed in another window"))
	}
	return strings.Join(parts, s.muted.Render(" · "))
}

// paneBlock is a run of lines in the right pane: an item, or a heading, hint or gap (item -1).
type paneBlock struct {
	item    int
	heading bool
	lines   []string
}

// rightPane renders the links and comments w cells wide and h lines tall, scrolled so the selected item shows.
func (t *taskScreen) rightPane(w, h int) string {
	z := t.env.zones
	blocks := t.paneBlocks(w)

	var lines []string
	var owner []int // the block of each line
	selStart, selEnd := -1, -1
	headingAt := -1 // the line of the heading, until the first item under it
	for bi, b := range blocks {
		if b.heading {
			headingAt = len(lines)
		}
		if b.item >= 0 {
			if b.item == t.cursor {
				selStart, selEnd = len(lines), len(lines)+len(b.lines)
				if headingAt >= 0 {
					// The first item of a group brings its heading into view, or scrolling up would never show it.
					selStart = headingAt
				}
			}
			headingAt = -1
		}
		for _, l := range b.lines {
			lines = append(lines, l)
			owner = append(owner, bi)
		}
	}
	t.paneRows, t.paneLines = h, len(lines)

	// Keep the selected item visible, all of it if it fits, unless the wheel has scrolled away from it.
	if !t.wheelScroll && selStart >= 0 {
		t.offset = min(max(t.offset, selEnd-h), selStart)
	}
	t.offset = clamp(t.offset, 0, len(lines)-h)
	end := min(t.offset+h, len(lines))

	// Each item's visible lines become one click region.
	var out []string
	for i := t.offset; i < end; {
		j := i
		for j < end && owner[j] == owner[i] {
			j++
		}
		chunk := strings.Join(lines[i:j], "\n")
		if b := blocks[owner[i]]; b.item >= 0 {
			chunk = z.mark(t.items[b.item].key(), chunk)
		}
		out = append(out, chunk)
		i = j
	}
	body := lipgloss.NewStyle().Width(w).Height(h).MaxHeight(h).Render(strings.Join(out, "\n"))
	return z.mark(paneZone, body)
}

// paneBlocks lays out the right pane: the links, then the comments, each under a heading.
func (t *taskScreen) paneBlocks(w int) []paneBlock {
	s := t.env.styles
	heading := s.label
	if t.focus == focusPane {
		heading = s.labelFocused
	}
	gap := paneBlock{item: -1, lines: []string{""}}
	hint := func(text string) paneBlock {
		return paneBlock{item: -1, lines: []string{s.muted.Render(truncate("  "+text, w))}}
	}

	var links, comments []int
	idW := 0
	for i, it := range t.items {
		if it.isLink {
			links = append(links, i)
			idW = max(idW, lipgloss.Width(it.link.ID))
		} else {
			comments = append(comments, i)
		}
	}

	blocks := []paneBlock{{item: -1, heading: true, lines: []string{heading.Render(fmt.Sprintf("Links (%d)", len(links)))}}}
	if len(links) == 0 {
		blocks = append(blocks, hint("No links. Press a to add one."))
	}
	for _, i := range links {
		blocks = append(blocks, paneBlock{item: i, lines: []string{t.linkRow(t.items[i].link, i == t.cursor, idW, w)}})
	}

	blocks = append(blocks, gap, paneBlock{item: -1, heading: true, lines: []string{heading.Render(fmt.Sprintf("Comments (%d)", len(comments)))}})
	if len(comments) == 0 {
		blocks = append(blocks, hint("No comments. Press c to add one."))
	}
	for n, i := range comments {
		if n > 0 {
			blocks = append(blocks, gap)
		}
		blocks = append(blocks, paneBlock{item: i, lines: t.commentLines(t.items[i].comment, i == t.cursor, w)})
	}
	return blocks
}

// linkRow renders one link w cells wide: its kind, the other task's ID and summary, and its status at the right.
func (t *taskScreen) linkRow(l tracker.LinkedTask, selected bool, idW, w int) string {
	s := t.env.styles
	prefix := "  "
	if selected {
		prefix = "> "
	}
	head := prefix + padRight(linkLabel(l.Kind), kindWidth) + "  " + padRight(l.ID, idW) + "  "
	status := l.Status.Label()
	summaryW := w - lipgloss.Width(head) - 2 - lipgloss.Width(status)

	var line, tail string
	if summaryW < 8 {
		// Too narrow for the status.
		line = truncate(head+l.Summary, w)
	} else {
		summary := truncate(l.Summary, summaryW)
		line = head + summary + strings.Repeat(" ", w-lipgloss.Width(head)-lipgloss.Width(summary)-lipgloss.Width(status))
		tail = status
	}
	if selected && t.focus == focusPane {
		return s.selected.Render(line + tail)
	}
	return line + s.muted.Render(tail)
}

// commentLines renders one comment w cells wide: a line with its author and time, then its body, indented.
func (t *taskScreen) commentLines(c tracker.Comment, selected bool, w int) []string {
	s := t.env.styles
	prefix := "  "
	if selected {
		prefix = "> "
	}
	head := prefix + c.Author + " · " + c.CreatedAt.Local().Format(commentTime)
	if c.Edited() {
		head += " (edited)"
	}
	headSt := s.title
	if selected && t.focus == focusPane {
		headSt = s.selected
	}
	lines := []string{headSt.Render(truncate(head, w))}
	body := lipgloss.NewStyle().Width(max(w-2, 1)).Render(c.Body)
	for l := range strings.SplitSeq(body, "\n") {
		lines = append(lines, "  "+l)
	}
	return lines
}

func (t *taskScreen) TextFocused() bool {
	return t.focus == focusSummary || t.focus == focusDescription
}
func (t *taskScreen) Crumb() string    { return t.id }
func (t *taskScreen) Kind() screenKind { return kindTask }

// Keys lists the keys that work with the current focus.
func (t *taskScreen) Keys() help.KeyMap {
	k := keys.task
	common := []key.Binding{k.Next, k.Save, k.Editor}
	var short, local []key.Binding
	switch t.focus {
	case focusStatus:
		local = []key.Binding{k.StatusLeft, k.AddLink, k.AddComment}
		short = []key.Binding{k.StatusLeft, k.Next, k.Save, k.AddLink, k.AddComment}
	case focusPane:
		local = []key.Binding{keys.list.Up, k.Open, k.Edit, k.Remove, k.AddLink, k.AddComment}
		short = []key.Binding{keys.list.Up, k.Open, k.Next, k.Save, k.AddLink, k.AddComment}
	default:
		short = common
	}
	full := [][]key.Binding{common}
	if len(local) > 0 {
		full = append(full, local)
	}
	return keyHelp{short: short, full: full}
}

func chipZone(st tracker.Status) string             { return "chip:" + string(st) }
func linkZone(k tracker.LinkKind, id string) string { return "link:" + string(k) + ":" + id }
func commentZone(id int64) string                   { return fmt.Sprintf("comment:%d", id) }

// validateTaskID checks a task ID as typed in a dialog.
func validateTaskID(v string) error {
	if _, _, err := tracker.ParseID(v); err != nil {
		return errors.New(errText(err))
	}
	return nil
}

// errText is error's message without the sentinel at its end, such as ": invalid", which tells the user nothing.
func errText(err error) string {
	// A corrupt-data error ends in two sentinels, ErrCorrupt after ErrInvalid.
	msg := strings.TrimSuffix(err.Error(), ": "+tracker.ErrCorrupt.Error())
	sentinels := []error{
		tracker.ErrInvalid, tracker.ErrCycle, tracker.ErrNotFound, tracker.ErrExists, tracker.ErrConflict}
	for _, sentinel := range sentinels {
		if errors.Is(err, sentinel) {
			return strings.TrimSuffix(msg, ": "+sentinel.Error())
		}
	}
	return msg
}
