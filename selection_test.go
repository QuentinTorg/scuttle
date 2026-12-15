package main

import (
	"fmt"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

func rowMouse(t *testing.T, m model, index int, action tea.MouseAction, shift bool) (model, tea.Cmd) {
	t.Helper()
	_, regions := m.render()
	for _, r := range regions {
		if r.Action == "toggle" && r.Value == fmt.Sprint(index) {
			n, cmd := m.Update(tea.MouseMsg{X: r.X + min(20, r.W/2), Y: r.Y, Button: tea.MouseButtonLeft, Action: action, Shift: shift})
			return n.(model), cmd
		}
	}
	t.Fatalf("row %d not in viewport", index)
	return m, nil
}
func assertRange(t *testing.T, m model, rows []Row, first, last int, extra map[string]bool) {
	t.Helper()
	want := copySelection(extra)
	for n := min(first, last); n <= max(first, last); n++ {
		if !m.blocked(rows[n]) {
			want[rows[n].Key] = true
		}
	}
	if len(want) != len(m.selected) {
		t.Fatalf("wanted %d selected, got %d", len(want), len(m.selected))
	}
	for key := range want {
		if !m.selected[key] {
			t.Fatalf("missing %s", key)
		}
	}
}
func TestCheckboxClickTogglesSelection(t *testing.T) {
	m := testModel(t)
	key := m.visible()[0].Key
	m, _ = rowMouse(t, m, 0, tea.MouseActionPress, false)
	if !m.selected[key] {
		t.Fatal("checkbox click did not select")
	}
	m, _ = rowMouse(t, m, 0, tea.MouseActionRelease, false)
	m, _ = rowMouse(t, m, 0, tea.MouseActionPress, false)
	m, _ = rowMouse(t, m, 0, tea.MouseActionRelease, false)
	if m.selected[key] || m.drag != nil {
		t.Fatal("second click did not deselect or release gesture")
	}
}
func TestDragRangeShrinksReversesAndPreservesOtherSelections(t *testing.T) {
	m := testModel(t)
	rows := m.visible()
	m.selected[rows[12].Key] = true
	extra := map[string]bool{rows[12].Key: true}
	m, _ = rowMouse(t, m, 3, tea.MouseActionPress, false)
	m, _ = rowMouse(t, m, 7, tea.MouseActionMotion, false)
	assertRange(t, m, rows, 3, 7, extra)
	m, _ = rowMouse(t, m, 5, tea.MouseActionMotion, false)
	assertRange(t, m, rows, 3, 5, extra)
	m, _ = rowMouse(t, m, 1, tea.MouseActionMotion, false)
	assertRange(t, m, rows, 3, 1, extra)
	m, _ = rowMouse(t, m, 1, tea.MouseActionRelease, false)
	m, _ = rowMouse(t, m, 6, tea.MouseActionMotion, false)
	assertRange(t, m, rows, 3, 1, extra)
}
func TestDragStartingSelectedDeselectsOnlyItsRange(t *testing.T) {
	m := testModel(t)
	m.mode = "Unused" // This gesture needs a contiguous range of selectable rows.
	rows := m.visible()
	for n := 0; n < 9; n++ {
		m.selected[rows[n].Key] = true
	}
	m, _ = rowMouse(t, m, 2, tea.MouseActionPress, false)
	m, _ = rowMouse(t, m, 6, tea.MouseActionMotion, false)
	m, _ = rowMouse(t, m, 4, tea.MouseActionMotion, false)
	m, _ = rowMouse(t, m, 4, tea.MouseActionRelease, false)
	for n := 0; n < 9; n++ {
		want := n < 2 || n > 4
		if m.selected[rows[n].Key] != want {
			t.Fatalf("unexpected deselection at row %d", n)
		}
	}
}
func TestShiftClickKeepsAnchorAndSkipsProtectedRows(t *testing.T) {
	m := testModel(t)
	m.rows[4].Containers = []Container{{ID: "retained", Status: "exited"}}
	rows := m.visible()
	m, _ = rowMouse(t, m, 1, tea.MouseActionPress, false)
	m, _ = rowMouse(t, m, 1, tea.MouseActionRelease, false)
	anchor := m.anchorKey
	m, _ = rowMouse(t, m, 7, tea.MouseActionPress, true)
	m, _ = rowMouse(t, m, 7, tea.MouseActionRelease, true)
	assertRange(t, m, rows, 1, 7, nil)
	if m.selected[rows[4].Key] || m.anchorKey != anchor {
		t.Fatal("protected row selected or Shift changed anchor")
	}
}
func TestRangeUsesSortedFilteredView(t *testing.T) {
	m := testModel(t)
	m.filter = "example/dev"
	m.sortBy("Date")
	rows := m.visible()
	hidden := ""
	for _, r := range m.rows {
		if r.Repo == "example/runtime" {
			hidden = r.Key
			break
		}
	}
	m.selected[hidden] = true
	m, _ = rowMouse(t, m, 1, tea.MouseActionPress, false)
	m, _ = rowMouse(t, m, 6, tea.MouseActionMotion, false)
	m, _ = rowMouse(t, m, 6, tea.MouseActionRelease, false)
	assertRange(t, m, rows, 1, 6, map[string]bool{hidden: true})
}
func TestSelectedViewDoesNotCollapseUnderDrag(t *testing.T) {
	m := testModel(t)
	m.mode = "Unused" // This gesture needs a contiguous range of selectable rows.
	rows := m.visible()
	for n := 0; n < 9; n++ {
		m.selected[rows[n].Key] = true
	}
	m.mode = "Selected"
	m, _ = rowMouse(t, m, 2, tea.MouseActionPress, false)
	m, _ = rowMouse(t, m, 5, tea.MouseActionMotion, false)
	if len(m.visible()) != 9 {
		t.Fatal("selected view moved rows during drag")
	}
	m, _ = rowMouse(t, m, 5, tea.MouseActionRelease, false)
	if len(m.visible()) != 5 {
		t.Fatalf("selected view did not settle after release: %d", len(m.visible()))
	}
}
func TestDragAutoscrollAndStaleTicks(t *testing.T) {
	m := testModel(t)
	m.height = 22
	m, _ = rowMouse(t, m, 0, tea.MouseActionPress, false)
	token := m.drag.token
	_, regions := m.render()
	lastY := 0
	for _, r := range regions {
		if r.Action == "toggle" {
			lastY = max(lastY, r.Y)
		}
	}
	m.hoverY = lastY + 2
	n, cmd := m.Update(dragScrollMsg{token})
	m = n.(model)
	if m.top == 0 || cmd == nil || len(m.selected) < 2 {
		t.Fatal("held drag did not scroll/extend")
	}
	n, _ = m.Update(tea.MouseMsg{X: 20, Y: lastY, Button: tea.MouseButtonLeft, Action: tea.MouseActionRelease})
	m = n.(model)
	top, count := m.top, len(m.selected)
	n, cmd = m.Update(dragScrollMsg{token})
	m = n.(model)
	if cmd != nil || m.top != top || len(m.selected) != count {
		t.Fatal("released gesture was changed by stale timer")
	}
}
func TestOrdinaryUntaggedVisibleButIntermediatesHiddenAndProtected(t *testing.T) {
	m := testModel(t)
	ordinary := 0
	for _, r := range m.visible() {
		if len(r.Image.Tags) == 0 {
			ordinary++
		}
	}
	if ordinary == 0 {
		t.Fatal("ordinary untagged images hidden by default")
	}
	i := m.snapshot.Images[0]
	i.ID = "sha256:hidden-build-intermediate"
	i.Tags = nil
	i.Kind = kindIntermediate
	m.snapshot.Images = append(m.snapshot.Images, i)
	m.rows = rowsFor(m.snapshot)
	applySort(m.rows, m.sorts)
	for _, r := range m.visible() {
		if r.Image.ID == i.ID {
			t.Fatal("intermediate visible by default")
		}
	}
	m, _ = click(t, m, "filters", "")
	m, _ = click(t, m, "toggle-intermediates", "")
	found := false
	for n, r := range m.visible() {
		if r.Image.ID == i.ID {
			found = true
			m.toggleRow(n)
			if m.selected[r.Key] {
				t.Fatal("build intermediate selectable")
			}
		}
	}
	if !found {
		t.Fatal("Show intermediates did not reveal intermediate")
	}
}

func TestRangeButtonSkipsBlockedRowsAndMatchesShiftAcrossPages(t *testing.T) {
	m := testModel(t)
	m.height = 22
	m.rows[8].Containers = []Container{{ID: "stopped", Status: "exited"}}
	rows := m.visible()
	m, _ = rowMouse(t, m, 2, tea.MouseActionPress, false)
	m, _ = rowMouse(t, m, 2, tea.MouseActionRelease, false)
	m, _ = click(t, m, "range-end", "")
	m, _ = click(t, m, "scroll-to", fmt.Sprint(len(rows)-m.pageSize()))
	if !m.choosingRangeEnd {
		t.Fatal("scroll cancelled range")
	}
	end := len(rows) - 2
	m, _ = rowMouse(t, m, end, tea.MouseActionPress, false)
	m, _ = rowMouse(t, m, end, tea.MouseActionRelease, false)
	assertRange(t, m, rows, 2, end, nil)
	if m.choosingRangeEnd || m.drag != nil || m.selected[rows[8].Key] {
		t.Fatal("range stays armed or selected locked image")
	}
}
func TestRangeButtonCanCancelAndProtectedClickKeepsAnchor(t *testing.T) {
	m := testModel(t)
	m.rows[3].Containers = []Container{{ID: "protected"}}
	rows := m.visible()
	m, _ = rowMouse(t, m, 1, tea.MouseActionPress, false)
	m, _ = rowMouse(t, m, 1, tea.MouseActionRelease, false)
	m, _ = rowMouse(t, m, 3, tea.MouseActionPress, false)
	m, _ = rowMouse(t, m, 3, tea.MouseActionRelease, false)
	if m.anchorKey != rows[1].Key {
		t.Fatal("protected press replaced starting box")
	}
	m, _ = click(t, m, "range-end", "")
	m, _ = click(t, m, "range-end", "")
	m, _ = rowMouse(t, m, 6, tea.MouseActionPress, false)
	if len(m.selected) != 2 || !m.selected[rows[6].Key] || m.choosingRangeEnd {
		t.Fatal("cancel left range armed")
	}
}

func TestCtrlClickExtendsCheckboxRangeAcrossBlockedRow(t *testing.T) {
	m := testModel(t)
	m.rows[3].Containers = []Container{{ID: "stopped"}}
	rows := m.visible()
	m, _ = rowMouse(t, m, 1, tea.MouseActionPress, false)
	m, _ = rowMouse(t, m, 1, tea.MouseActionRelease, false)
	_, rs := m.render()
	for _, r := range rs {
		if r.Action == "toggle" && r.Value == "6" {
			for _, action := range []tea.MouseAction{tea.MouseActionPress, tea.MouseActionRelease} {
				next, _ := m.Update(tea.MouseMsg{X: r.X + 1, Y: r.Y, Button: tea.MouseButtonLeft, Action: action, Ctrl: true})
				m = next.(model)
			}
			assertRange(t, m, rows, 1, 6, nil)
			if m.anchorKey != rows[1].Key {
				t.Fatal("Ctrl-click moved the range anchor")
			}
			return
		}
	}
	t.Fatal("missing end checkbox")
}
