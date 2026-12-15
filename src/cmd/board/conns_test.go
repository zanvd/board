package main

import (
	"net"
	"net/http"
	"testing"
)

// fakeConn records whether it was closed. Only Close is ever called on it.
type fakeConn struct {
	net.Conn
	closed bool
}

func (c *fakeConn) Close() error {
	c.closed = true
	return nil
}

func TestNewConnsClosesOnlyConnectionsWithoutARequest(t *testing.T) {
	t.Parallel()
	var c newConns
	waiting, busy, idle := &fakeConn{}, &fakeConn{}, &fakeConn{}
	for _, conn := range []*fakeConn{waiting, busy, idle} {
		c.track(conn, http.StateNew)
	}
	c.track(busy, http.StateActive)
	c.track(idle, http.StateActive)
	c.track(idle, http.StateIdle)

	c.closeAll()
	if !waiting.closed {
		t.Error("a connection that hasn't sent a request was left open")
	}
	if busy.closed || idle.closed {
		t.Errorf("closed = %v (active), %v (idle); Shutdown handles those", busy.closed, idle.closed)
	}

	// The server can accept a connection just before its listener closes, and report it after closeAll.
	late := &fakeConn{}
	c.track(late, http.StateNew)
	if !late.closed {
		t.Error("a connection accepted after shutdown started was left open")
	}
	// Closing more than once is harmless.
	c.closeAll()
}
