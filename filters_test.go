package main

import (
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

func mustFilter(t *testing.T, field, op, a, b string) columnFilter {
	t.Helper()
	f, err := compileFilter(filterDraft{columnFilter: columnFilter{Field: field, Op: op, A: a, B: b}})
	if err != nil {
		t.Fatal(err)
	}
	return f
}
func TestFilterPredicatesAndValidation(t *testing.T) {
	now := time.Date(2026, 11, 10, 12, 0, 0, 0, time.Local)
	r := Row{Repo: "example/runtime", Tag: "Main-CI", Image: Image{ID: "sha256:123", Created: now.Add(-45 * 24 * time.Hour), Size: 2e9}}
	for _, c := range []struct {
		field, op, a, b string
		want            bool
	}{
		{"Name", "starts with", "EXAMPLE", "", true}, {"Name", "equals", "example", "", false},
		{"Tag", "ends with", "ci", "", true}, {"ID", "contains", "256", "", true},
		{"Age", "older than", "30d", "", true}, {"Age", "newer than", "2w", "", false},
		{"Age", "between", "1mo", "2mo", true}, {"Size", "between", "1GB", "3GB", true},
		{"Date", "between", "2026-09-01", "2026-10-01", true},
	} {
		f := mustFilter(t, c.field, c.op, c.a, c.b)
		if f.matches(r, now) != c.want {
			t.Fatalf("predicate failed: %+v", c)
		}
	}
	for _, c := range []struct{ field, op, a, b string }{
		{"Age", "older than", "30", ""}, {"Age", "between", "2w", "1d"},
		{"Size", "greater than", "NaN", ""}, {"Date", "before", "2026-99-01", ""},
		{"Date", "between", "2026-11-10", "2026-11-01"}, {"Name", "contains", "", ""},
	} {
		if _, err := compileFilter(filterDraft{columnFilter: columnFilter{Field: c.field, Op: c.op, A: c.a, B: c.b}}); err == nil {
			t.Fatalf("accepted invalid filter: %+v", c)
		}
	}
}
func TestDateBoundariesIncludeWholeLocalDays(t *testing.T) {
	f := mustFilter(t, "Date", "between", "2026-11-01", "2026-11-02")
	for _, s := range []string{"2026-11-01T00:00:00", "2026-11-02T23:59:59"} {
		date, _ := time.ParseInLocation("2006-01-02T15:04:05", s, time.Local)
		if !f.matches(Row{Image: Image{Created: date}}, time.Now()) {
			t.Fatal("date range excluded endpoint day")
		}
	}
	if f.matches(Row{Image: Image{Created: f.End}}, time.Now()) {
		t.Fatal("date range included following day")
	}
}
func TestStatusUsesORAndColumnsUseAND(t *testing.T) {
	m := testModel(t)
	m.setColumnFilter(mustFilter(t, "Name", "starts with", "example/dev", ""))
	m.setColumnFilter(mustFilter(t, "Age", "older than", "10d", ""))
	for _, r := range m.visible() {
		if r.Repo != "example/dev" || time.Since(r.Image.Created) < 10*24*time.Hour {
			t.Fatal("column predicates did not combine")
		}
	}
	f := columnFilter{Field: "Used", Status: []string{"Build intermediate", "Container referenced"}}
	row := m.rows[0]
	if f.matches(row, time.Now()) {
		t.Fatal("status filter accepted an unreferenced final image")
	}
	row.Image.Kind = kindIntermediate
	if !f.matches(row, time.Now()) {
		t.Fatal("status OR excluded intermediate")
	}
	row.Image.Kind = kindTagged
	row.Containers = []Container{{ID: "container"}}
	if !f.matches(row, time.Now()) {
		t.Fatal("status OR excluded container")
	}

}
func TestFilterDraftApplyCancelAndHiddenSelection(t *testing.T) {
	m := testModel(t)
	key := m.visible()[0].Key
	m.selected[key] = true
	m, _ = click(t, m, "filters", "")
	m, _ = click(t, m, "column-filter", "Name")
	m, _ = click(t, m, "filter-op", "starts with")
	next, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("absent/")})
	m = next.(model)
	if len(m.visible()) == 0 {
		t.Fatal("draft applied before Apply")
	}
	m, _ = click(t, m, "filter-apply", "")
	if len(m.visible()) != 0 || !m.selected[key] {
		t.Fatal("filter lost selection or failed")
	}
	m, _ = click(t, m, "filters", "")
	m, _ = click(t, m, "mode", "Selected")
	if len(m.visible()) != 1 || len(m.filters) != 1 {
		t.Fatal("Selected did not expose hidden selection while retaining query")
	}
	view, _ := m.render()
	if !strings.Contains(view, "PAUSED") {
		t.Fatal("paused filters not indicated")
	}
	m, _ = click(t, m, "filters", "")
	m, _ = click(t, m, "mode", "All")
	m, _ = click(t, m, "filters", "")
	m, _ = click(t, m, "column-filter", "Name")
	m, _ = click(t, m, "filter-empty", "1")
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("example")})
	m = next.(model)
	m, _ = click(t, m, "close", "")
	if len(m.visible()) != 0 {
		t.Fatal("cancel changed applied filter")
	}
	m, _ = click(t, m, "remove-filter", "Name")
	if len(m.visible()) == 0 || !m.selected[key] {
		t.Fatal("clear did not restore rows")
	}
}
func TestFilterPopupValidationAndHeaderTargets(t *testing.T) {
	m := testModel(t)
	sort := append([]sortKey(nil), m.sorts...)
	m, _ = click(t, m, "filters", "")
	m, _ = click(t, m, "column-filter", "Age")
	m, _ = click(t, m, "filter-op", "between")
	m, _ = click(t, m, "filter-apply", "")
	if m.panel != "filter" || m.draft.Error == "" {
		t.Fatal("invalid draft closed popup")
	}
	if len(m.selected) != 0 || m.sorts[0] != sort[0] {
		t.Fatal("filter button sorted or selected")
	}
	m, _ = click(t, m, "filter-input", "2")
	next, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("2w")})
	m = next.(model)
	if m.draft.B != "2w" {
		t.Fatal("second input not focused")
	}
}
func TestFiltersAndModalsStayWithinViewport(t *testing.T) {
	for _, width := range []int{70, 80, 100, 120, 180} {
		for _, height := range []int{22, 30, 40} {
			m := testModel(t)
			m.width = width
			m.height = height
			for _, field := range []string{"Name", "Tag", "ID"} {
				m.setColumnFilter(mustFilter(t, field, "contains", strings.Repeat("long text ", 20), ""))
			}
			for _, field := range []string{"Age", "Size"} {
				a, b := "1GB", "2GB"
				if field == "Age" {
					a, b = "1d", "2w"
				}
				m.setColumnFilter(mustFilter(t, field, "between", a, b))
			}
			m.setColumnFilter(mustFilter(t, "Date", "between", "2026-01-01", "2026-12-31"))
			m.setColumnFilter(columnFilter{Field: "Used", Status: []string{"No containers"}})
			for _, mode := range []string{"All", "Selected"} {
				m.mode = mode
				view, rs := m.render()
				if len(strings.Split(view, "\n")) != height {
					t.Fatalf("height overflow %dx%d %s", width, height, mode)
				}
				for _, r := range rs {
					if r.X < 0 || r.X+r.W > width || r.Y >= height {
						t.Fatalf("hitbox overflow: %+v %dx%d", r, width, height)
					}
				}
				assertOpaque(t, view, width, height)
			}
			for _, col := range columns {
				m.openColumnFilter(col.Field)
				m.draft.Op = "between"
				view, rs := m.render()
				if len(strings.Split(view, "\n")) != height {
					t.Fatalf("modal height overflow %s %dx%d", col.Field, width, height)
				}
				for _, line := range strings.Split(view, "\n") {
					if lipgloss.Width(line) != width {
						t.Fatal("modal width overflow")
					}
				}
				for _, r := range rs {
					if r.X < 0 || r.X+r.W > width || r.Y >= height {
						t.Fatalf("modal hitbox overflow: %+v", r)
					}
				}
				assertOpaque(t, view, width, height)
			}
		}
	}
}
