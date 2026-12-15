package main

import (
	"net"
	"net/http"
	"sync"
)

// newConns tracks the server's connections that haven't sent a whole request yet, so shutdown can close
// them. http.Server.Shutdown counts such a connection as busy until it is 5s old, and browsers keep spare
// connections open, so one of them would hold up every stop by 5s.
type newConns struct {
	mu    sync.Mutex
	conns map[net.Conn]struct{}
	// closing is set once shutdown has started. A connection the server accepted just before then is closed
	// as soon as it is seen.
	closing bool
}

// track is the server's ConnState hook.
func (c *newConns) track(conn net.Conn, state http.ConnState) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if state != http.StateNew {
		delete(c.conns, conn)
		return
	}
	if c.closing {
		conn.Close()
		return
	}
	if c.conns == nil {
		c.conns = make(map[net.Conn]struct{})
	}
	c.conns[conn] = struct{}{}
}

// closeAll closes every connection that hasn't sent a whole request yet, and any that is accepted later.
func (c *newConns) closeAll() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.closing = true
	for conn := range c.conns {
		conn.Close()
	}
	clear(c.conns)
}
