package main

import (
	"fmt"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

type hoverFrameMsg struct{ token uint64 }
type renderedFrame struct {
	text    string
	regions []region
	hover   string
}

func hoverTarget(regions []region, x, y int) string {
	// Row highlighting covers the full row, even beyond its logical columns.
	target := ""
	for _, r := range regions {
		if r.Action == "backdrop" || r.Action == "modal" {
			continue
		}
		if r.Y == y && (r.Action == "row" || x >= r.X && x < r.X+r.W) {
			target = fmt.Sprintf("%s:%s:%d", r.Action, r.Value, r.Y)
		}
	}
	return target
}
func (m *model) prepareFrame() {
	text, regions := m.render()
	m.frame = &renderedFrame{text: text, regions: regions, hover: hoverTarget(regions, m.hoverX, m.hoverY)}
}

func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if mouse, ok := msg.(tea.MouseMsg); ok && mouse.Action == tea.MouseActionMotion && mouse.Button == tea.MouseButtonNone && m.drag == nil && m.resize == nil {
		m.hoverX, m.hoverY = mouse.X, mouse.Y
		if m.frame == nil {
			m.prepareFrame()
		}
		if m.hoverPending || hoverTarget(m.frame.regions, m.hoverX, m.hoverY) == m.frame.hover {
			return m, nil
		}
		// Mouse input may arrive faster than the terminal can display it. Keep the
		// newest position and render once per display interval, including a trailing
		// update when motion stops. Never throttle clicks or active drag gestures.
		m.hoverPending = true
		m.hoverSerial++
		token := m.hoverSerial
		return m, tea.Tick(time.Second/60, func(time.Time) tea.Msg { return hoverFrameMsg{token} })
	}
	if tick, ok := msg.(hoverFrameMsg); ok {
		if !m.hoverPending || tick.token != m.hoverSerial {
			return m, nil
		}
		m.hoverPending = false
		if m.frame == nil || hoverTarget(m.frame.regions, m.hoverX, m.hoverY) != m.frame.hover {
			m.prepareFrame()
		}
		return m, nil
	}
	next, cmd := m.update(msg)
	n := next.(model)
	// Other state changes are immediate and invalidate any queued hover frame.
	n.hoverPending = false
	n.prepareFrame()
	return n, cmd
}
