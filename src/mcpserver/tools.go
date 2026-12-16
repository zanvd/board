package mcpserver

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"board/tracker"
)

// Every tool group registers its tools in its own file, through one method that New calls. The helpers here
// are what those methods use: addTool or addConfirmTool for each tool, with one of the annotation sets below.
// A tool description that says what a link kind means takes the wording from linkSentences, in instructions.go.
//
// Input structs are the package's own, with json and jsonschema tags (the jsonschema tag is the field's description).
// A field of type tracker.Status or tracker.LinkKind, or a pointer or slice of one, lists its allowed values in
// the input schema.
//
// A timestamp input, such as update_task's base_updated_at, is a string, never a time.Time. The handler parses
// it with time.Parse(time.RFC3339Nano, ...) and wraps a parse failure in tracker.ErrInvalid, so the agent gets
// the error body with code invalid. A time.Time field would fail in the SDK's unmarshalling, before the
// handler runs, and the agent would get the SDK's own text, which isn't the JSON error body.

// addTool registers a tool whose result is structured JSON. A failed call answers with the JSON error body.
func addTool[In, Out any](s *Server, t *mcp.Tool, h func(ctx context.Context, in In) (Out, error)) {
	prepare[In](t)
	mcp.AddTool(s.mcp, t, func(ctx context.Context, _ *mcp.CallToolRequest, in In) (*mcp.CallToolResult, Out, error) {
		out, err := h(ctx, in)
		if err != nil {
			var zero Out
			return nil, zero, toolError(err)
		}
		return nil, out, nil
	})
}

// addConfirmTool registers a tool whose service call returns nothing. Its result is the one-line confirmation
// h returns, such as "Moved BRD-3 to in_progress at position 0.", and has no structured content. A failed call
// answers with the JSON error body.
func addConfirmTool[In any](s *Server, t *mcp.Tool, h func(ctx context.Context, in In) (string, error)) {
	prepare[In](t)
	mcp.AddTool(s.mcp, t, func(ctx context.Context, _ *mcp.CallToolRequest, in In) (*mcp.CallToolResult, any, error) {
		text, err := h(ctx, in)
		if err != nil {
			return nil, nil, toolError(err)
		}
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: text}}}, nil, nil
	})
}

// prepare checks that t has its safety labels and gives it the input schema of In.
func prepare[In any](t *mcp.Tool) {
	if err := checkSafetyLabels(t.Annotations); err != nil {
		panic(fmt.Sprintf("tool %q: %v", t.Name, err))
	}
	if t.InputSchema == nil {
		t.InputSchema = inputSchema[In]()
	}
}

// checkSafetyLabels reports a label that a client would read as its unsafe default because it isn't set.
func checkSafetyLabels(a *mcp.ToolAnnotations) error {
	switch {
	case a == nil:
		return errors.New("no annotations")
	case a.OpenWorldHint == nil:
		return errors.New("openWorldHint isn't set")
	case !a.ReadOnlyHint && a.DestructiveHint == nil:
		return errors.New("destructiveHint isn't set on a tool that isn't read-only")
	}
	return nil
}

// The annotation sets. Each call returns new values, so a tool may change its own.

func readOnly() *mcp.ToolAnnotations {
	return &mcp.ToolAnnotations{ReadOnlyHint: true, OpenWorldHint: new(false)}
}

// writes is for a tool that changes the board but deletes nothing. destructiveHint must be false explicitly:
// MCP treats any tool that isn't read-only as destructive unless told otherwise.
func writes() *mcp.ToolAnnotations {
	return &mcp.ToolAnnotations{DestructiveHint: new(false), OpenWorldHint: new(false)}
}

// destructive is for a tool that deletes. Its description says the deletion is permanent and tells the agent
// to confirm with the user first.
func destructive() *mcp.ToolAnnotations {
	return &mcp.ToolAnnotations{DestructiveHint: new(true), OpenWorldHint: new(false)}
}

// inputSchema is the input schema of In, with the allowed values of every status and link-kind field.
func inputSchema[In any]() *jsonschema.Schema {
	s, err := jsonschema.For[In](&jsonschema.ForOptions{TypeSchemas: map[reflect.Type]*jsonschema.Schema{
		reflect.TypeFor[tracker.Status]():   enum(tracker.Statuses),
		reflect.TypeFor[tracker.LinkKind](): enum(tracker.LinkKinds),
	}})
	if err != nil {
		// An input type that has no schema is a programming error, found as soon as New runs.
		panic(fmt.Sprintf("input schema of %v: %v", reflect.TypeFor[In](), err))
	}
	allowNullInEnums(s)
	return s
}

// allowNullInEnums adds null to the allowed values of every enum in s whose type allows null. jsonschema.For
// gives a pointer field the type ["null", "string"] but keeps the enum as it is, so without this an explicit
// null for an optional status would fail the enum, with a garbled message, while a null summary passes.
//
// It walks only the subschemas jsonschema.For makes: properties, array items and map values.
func allowNullInEnums(s *jsonschema.Schema) {
	if s == nil {
		return
	}
	if len(s.Enum) > 0 && slices.Contains(s.Types, "null") && !slices.Contains(s.Enum, nil) {
		// Clip, so the append never writes into an array another schema shares.
		s.Enum = append(slices.Clip(s.Enum), nil)
	}
	for _, p := range s.Properties {
		allowNullInEnums(p)
	}
	allowNullInEnums(s.Items)
	allowNullInEnums(s.AdditionalProperties)
}

// enum is the schema of a string that must be one of values, taken from tracker so they can't drift from
// what the service accepts.
func enum[T ~string](values []T) *jsonschema.Schema {
	s := &jsonschema.Schema{Type: "string", Enum: make([]any, 0, len(values))}
	for _, v := range values {
		s.Enum = append(s.Enum, string(v))
	}
	return s
}

// Input types that more than one tool group uses.

// taskIDInput is the input of a tool that takes just a task ID, such as get_task and delete_task.
type taskIDInput struct {
	ID string `json:"id" jsonschema:"The task ID, <KEY>-<number>, such as BRD-12."`
}
