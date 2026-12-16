package mcpserver

import (
	"encoding/json"
	"errors"

	"board/config"
	"board/tracker"
)

// errUpstream marks a failed update check. The settings and update-check tools wrap the checker's error with it.
var errUpstream = errors.New("update check failed")

// errorTable maps an error to the code a failed tool call reports. The codes are the HTTP API's, but the table
// is this package's own copy. The first row whose cause the error matches wins, so the order matters:
// ErrCorrupt is always wrapped together with ErrInvalid and must come first.
var errorTable = []struct {
	cause error
	code  string
}{
	{tracker.ErrCorrupt, "corrupt_data"},
	{config.ErrInvalid, "corrupt_data"},
	{tracker.ErrNotFound, "not_found"},
	{tracker.ErrInvalid, "invalid"},
	{tracker.ErrCycle, "cycle"},
	{tracker.ErrExists, "exists"},
	{tracker.ErrConflict, "conflict"},
	{errUpstream, "upstream_error"},
}

func classify(err error) string {
	for _, row := range errorTable {
		if errors.Is(err, row.cause) {
			return row.code
		}
	}
	return "internal"
}

type errorBody struct {
	Error errorDetail `json:"error"`
}

type errorDetail struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	// Current is the stored task an update collided with, only on a conflict.
	Current *taskJSON `json:"current,omitempty"`
}

// toolErr is a failed call's error. The SDK sends only an error's text, and drops any structured output,
// so the text is the JSON error body.
type toolErr struct {
	text  string
	cause error
}

func (e *toolErr) Error() string { return e.text }
func (e *toolErr) Unwrap() error { return e.cause }

// toolError turns err into the error a tool handler returns to the SDK, which answers with a tool error carrying
// the JSON error body as its text.
func toolError(err error) error {
	detail := errorDetail{Code: classify(err), Message: err.Error()}
	if conflict, ok := errors.AsType[*tracker.ConflictError](err); ok {
		detail.Current = new(toTask(conflict.Current))
	}
	text, merr := json.Marshal(errorBody{Error: detail})
	if merr != nil {
		// Only the stored task can fail to encode, such as a timestamp past year 9999. The code and message
		// still tell the agent what happened.
		detail.Current = nil
		text, _ = json.Marshal(errorBody{Error: detail})
	}
	return &toolErr{text: string(text), cause: err}
}
