package httpapi

import (
	"encoding/json/v2"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"testing/iotest"
)

// Each message is checked in full, so that none of them names Go packages or types.
func TestDecodeIsStrict(t *testing.T) {
	for _, c := range []struct {
		name, body, want string
		v                any // the request type; nil is a createProjectRequest
	}{
		{"empty", "", "request body is empty", nil},
		{"white space only", " \t\r\n", "request body is empty", nil},
		{"white space JSON doesn't allow", "\v", "request body must be a JSON object", nil},
		{"array", `["PROJ"]`, "request body must be a JSON object", nil},
		{"string", `"PROJ"`, "request body must be a JSON object", nil},
		{"number", `7`, "request body must be a JSON object", nil},
		{"boolean", `true`, "request body must be a JSON object", nil},
		{"null", `null`, "request body must be a JSON object", nil},
		{"truncated array", ` [`, "request body must be a JSON object", nil},
		{"unknown field", `{"key":"PROJ","name":"P","nmae":"x"}`, `request body: unknown field "/nmae"`, nil},
		{"field in other case", `{"KEY":"PROJ","name":"P"}`, `request body: unknown field "/KEY"`, nil},
		{"field in other case after the right one", `{"key":"PROJ","name":"a","NAME":"b"}`,
			`request body: unknown field "/NAME"`, nil},
		{"nested unknown field", `{"key":"PROJ","name":"P","x":{"y":1}}`, `request body: unknown field "/x"`, nil},
		{"duplicate field", `{"key":"PROJ","name":"a","name":"b"}`, `request body: duplicate field "/name"`, nil},
		{"missing field", `{"key":"PROJ"}`, `request body: field "/name" is required`, nil},
		{"null required field", `{"key":"PROJ","name":null}`, `request body: field "/name" is required`, nil},
		{"number for a string", `{"key":"PROJ","name":7}`, `request body: field "/name" can't be a number`, nil},
		{"boolean for a string", `{"key":true,"name":"P"}`, `request body: field "/key" can't be a boolean`, nil},
		{"object for a string", `{"key":{},"name":"P"}`, `request body: field "/key" can't be an object`, nil},
		{"array for a string", `{"key":["PROJ"],"name":"P"}`, `request body: field "/key" can't be an array`, nil},
		{"bad timestamp", `{"base_updated_at":"x"}`,
			`request body: field "/base_updated_at" must be an RFC 3339 timestamp`, &patchTaskRequest{}},
		{"fraction for an integer", `{"status":"todo","position":1.5}`,
			`request body: field "/position" must be an integer`, &moveTaskRequest{}},
		{"exponent for an integer", `{"status":"todo","position":1e3}`,
			`request body: field "/position" must be an integer`, &moveTaskRequest{}},
	} {
		t.Run(c.name, func(t *testing.T) {
			v := c.v
			if v == nil {
				v = &createProjectRequest{}
			}
			err := decode(newRequest("POST", "/", c.body), v)
			if !errors.Is(err, errBadRequest) {
				t.Fatalf("err = %v, want errBadRequest", err)
			}
			if got := strings.TrimSuffix(err.Error(), ": "+errBadRequest.Error()); got != c.want {
				t.Errorf("message = %s\nwant      %s", got, c.want)
			}
		})
	}
}

// Only our own part of the message is checked: the rest is jsontext's wording, which a Go release may change.
func TestDecodeSyntaxErrors(t *testing.T) {
	for _, c := range []struct {
		name, body, prefix string
	}{
		{"truncated object", `{"key":`, "request body: invalid JSON at byte 7: "},
		{"invalid UTF-8", "{\"key\":\"PROJ\",\"name\":\"a\xffb\"}", "request body: invalid JSON at byte 23: "},
		{"offset counts leading white space", "\n {\"key\":", "request body: invalid JSON at byte 9: "},
		{"trailing value", `{"key":"PROJ","name":"P"}{}`, "request body: invalid JSON at byte 25: "},
		{"trailing garbage", `{"key":"PROJ","name":"P"} x`, "request body: invalid JSON at byte 26: "},
	} {
		t.Run(c.name, func(t *testing.T) {
			var req createProjectRequest
			err := decode(newRequest("POST", "/", c.body), &req)
			if !errors.Is(err, errBadRequest) {
				t.Fatalf("err = %v, want errBadRequest", err)
			}
			if !strings.HasPrefix(err.Error(), c.prefix) {
				t.Errorf("err = %q, want it to start with %q", err, c.prefix)
			}
		})
	}
}

func TestJSONErrorMessageValueDoesntFit(t *testing.T) {
	var v struct {
		N int8 `json:"n"`
	}
	err := json.Unmarshal([]byte(`{"n":300}`), &v)
	if got, want := jsonErrorMessage(err), `field "/n" is invalid: value out of range`; got != want {
		t.Errorf("message = %q, want %q", got, want)
	}
}

func TestDecodeReadErrorIsBadRequest(t *testing.T) {
	r := newRequest("POST", "/", "")
	r.Body = io.NopCloser(iotest.ErrReader(errors.New("invalid byte in chunk length")))
	var req createProjectRequest
	err := decode(r, &req)
	if !errors.Is(err, errBadRequest) || !strings.Contains(err.Error(), "chunk length") {
		t.Errorf("err = %v, want errBadRequest naming the cause", err)
	}
}

func TestDecodeAcceptsTrailingWhiteSpace(t *testing.T) {
	var req createProjectRequest
	if err := decode(newRequest("POST", "/", "{\"key\":\"PROJ\",\"name\":\"\"}\n "), &req); err != nil {
		t.Fatal(err)
	}
	if *req.Key != "PROJ" || *req.Name != "" {
		t.Errorf("decoded %q %q", *req.Key, *req.Name)
	}
}

func TestBadBodiesThroughAnEndpoint(t *testing.T) {
	f := newFixture(t)
	for _, body := range []string{
		`{"key":"PROJ","name":"P","extra":1}`, `{"key":"PROJ"}`, `{"key":1,"name":"P"}`, `{"key":"PROJ","name":"P"} {}`,
	} {
		wantError(t, f.do("POST", "/api/v1/projects", body), http.StatusBadRequest, "bad_request")
	}
	list := wantJSON[[]projectSummaryJSON](t, f.do("GET", "/api/v1/projects", ""), http.StatusOK)
	if len(list) != 0 {
		t.Errorf("projects = %v, want none", list)
	}
}
