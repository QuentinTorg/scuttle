package main

import (
	tea "github.com/charmbracelet/bubbletea"
	"testing"
)

func resizeRegion(t *testing.T, m model, index string) region {
	t.Helper()
	_, rs := m.render()
	for _, r := range rs {
		if r.Action == "resize" && r.Value == index {
			return r
		}
	}
	t.Fatalf("missing resize handle %s", index)
	return region{}
}
func mouseResize(m model, r region, dx int, action tea.MouseAction) model {
	n, _ := m.Update(tea.MouseMsg{X: r.X + dx, Y: r.Y, Button: tea.MouseButtonLeft, Action: action})
	return n.(model)
}
func TestAutomaticColumnsFitAndLastHandleReachable(t *testing.T) {
	for _, width := range []int{70, 80, 100, 120, 180, 250} {
		m := testModel(t)
		m.width = width
		if m.maxHorizontal() != 0 || columnWidth(m.tableColumns()) != width-8 {
			t.Fatalf("columns do not fit width %d", width)
		}
		last := resizeRegion(t, m, "6")
		if last.X != width-3 {
			t.Fatalf("last handle misplaced at width %d: %d", width, last.X)
		}
	}
}
func TestResizeDoesNotSortOrSelectAndPreservesOtherColumns(t *testing.T) {
	m := testModel(t)
	before := m.tableColumns()
	oldSort := append([]sortKey(nil), m.sorts...)
	r := resizeRegion(t, m, "0")
	m = mouseResize(m, r, 0, tea.MouseActionPress)
	m = mouseResize(m, r, 17, tea.MouseActionMotion)
	m = mouseResize(m, r, 17, tea.MouseActionRelease)
	after := m.tableColumns()
	if after[0].Width != before[0].Width+17 || m.resize != nil || m.maxHorizontal() != 17 {
		t.Fatal("resize did not finish at requested width")
	}
	for n := 1; n < len(after); n++ {
		if after[n].Width != before[n].Width {
			t.Fatal("resize changed another column")
		}
	}
	if len(m.selected) != 0 || len(m.sorts) != len(oldSort) {
		t.Fatal("resize selected rows or changed sort")
	}
	for n := range oldSort {
		if m.sorts[n] != oldSort[n] {
			t.Fatal("resize changed sort")
		}
	}
	n, _ := m.Update(tea.MouseMsg{X: r.X + 30, Y: r.Y, Button: tea.MouseButtonNone, Action: tea.MouseActionMotion})
	m = n.(model)
	if m.tableColumns()[0].Width != after[0].Width {
		t.Fatal("hover resized column after release")
	}
	m, _ = click(t, m, "fit-columns", "")
	if m.columnWidths != nil || m.left != 0 || m.maxHorizontal() != 0 {
		t.Fatal("fit did not restore automatic layout")
	}
}
func TestManualWidthsSurviveRefreshAndTerminalResize(t *testing.T) {
	m := testModel(t)
	r := resizeRegion(t, m, "1")
	m = mouseResize(m, r, 0, tea.MouseActionPress)
	m = mouseResize(m, r, 12, tea.MouseActionRelease)
	width := m.tableColumns()[1].Width
	n, _ := m.Update(loadedMsg{Snapshot: m.snapshot})
	m = n.(model)
	n, _ = m.Update(tea.WindowSizeMsg{Width: 90, Height: 30})
	m = n.(model)
	if m.tableColumns()[1].Width != width {
		t.Fatal("manual width lost on refresh/resize")
	}
	m.left = m.maxHorizontal()
	m, _ = click(t, m, "fit-columns", "")
	n, _ = m.Update(tea.WindowSizeMsg{Width: 160, Height: 30})
	m = n.(model)
	if m.left != 0 || m.maxHorizontal() != 0 {
		t.Fatal("automatic mode did not follow terminal resize")
	}
}
func TestLastColumnAndMinimumWidth(t *testing.T) {
	m := testModel(t)
	r := resizeRegion(t, m, "6")
	m = mouseResize(m, r, 0, tea.MouseActionPress)
	m = mouseResize(m, r, 9, tea.MouseActionRelease)
	if m.maxHorizontal() != 9 {
		t.Fatal("last column cannot be expanded")
	}
	r = resizeRegion(t, m, "0")
	m = mouseResize(m, r, 0, tea.MouseActionPress)
	m = mouseResize(m, r, -1000, tea.MouseActionRelease)
	if m.tableColumns()[0].Width != 4 {
		t.Fatal("minimum width not enforced")
	}
}
