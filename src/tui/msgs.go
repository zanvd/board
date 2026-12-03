package tui

import (
	"board/tracker"
	"board/update"
)

// dataChangedMsg means another connection committed to the database (sqlitestore.Watch).
type dataChangedMsg struct{}

// watchStoppedMsg means the Watch channel closed while the UI was running, so live refresh is off.
type watchStoppedMsg struct{}

// clearStatusMsg clears the status message, but only if no newer message replaced it in the meantime.
type clearStatusMsg struct{ seq int }

// updateResultMsg carries the outcome of an update check. A startup check only reports a newer release.
type updateResultMsg struct {
	result  update.Result
	err     error
	startup bool
}

// Semantic mouse messages. Mouse events are turned into these as soon as a click region is hit, so the logic and
// the tests work on what was clicked, not on screen positions.

// tabClickedMsg is a click on a header tab.
type tabClickedMsg struct{ tab string }

// dialogButtonMsg is a click on a dialog button.
type dialogButtonMsg struct{ label string }

// dialogFieldMsg is a click on a dialog field, which focuses it.
type dialogFieldMsg struct{ field int }

// dialogOptionMsg is a click on one option of a dialog choice field.
type dialogOptionMsg struct{ field, option int }

// projectClickedMsg is a click on a row of the Projects list.
type projectClickedMsg struct{ key string }

// settingClickedMsg is a click on an active row of Settings.
type settingClickedMsg struct{ row settingRow }

// cardPressedMsg is the left button going down on a board card. The release decides whether it was a click or a drag.
type cardPressedMsg struct{ id string }

// cardClickedMsg is a press and release on the same card.
type cardClickedMsg struct{ id string }

// cardDroppedMsg is card id dragged onto another card. It lands before that card.
type cardDroppedMsg struct{ id, before string }

// columnDroppedMsg is card id dragged onto a column outside its cards. It lands at the end of the column.
type columnDroppedMsg struct {
	id     string
	status tracker.Status
}

// addClickedMsg is a click on a column's + button.
type addClickedMsg struct{ status tracker.Status }

// taskFieldClickedMsg is a click on the Summary or Description field of the task view, which focuses it.
type taskFieldClickedMsg struct{ focus taskFocus }

// chipClickedMsg is a click on a status chip of the task view.
type chipClickedMsg struct{ status tracker.Status }

// paneItemClickedMsg is a click on a link or comment in the task view's right pane. key is the item's zone ID.
type paneItemClickedMsg struct{ key string }

// paneClickedMsg is a click in the task view's right pane outside its items, which focuses the pane.
type paneClickedMsg struct{}

// editorDoneMsg reports how the external editor for task id's description ended. The temp file is already removed,
// or removeErr says why it couldn't be. When err is set, text is empty and the draft stays as it was.
type editorDoneMsg struct {
	id        string
	text      string
	err       error
	removeErr error
}
