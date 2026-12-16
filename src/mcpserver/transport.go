package mcpserver

import (
	"context"
	"errors"
	"io"
	"sync/atomic"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// IOTransport is newline-delimited JSON-RPC over a reader and a writer, such as stdin and stdout, as the SDK's
// StdioTransport is. It also notes when its input has ended, so that Run can tell the client hanging up from a
// failure: once the SDK has read to the end of the input, it refuses to send any answer still pending and
// reports that as an error.
type IOTransport struct {
	in  *endReader
	out io.Writer
}

// NewIOTransport returns a transport that reads the client's messages from in and writes the server's to out.
// When the session ends, in is closed if it is an io.Closer, and out is left open, as StdioTransport does
// with stdin and stdout.
func NewIOTransport(in io.Reader, out io.Writer) *IOTransport {
	return &IOTransport{in: &endReader{r: in}, out: out}
}

// Connect implements mcp.Transport. The connection is the SDK's own, unwrapped: a wrapper would hide the
// session hooks it relies on, such as refusing batches once the client has chosen a protocol version without them.
func (t *IOTransport) Connect(ctx context.Context) (mcp.Connection, error) {
	return (&mcp.IOTransport{Reader: t.in, Writer: nopCloser{t.out}}).Connect(ctx)
}

// inputEnded reports whether a read of the input has hit its end.
func (t *IOTransport) inputEnded() bool {
	return t.in.ended.Load()
}

// endReader records when a read hits the end of r.
type endReader struct {
	r     io.Reader
	ended atomic.Bool
}

func (e *endReader) Read(p []byte) (int, error) {
	n, err := e.r.Read(p)
	if errors.Is(err, io.EOF) {
		e.ended.Store(true)
	}
	return n, err
}

func (e *endReader) Close() error {
	if c, ok := e.r.(io.Closer); ok {
		return c.Close()
	}
	return nil
}

type nopCloser struct {
	io.Writer
}

func (nopCloser) Close() error { return nil }
