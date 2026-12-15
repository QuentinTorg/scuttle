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
func TestBodyClickSelectsAndDoubleClickRestoresSelection(t *testing.T) {
	m := testModel(t)
	rows := m.visible()
	m.toggleRow(0)
	m = bodyMouse(t, m, 2, tea.MouseActionPress)
	m = bodyMouse(t, m, 2, tea.MouseActionRelease)
	if m.focus != 2 || m.panel != "" || m.drag != nil || len(m.selected) != 2 || !m.selected[rows[2].Key] {
		t.Fatal("body click did not select and focus the row")
	}
	m = bodyMouse(t, m, 2, tea.MouseActionPress)
	next, _ := m.Update(tea.MouseMsg{X: 20, Y: 10, Button: tea.MouseButtonLeft, Action: tea.MouseActionRelease})
	m = next.(model)
	if m.panel != "details" || m.focus != 2 || len(m.selected) != 1 || !m.selected[rows[0].Key] || m.anchorKey != rows[0].Key {
		t.Fatal("double-click failed or altered selection")
	}
	if !strings.Contains(strings.Join(m.detailsLines(), "\n"), rows[2].Image.ID) {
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
			m.pressRow(0, 20, 10, now, true, false)
			m.finishDrag()
			m.pressRow(test.index, test.x, test.y, now.Add(test.delay), true, false)
			if (m.panel == "details") != test.want || test.want && len(m.selected) != 0 {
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
func TestBodyDragSelectsWithoutPrimingDetails(t *testing.T) {
	m := testModel(t)
	m = bodyMouse(t, m, 1, tea.MouseActionPress)
	m = bodyMouse(t, m, 4, tea.MouseActionMotion)
	assertRange(t, m, m.visible(), 1, 4, nil)
	m = bodyMouse(t, m, 1, tea.MouseActionRelease)
	m = bodyMouse(t, m, 1, tea.MouseActionPress)
	m = bodyMouse(t, m, 1, tea.MouseActionRelease)
	if m.panel != "" || m.drag != nil || len(m.selected) != 0 {
		t.Fatal("body drag primed double-click or left a selection")
	}
}
func TestCheckboxDragCanDriftIntoBodyAndKeepsAnchor(t *testing.T) {
	m := testModel(t)
	rows := m.visible()
	m, _ = rowMouse(t, m, 1, tea.MouseActionPress, false)
	m = bodyMouse(t, m, 5, tea.MouseActionMotion)
	m = bodyMouse(t, m, 5, tea.MouseActionRelease)
	assertRange(t, m, rows, 1, 5, nil)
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

func TestBodyRangeAcrossBlockedRow(t *testing.T) {
	for _, modifier := range []string{"shift", "ctrl", "button"} {
		t.Run(modifier, func(t *testing.T) {
			m := testModel(t)
			m.rows[4].Containers = []Container{{ID: "stopped"}}
			rows := m.visible()
			m = bodyMouse(t, m, 1, tea.MouseActionPress)
			m = bodyMouse(t, m, 1, tea.MouseActionRelease)
			if modifier == "button" {
				m, _ = click(t, m, "range-end", "")
			}
			_, regions := m.render()
			for _, r := range regions {
				if r.Action == "row" && r.Value == "7" {
					next, _ := m.Update(tea.MouseMsg{X: r.X + r.W - 2, Y: r.Y, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress, Shift: modifier == "shift", Ctrl: modifier == "ctrl"})
					m = next.(model)
					m = bodyMouse(t, m, 7, tea.MouseActionRelease)
					assertRange(t, m, rows, 1, 7, nil)
					if m.focus != 7 || m.anchorKey != rows[1].Key {
						t.Fatal("range focus or anchor changed")
					}
					return
				}
			}
			t.Fatal("no endpoint")
		})
	}
}
func TestSelectedViewBodyClick(t *testing.T) {
	for _, double := range []bool{true, false} {
		m := testModel(t)
		m.toggleRow(0)
		m.toggleRow(1)
		m.mode = "Selected"
		key := m.visible()[0].Key
		m = bodyMouse(t, m, 0, tea.MouseActionPress)
		m = bodyMouse(t, m, 0, tea.MouseActionRelease)
		if m.selected[key] || m.visible()[0].Key != key {
			t.Fatal("expected immediate toggle with stable geometry")
		}
		if double {
			m = bodyMouse(t, m, 0, tea.MouseActionPress)
			if m.panel != "details" || m.detailKey != key || len(m.selected) != 2 {
				t.Fatal("double-click changed selection or opened wrong image")
			}
		} else {
			next, _ := m.Update(clickExpired(m.rowClick.at))
			if len(next.(model).visible()) != 1 {
				t.Fatal("deselected row stayed visible")
			}
		}
	}
}
