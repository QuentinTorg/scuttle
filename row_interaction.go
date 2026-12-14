package main

import "time"

type rowClick struct {
	key  string
	x, y int
	at   time.Time
}

const doubleClickInterval = 400 * time.Millisecond

func nearClick(click rowClick, x, y int) bool {
	return click.y == y && x >= click.x-2 && x <= click.x+2
}
func (m *model) focusRow(index, x, y int, now time.Time) {
	m.finishDrag()
	rows := m.visible()
	if index < 0 || index >= len(rows) || m.busy || m.panel != "" {
		return
	}
	m.focus = index
	m.filterEditing = false
	key := rows[index].Key
	elapsed := now.Sub(m.rowClick.at)
	// Identify the reference, not its visual row number: aliases and rows can
	// move. Double-clicking inspects only; it never changes removal selection.
	if m.rowClick.key == key && elapsed >= 0 && elapsed <= doubleClickInterval && nearClick(m.rowClick, x, y) {
		m.detailKey = key
		m.panel = "details"
		m.panelOffset = 0
		m.rowClick = rowClick{}
	} else {
		m.rowClick = rowClick{key: key, x: x, y: y, at: now}
	}
}
