package tui

import (
	tea "charm.land/bubbletea/v2"
	zone "github.com/lrstanley/bubblezone/v2"
)

// zones wraps the app's own bubblezone manager (not the package-global one), so each Model has separate click regions.
//
// Zone IDs follow one pattern per kind of element: tab:<name>, btn:<label>, field:<i>, opt:<field>:<i>, project:<key>,
// setting:<row>, card:<id>, col:<status>, add:<status>, task:<field>, chip:<status>, link:<kind>:<id> (a task can be
// linked twice with different kinds) and comment:<id>. Zones can nest: a card's zone lies inside its column's, and a
// link's inside the task view's pane.
type zones struct {
	m *zone.Manager
}

func newZones() *zones { return &zones{m: zone.New()} }

// mark makes s a click region with the given ID.
func (z *zones) mark(id, s string) string { return z.m.Mark(id, s) }

// scan records where the regions are on screen and strips their markers. Only the root View calls it.
func (z *zones) scan(s string) string { return z.m.Scan(s) }

// hit reports whether the mouse event is inside the region with the given ID, as of the last scan.
func (z *zones) hit(msg tea.MouseMsg, id string) bool { return z.m.Get(id).InBounds(msg) }

func (z *zones) close() { z.m.Close() }
