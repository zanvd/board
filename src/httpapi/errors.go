package httpapi

import (
	"errors"
	"net/http"

	"board/config"
	"board/tracker"
)

var (
	errBadRequest       = errors.New("bad request")
	errMethodNotAllowed = errors.New("method not allowed")
	errTooLarge         = errors.New("request body too large")
	errUnsupportedMedia = errors.New("unsupported media type")
	errForbiddenHost    = errors.New("forbidden host")
	errForbiddenOrigin  = errors.New("forbidden origin")
	errUpstream         = errors.New("update check failed")
	errUnavailable      = errors.New("server is shutting down")
)

// errorTable maps internal to HTTP. The first row whose cause the error matches wins, so the order matters:
// ErrCorrupt is always wrapped together with ErrInvalid and must come first.
var errorTable = []struct {
	cause  error
	status int
	code   string
}{
	{tracker.ErrCorrupt, http.StatusInternalServerError, "corrupt_data"},
	{config.ErrInvalid, http.StatusInternalServerError, "corrupt_data"},
	{tracker.ErrNotFound, http.StatusNotFound, "not_found"},
	{tracker.ErrInvalid, http.StatusUnprocessableEntity, "invalid"},
	{tracker.ErrCycle, http.StatusUnprocessableEntity, "cycle"},
	{tracker.ErrExists, http.StatusConflict, "exists"},
	{tracker.ErrConflict, http.StatusConflict, "conflict"},
	{errBadRequest, http.StatusBadRequest, "bad_request"},
	{errMethodNotAllowed, http.StatusMethodNotAllowed, "method_not_allowed"},
	{errTooLarge, http.StatusRequestEntityTooLarge, "too_large"},
	{errUnsupportedMedia, http.StatusUnsupportedMediaType, "unsupported_media_type"},
	{errForbiddenHost, http.StatusForbidden, "forbidden_host"},
	{errForbiddenOrigin, http.StatusForbidden, "forbidden_origin"},
	{errUpstream, http.StatusBadGateway, "upstream_error"},
	{errUnavailable, http.StatusServiceUnavailable, "unavailable"},
}

func classify(err error) (status int, code string) {
	for _, row := range errorTable {
		if errors.Is(err, row.cause) {
			return row.status, row.code
		}
	}
	return http.StatusInternalServerError, "internal"
}

type errorBody struct {
	Error errorDetail `json:"error"`
}

type errorDetail struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	// Current is the stored task a PATCH /tasks/{id} collided with, only on its 409 conflict.
	Current *taskJSON `json:"current,omitempty"`
}

// writeError answers with err. Nothing may have been written to w yet.
func writeError(w http.ResponseWriter, err error) {
	status, code := classify(err)
	detail := errorDetail{Code: code, Message: err.Error()}
	if conflict, ok := errors.AsType[*tracker.ConflictError](err); ok {
		detail.Current = new(toTask(conflict.Current))
	}
	writeJSON(w, status, errorBody{Error: detail})
}
