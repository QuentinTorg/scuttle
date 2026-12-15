package main

import (
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

type clickExpired time.Time

type rowClick struct {
	key, anchor string
	selected    bool
	x, y        int
	at          time.Time
}

const doubleClickInterval = 400 * time.Millisecond

func nearClick(click rowClick, x, y int) bool {
	return click.y == y && x >= click.x-2 && x <= click.x+2
}
func (m *model) pressRow(index, x, y int, now time.Time, body, extend bool) tea.Cmd {
	previous := m.rowClick
	plain := body && !extend && !m.choosingRangeEnd
	elapsed := now.Sub(previous.at)
	if plain && previous.key != "" && elapsed >= 0 && elapsed <= doubleClickInterval && nearClick(previous, x, y) {
		rows := m.visible()
		if !m.busy && m.panel == "" && index >= 0 && index < len(rows) && rows[index].Key == previous.key {
			// Undo only the first click, including its change to the range anchor.
			if previous.selected {
				m.selected[previous.key] = true
			} else {
				delete(m.selected, previous.key)
			}
			m.anchorKey = previous.anchor
			m.rowClick = rowClick{}
			m.finishDrag()
			m.focus, m.detailKey = index, previous.key
			m.panel, m.panelOffset = "details", 0
			return nil
		}
	}
	anchor := m.anchorKey
	cmd := m.beginDrag(index, extend)
	m.rowClick = rowClick{}
	if plain && m.drag != nil {
		key := m.drag.rows[index].Key
		m.rowClick = rowClick{key: key, anchor: anchor, selected: m.drag.base[key], x: x, y: y, at: now}
		if m.mode == "Selected" {
			return tea.Batch(cmd, tea.Tick(doubleClickInterval, func(time.Time) tea.Msg { return clickExpired(now) }))
		}
	}
	return cmd
}
