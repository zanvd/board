package httpapi

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net/http"
	"reflect"
	"strconv"
	"time"
)

// JSON goes through encoding/json/v2 rather than v1, because v1 matches field names case-insensitively, keeps
// the last of two duplicate keys and replaces invalid UTF-8. Each of those would let a misspelled or ambiguous
// body through.

// requiredFields is a request body with required fields. A required field is a pointer, so that an omitted
// field can be told apart from a zero value. missing returns the JSON name of the first one that is nil, or "".
type requiredFields interface {
	missing() string
}

// decode reads r's body into v strictly. A body that can't be read or isn't a JSON object, unknown fields
// (including a known one in other letter case), duplicate fields, trailing data, invalid UTF-8, a missing
// required field and a field of the wrong type are all errBadRequest. A body over the guard's limit is
// errTooLarge.
func decode(r *http.Request, v any) error {
	body, err := io.ReadAll(r.Body)
	var tooLarge *http.MaxBytesError
	switch {
	case errors.As(err, &tooLarge):
		return fmt.Errorf("request body is over %d bytes: %w", tooLarge.Limit, errTooLarge)
	case err != nil:
		// Such as a broken chunked encoding. A client that disconnected gets this too, but never reads it.
		return fmt.Errorf("read request body: %v: %w", err, errBadRequest)
	}
	// Only JSON's own white space (RFC 8259), so that a body of other white space, such as \v, isn't called empty.
	trimmed := bytes.TrimLeft(body, " \t\r\n")
	switch {
	case len(trimmed) == 0:
		return fmt.Errorf("request body is empty: %w", errBadRequest)
	case trimmed[0] != '{':
		// Checked here rather than from v2's error, because v2 decodes a top-level null into the zero value
		// without an error, and names other kinds by their first byte, such as "[".
		return fmt.Errorf("request body must be a JSON object: %w", errBadRequest)
	}
	if err := json.Unmarshal(body, v, json.RejectUnknownMembers(true)); err != nil {
		return fmt.Errorf("request body: %s: %w", jsonErrorMessage(err), errBadRequest)
	}
	if req, ok := v.(requiredFields); ok {
		if name := req.missing(); name != "" {
			return fmt.Errorf("request body: field \"/%s\" is required: %w", name, errBadRequest)
		}
	}
	return nil
}

// jsonErrorMessage describes an error from json.Unmarshal in terms of the JSON alone. v2's own messages name
// Go packages and types, such as "Go httpapi.createProjectRequest", which a client shouldn't see. A field is
// named by its JSON pointer, such as "/name", so that a nested or oddly named one is unambiguous.
func jsonErrorMessage(err error) string {
	var semantic *json.SemanticError
	var syntactic *jsontext.SyntacticError
	switch {
	case errors.Is(err, json.ErrUnknownName) && errors.As(err, &semantic):
		return fmt.Sprintf("unknown field %q", semantic.JSONPointer)
	case errors.As(err, &semantic) && semantic.GoType == reflect.TypeFor[time.Time]() && semantic.Err != nil:
		// v2's reason is Go's layout, such as `parsing time "x" as "2006-01-02T15:04:05Z07:00"`.
		return fmt.Sprintf("field %q must be an RFC 3339 timestamp", semantic.JSONPointer)
	case errors.As(err, &semantic) && isInt(semantic.GoType) && errors.Is(semantic.Err, strconv.ErrSyntax):
		// A number such as 1.5 or 1e3 for an integer. v2's "invalid syntax" would read as broken JSON.
		return fmt.Sprintf("field %q must be an integer", semantic.JSONPointer)
	case errors.As(err, &semantic) && semantic.Err != nil:
		// The value has the right JSON type but doesn't fit, such as a number out of range or a malformed time.
		return fmt.Sprintf("field %q is invalid: %v", semantic.JSONPointer, semantic.Err)
	case errors.As(err, &semantic):
		// The wanted type isn't named: it would come from the Go type, which doesn't always match the JSON one.
		// A time.Time, for example, is a struct but is sent as a string.
		return fmt.Sprintf("field %q can't be %s", semantic.JSONPointer, kindName(semantic.JSONKind))
	case errors.Is(err, jsontext.ErrDuplicateName) && errors.As(err, &syntactic):
		return fmt.Sprintf("duplicate field %q", syntactic.JSONPointer)
	case errors.As(err, &syntactic):
		// jsontext's messages are about the JSON text only, such as "invalid character 'x' after top-level value".
		return fmt.Sprintf("invalid JSON at byte %d: %v", syntactic.ByteOffset, syntactic.Err)
	default:
		return "invalid JSON"
	}
}

func isInt(t reflect.Type) bool {
	if t == nil {
		return false
	}
	switch t.Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return true
	}
	return false
}

// kindName is k with an article, such as "a number". jsontext.Kind's own String gives "{" and "[" for objects
// and arrays, and "true" or "false" for booleans.
func kindName(k jsontext.Kind) string {
	switch k {
	case '"':
		return "a string"
	case '0':
		return "a number"
	case 't', 'f':
		return "a boolean"
	case '{':
		return "an object"
	case '[':
		return "an array"
	case 'n':
		return "null"
	default:
		return "this type"
	}
}

// writeJSON answers with status and v as JSON. v is encoded before anything is written, so an encoding error
// can still become a 500. A nil slice encodes as [], so lists are never null.
func writeJSON(w http.ResponseWriter, status int, v any) {
	body, err := json.Marshal(v, json.Deterministic(true))
	if err != nil {
		status = http.StatusInternalServerError
		body, _ = json.Marshal(errorBody{Error: errorDetail{Code: "internal", Message: "encode response: " + err.Error()}})
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(append(body, '\n'))
}
