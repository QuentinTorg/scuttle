package main

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

func TestModalPreservesVisibleBackgroundAndOnlyExposesModalControls(t *testing.T) {
	for _, panel := range []string{"filter", "details", "confirm", "results", "filters", "menu"} {
		t.Run(panel, func(t *testing.T) {
			m := testModel(t)
			m.width = 140
			m.height = 38
			m.top = 3
			m.focus = 5
			m.left = 0
			m.selected[m.visible()[0].Key] = true
			m.filters = map[string]columnFilter{"Age": mustFilter(t, "Age", "older than", "1d", "")}
			base, _ := m.render()
			baseLines := strings.Split(base, "\n")
			if panel == "filter" {
				m.openColumnFilter("Name")
			} else {
				m.panel = panel
			}
			view, rs := m.render()
			lines := strings.Split(view, "\n")
			modal := map[int]region{}
			for _, r := range rs {
				if r.Action == "modal" {
					modal[r.Y] = r
				}
				if r.Action == "toggle" || r.Action == "row" || r.Action == "sort" || r.Action == "review" {
					t.Fatal("background control exposed")
				}
			}
			if len(modal) == 0 || len(modal) >= m.height {
				t.Fatal("modal covers entire screen")
			}
			for y, line := range lines {
				if r, ok := modal[y]; ok {
					for _, span := range [][2]int{{0, r.X}, {r.X + r.W, m.width}} {
						if ansi.Strip(ansi.Cut(line, span[0], span[1])) != ansi.Strip(ansi.Cut(baseLines[y], span[0], span[1])) {
							t.Fatalf("background changed outside modal on row %d", y)
						}
					}
				} else if ansi.Strip(line) != ansi.Strip(baseLines[y]) {
					t.Fatalf("background disappeared on row %d", y)
				}
			}
			assertOpaque(t, view, m.width, m.height)
			if m.top != 3 || m.focus != 5 || len(m.selected) != 1 {
				t.Fatal("opening modal changed table state")
			}
		})
	}
}
func TestBackdropCancelsDraftWithoutClickingThrough(t *testing.T) {
	m := testModel(t)
	key := m.visible()[0].Key
	m.selected[key] = true
	m.setColumnFilter(mustFilter(t, "Name", "contains", "example", ""))
	m.openColumnFilter("Name")
	m.draft.A = "unapplied change"
	// This is a checkbox coordinate in the underlying table, outside the dialog.
	background := m
	background.panel = ""
	_, rs := background.render()
	y := 0
	for _, r := range rs {
		if r.Action == "toggle" {
			y = r.Y
			break
		}
	}
	n, _ := m.Update(tea.MouseMsg{X: 3, Y: y, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
	m = n.(model)
	if m.panel != "" || m.filters["Name"].A != "example" || len(m.selected) != 1 || !m.selected[key] {
		t.Fatal("backdrop applied draft or clicked through")
	}
}
func TestInsidePaddingDoesNotDismissAndWheelScrollsOnlyModal(t *testing.T) {
	m := testModel(t)
	m.panel = "details"
	m.top = 2
	_, rs := m.render()
	var border region
	for _, r := range rs {
		if r.Action == "modal" {
			border = r
			break
		}
	}
	n, _ := m.Update(tea.MouseMsg{X: border.X, Y: border.Y, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
	m = n.(model)
	if m.panel != "details" {
		t.Fatal("border dismissed modal")
	}
	n, _ = m.Update(tea.MouseMsg{X: border.X + 2, Y: border.Y + 2, Button: tea.MouseButtonWheelDown, Action: tea.MouseActionPress})
	m = n.(model)
	if m.top != 2 || m.panelOffset != 1 {
		t.Fatalf("wheel state: top=%d offset=%d panel=%s", m.top, m.panelOffset, m.panel)
	}
	m, _ = click(t, m, "backdrop", "")
	if m.panel != "" || m.top != 2 {
		t.Fatal("backdrop did not dismiss while preserving scroll")
	}
}
func TestModalUnicodeEdgesAndHoverCoordinates(t *testing.T) {
	m := testModel(t)
	m.width = 110
	m.height = 30
	for n := range m.rows {
		m.rows[n].Repo = "工具/" + strings.Repeat("測", 35)
	}
	m.openColumnFilter("Name")
	view, rs := m.render()
	assertOpaque(t, view, m.width, m.height)
	for _, r := range rs {
		if r.Action == "filter-apply" {
			m.hoverX, m.hoverY = r.X+1, r.Y
			hovered, _ := m.render()
			normal := ansi.Cut(strings.Split(view, "\n")[r.Y], r.X, r.X+r.W)
			changed := ansi.Cut(strings.Split(hovered, "\n")[r.Y], r.X, r.X+r.W)
			if normal == changed || ansi.Strip(normal) != ansi.Strip(changed) {
				t.Fatal("hover is not aligned to centered button")
			}
			return
		}
	}
	t.Fatal("Apply missing")
}
