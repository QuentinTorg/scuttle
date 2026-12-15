package main

import (
	"context"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

func passiveMotion(m model, x, y int) (model, tea.Cmd) {
	next, cmd := m.Update(tea.MouseMsg{X: x, Y: y, Button: tea.MouseButtonNone, Action: tea.MouseActionMotion})
	return next.(model), cmd
}
func TestHoverCoalescesAndRendersFinalPosition(t *testing.T) {
	m := testModel(t)
	_, rs := m.render()
	var first, last region
	for _, r := range rs {
		if r.Action == "filter" {
			first = r
		}
		if r.Action == "filters" {
			last = r
		}
	}
	before := m.frame
	var cmd tea.Cmd
	m, cmd = passiveMotion(m, first.X, first.Y)
	if cmd == nil || !m.hoverPending || m.frame != before {
		t.Fatal("hover did not defer expensive frame")
	}
	token := m.hoverSerial
	m, cmd = passiveMotion(m, last.X, last.Y)
	if cmd != nil || m.hoverSerial != token || m.frame != before {
		t.Fatal("hover burst scheduled extra work")
	}
	next, _ := m.Update(hoverFrameMsg{token})
	m = next.(model)
	if m.hoverPending || m.frame == before || m.frame.hover != hoverTarget(m.frame.regions, last.X, last.Y) {
		t.Fatal("final hover position was lost")
	}
	settled := m.frame
	m, cmd = passiveMotion(m, last.X+1, last.Y)
	if cmd != nil || m.frame != settled {
		t.Fatal("same-button motion rebuilt frame")
	}
	next, cmd = m.Update(hoverFrameMsg{token})
	m = next.(model)
	if cmd != nil || m.frame != settled {
		t.Fatal("stale hover tick rebuilt frame")
	}
}
func TestClickIsImmediateAndInvalidatesQueuedHover(t *testing.T) {
	m := testModel(t)
	m.mode = "Unused" // This gesture needs a contiguous range of selectable rows.
	_, rs := m.render()
	for _, r := range rs {
		if r.Action == "filter" {
			m, _ = passiveMotion(m, r.X, r.Y)
			break
		}
	}
	token := m.hoverSerial
	m, _ = rowMouse(t, m, 0, tea.MouseActionPress, false)
	if len(m.selected) != 1 || m.hoverPending || m.drag == nil {
		t.Fatal("click was delayed by hover")
	}
	clicked := m.frame
	next, _ := m.Update(hoverFrameMsg{token})
	m = next.(model)
	if m.frame != clicked || len(m.selected) != 1 {
		t.Fatal("stale hover changed click result")
	}
	m, _ = rowMouse(t, m, 3, tea.MouseActionMotion, false)
	if len(m.selected) != 4 || m.hoverPending {
		t.Fatal("active drag was throttled")
	}
}
func BenchmarkPassiveHover(b *testing.B) {
	backend := newDemo()
	s, _ := backend.Load(context.Background())
	m := newModel(backend, true)
	next, _ := m.Update(loadedMsg{s, nil})
	m = next.(model)
	next, _ = m.Update(tea.WindowSizeMsg{Width: 140, Height: 38})
	m = next.(model)
	b.ResetTimer()
	for n := 0; n < b.N; n++ {
		m, _ = passiveMotion(m, n%100+1, 4)
		_ = m.View()
	}
}

func TestMouseKeyboardShareRowFocus(t *testing.T) {
	m := testModel(t)
	m.toggleRow(0)
	m.prepareFrame()
	var y int
	for _, r := range m.frame.regions {
		if r.Action == "row" && r.Value == "5" {
			y = r.Y
			break
		}
	}
	if y == 0 {
		t.Fatal("missing sixth row")
	}
	apply := func(msg tea.Msg) {
		next, _ := m.Update(msg)
		m = next.(model)
	}
	check := func(want int) {
		t.Helper()
		if m.focus != want || len(m.selected) != 1 || !m.selected[m.rows[0].Key] {
			t.Fatalf("wanted focus %d and only the original check, got %d and %v", want, m.focus, m.selected)
		}
		// The focused row has a blue leading border. Checked images keep
		// their independent selection color when the cursor moves away.
		view := m.View()
		count := strings.Count(view, paint("│", fgBlue, bgFocus, false)) +
			strings.Count(view, paint("│", fgBlue, bgSelectedFocus, false))
		if count != 1 {
			t.Fatalf("expected one row cursor, got %d", count)
		}
	}
	m, _ = passiveMotion(m, 3, y)
	apply(hoverFrameMsg{m.hoverSerial})
	check(5)
	apply(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'j'}})
	check(6)
	apply(tea.MouseMsg{X: 20, Y: y, Button: tea.MouseButtonWheelDown, Action: tea.MouseActionPress})
	check(8)
	apply(tea.KeyMsg{Type: tea.KeyUp})
	check(7)
	m, _ = passiveMotion(m, 20, y+1)
	token := m.hoverSerial
	apply(tea.KeyMsg{Type: tea.KeyDown})
	apply(hoverFrameMsg{token})
	check(10)
	for i := 0; i < m.pageSize(); i++ {
		apply(tea.KeyMsg{Type: tea.KeyDown})
	}
	check(10 + m.pageSize())
}
