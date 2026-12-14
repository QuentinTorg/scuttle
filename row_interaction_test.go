package main

import (
	"fmt"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

func bodyMouse(t *testing.T, m model, index int, action tea.MouseAction) model {
	t.Helper()
	_, regions := m.render()
	for _, r := range regions {
		if r.Action == "row" && r.Value == fmt.Sprint(index) {
			next, _ := m.Update(tea.MouseMsg{X: 20, Y: r.Y, Button: tea.MouseButtonLeft, Action: action})
			return next.(model)
		}
	}
	t.Fatalf("missing row body %d", index)
	return m
}
func TestBodyClickFocusesAndDoubleClickShowsDetailsWithoutSelection(t *testing.T) {
	m := testModel(t)
	rows := m.visible()
	m.selected[rows[0].Key] = true
	m = bodyMouse(t, m, 3, tea.MouseActionPress)
	m = bodyMouse(t, m, 3, tea.MouseActionRelease)
	if m.focus != 3 || m.panel != "" || m.drag != nil || len(m.selected) != 1 {
		t.Fatal("body click selected, dragged, or opened details")
	}
	m = bodyMouse(t, m, 3, tea.MouseActionPress)
	next, _ := m.Update(tea.MouseMsg{X: 20, Y: 10, Button: tea.MouseButtonLeft, Action: tea.MouseActionRelease})
	m = next.(model)
	if m.panel != "details" || m.focus != 3 || len(m.selected) != 1 || !m.selected[rows[0].Key] {
		t.Fatal("double-click failed or altered selection")
	}
	if !strings.Contains(strings.Join(m.detailsLines(), "\n"), rows[3].Image.ID) {
		t.Fatal("details inspect wrong image")
	}
}
func TestDoubleClickRequiresSameReferenceNearbyAndWithinTime(t *testing.T) {
	now := time.Now()
	for _, test := range []struct {
		name        string
		index, x, y int
		delay       time.Duration
		want        bool
	}{
		{"same", 0, 20, 10, 200 * time.Millisecond, true},
		{"different reference", 1, 20, 10, 100 * time.Millisecond, false},
		{"too late", 0, 20, 10, doubleClickInterval + time.Millisecond, false},
		{"far away", 0, 25, 10, 100 * time.Millisecond, false},
		{"other line", 0, 20, 11, 100 * time.Millisecond, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			m := testModel(t)
			m.focusRow(0, 20, 10, now)
			m.focusRow(test.index, test.x, test.y, now.Add(test.delay))
			if (m.panel == "details") != test.want || len(m.selected) != 0 {
				t.Fatal("incorrect double-click detection")
			}
		})
	}
}
func TestCheckboxDoubleClickNeverOpensDetails(t *testing.T) {
	m := testModel(t)
	for n := 0; n < 2; n++ {
		m, _ = rowMouse(t, m, 0, tea.MouseActionPress, false)
		m, _ = rowMouse(t, m, 0, tea.MouseActionRelease, false)
	}
	if m.panel != "" || len(m.selected) != 0 {
		t.Fatal("checkbox double-click opened details or failed to toggle twice")
	}
}
func TestBodyDragDoesNotSelectOrPrimeDetails(t *testing.T) {
	m := testModel(t)
	m = bodyMouse(t, m, 1, tea.MouseActionPress)
	m = bodyMouse(t, m, 4, tea.MouseActionMotion)
	m = bodyMouse(t, m, 1, tea.MouseActionRelease)
	m = bodyMouse(t, m, 1, tea.MouseActionPress)
	m = bodyMouse(t, m, 1, tea.MouseActionRelease)
	if m.panel != "" || m.drag != nil || len(m.selected) != 0 {
		t.Fatal("body drag selected or primed double-click")
	}
}
func TestCheckboxDragCanDriftIntoBodyAndKeepsAnchor(t *testing.T) {
	m := testModel(t)
	rows := m.visible()
	m, _ = rowMouse(t, m, 1, tea.MouseActionPress, false)
	m = bodyMouse(t, m, 5, tea.MouseActionMotion)
	m = bodyMouse(t, m, 5, tea.MouseActionRelease)
	assertRange(t, m, rows, 1, 5, nil)
	m = bodyMouse(t, m, 7, tea.MouseActionPress)
	m = bodyMouse(t, m, 7, tea.MouseActionRelease)
	m, _ = rowMouse(t, m, 8, tea.MouseActionPress, true)
	m, _ = rowMouse(t, m, 8, tea.MouseActionRelease, true)
	assertRange(t, m, rows, 1, 8, nil)
	if m.panel != "" {
		t.Fatal("checkbox range opened details")
	}
}
func TestProtectedRowDetailsAndInterveningControls(t *testing.T) {
	m := testModel(t)
	m.rows[1].Containers = []Container{{ID: "retained", Status: "exited"}}
	m = bodyMouse(t, m, 1, tea.MouseActionPress)
	m = bodyMouse(t, m, 1, tea.MouseActionRelease)
	m = bodyMouse(t, m, 1, tea.MouseActionPress)
	if m.panel != "details" || len(m.selected) != 0 {
		t.Fatal("protected image details unavailable")
	}
	m, _ = click(t, m, "close", "")
	m = bodyMouse(t, m, 1, tea.MouseActionPress)
	m = bodyMouse(t, m, 1, tea.MouseActionRelease)
	m, _ = click(t, m, "sort", "Date")
	m = bodyMouse(t, m, 1, tea.MouseActionPress)
	m = bodyMouse(t, m, 1, tea.MouseActionRelease)
	if m.panel != "" {
		t.Fatal("intervening control failed to reset double-click")
	}
	_, regions := m.render()
	for _, r := range regions {
		if r.Action == "details" {
			t.Fatal("obsolete Details button remains")
		}
	}
}
