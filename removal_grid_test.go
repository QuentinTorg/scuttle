package main

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

// Reassemble wrapped values in their original columns when checking evidence.
func reviewGridText(g reviewGrid) string {
	var out strings.Builder
	for i := range g.widths {
		for _, row := range g.lines {
			out.WriteString(row.cells[i])
		}
		out.WriteByte('\n')
	}
	return out.String()
}

func TestRemovalScopeAndExactEvidence(t *testing.T) {
	m := testModel(t)
	m.width, m.height = 70, 22
	var alias Row
	for _, r := range m.rows {
		if len(r.Image.Tags) > 1 {
			alias = r
			break
		}
	}
	m.selected[alias.Key] = true
	m, _ = click(t, m, "review", "")
	summary := m.removalPage()
	if got := reviewGridText(summary.grid); !strings.Contains(got, "1 of 2 tags") || strings.Contains(got, alias.Image.ID) {
		t.Fatalf("incorrect default review: %s", got)
	}
	if summary.summary != "1 image  ·  1 reference" {
		t.Fatal(summary.summary)
	}
	m, _ = click(t, m, "review-tab", "exact")
	p := m.removalPage()
	got := reviewGridText(p.grid)
	if !strings.Contains(got, alias.Image.ID) || !strings.Contains(got, alias.Ref) {
		t.Fatal("wrapped evidence lost")
	}
	for _, ref := range alias.Image.Tags {
		if ref != alias.Ref && strings.Contains(got, ref) {
			t.Fatal("unselected alias leaked into review")
		}
	}
	m, _ = click(t, m, "backdrop", "")
	if m.panel != "" || !m.selected[alias.Key] {
		t.Fatal("dismiss changed selection")
	}
	m, _ = click(t, m, "review", "")
	if m.reviewTab != "" {
		t.Fatal("reopened review inherited stale tab")
	}
}

func TestReviewScrollPinsHostWarningsAndActions(t *testing.T) {
	for _, dims := range [][2]int{{70, 22}, {112, 30}, {180, 56}} {
		m := testModel(t)
		m.width, m.height = dims[0], dims[1]
		m.snapshot.Context = "host: ssh://" + strings.Repeat("remote-host", 16)
		m.snapshot.BuildWarning = strings.Repeat("long build warning ", 12)
		for _, r := range m.rows {
			if !m.blocked(r) {
				m.selected[r.Key] = true
			}
		}
		m, _ = click(t, m, "review", "")
		m, _ = click(t, m, "review-tab", "exact")
		p := m.removalPage()
		if p.bodyHeight < 1 || p.width < m.width*85/100 || p.height < m.height*75/100 {
			t.Fatalf("poor use of viewport: %dx%d", p.width, p.height)
		}
		got := reviewGridText(p.grid)
		if !strings.Contains(got, m.snapshot.Context) || !strings.Contains(got, m.snapshot.BuildWarning) {
			t.Fatal("full target or diagnostic missing")
		}
		for _, r := range p.grid.lines {
			for n, cell := range r.cells {
				if lipgloss.Width(cell) > p.grid.widths[n] {
					t.Fatal("grid overflow")
				}
			}
		}
		m.scrollPanel(10000)
		m.scrollPanel(10000)
		end := m.panelOffset
		m.scrollPanel(-1)
		if end > 0 && m.panelOffset != end-1 {
			t.Fatal("scroll overshot the bottom")
		}
		c, _ := m.removalContent()
		text := strings.Join(c.lines, "\n")
		if !strings.Contains(text, shortID(m.snapshot.Daemon)) || !strings.Contains(text, "Build status unknown") || !strings.Contains(text, "Confirm removal") || len(c.lines) != p.height {
			t.Fatal("scroll displaced fixed chrome")
		}
	}
}

func TestResultsKeepReviewedSnapshotAndDockerMessages(t *testing.T) {
	m := testModel(t)
	m.width = 160
	for _, r := range m.rows[:5] {
		m.selected[r.Key] = true
	}
	m.lastRemovals, m.lastSnapshot = m.reviewRemovals(), m.snapshot
	m.snapshot.Images = nil
	m.panel = "results"
	m.results = []Result{{OK: true, Detail: "Untagged: example:old"}, {Detail: "Skipped: container reference"}, {Detail: "Docker error"}}
	p := m.removalPage()
	got := reviewGridText(p.grid)
	for _, s := range []string{"Done", "Skipped", "Failed", "Not run", m.lastSnapshot.Images[0].Created.Local().Format("2006")} {
		if !strings.Contains(got, s) {
			t.Fatalf("missing result evidence %q", s)
		}
	}
	m, _ = click(t, m, "review-tab", "output")
	got = reviewGridText(m.removalPage().grid)
	for _, res := range m.results {
		if !strings.Contains(got, res.Detail) {
			t.Fatal("Docker detail lost")
		}
	}
	next, _ := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if next.(model).panel != "" {
		t.Fatal("Enter did not close results")
	}
}

func TestRemovalIsTheOnlyPrimaryActionAndStatusIsInformational(t *testing.T) {
	m := testModel(t)
	rows := m.visible()
	m.toggleRow(0)
	view, regions := m.render()
	removeY, secondaryY := -1, -1
	for _, r := range regions {
		switch r.Action {
		case "review":
			removeY = r.Y
		case "select-visible":
			secondaryY = r.Y
		case "pin", "pin-row":
			t.Fatal("obsolete Keep control remains")
		}
	}
	if removeY < 0 || removeY <= secondaryY {
		t.Fatal("Remove action is not separate from secondary controls")
	}
	if strings.Contains(view, "Keep +") || strings.Contains(view, "KEEP -") || strings.Contains(view, "Unkeep") {
		t.Fatal("obsolete Keep state remains")
	}
	// Clicking status now has the same non-selecting focus behavior as the row.
	x := 6
	for _, col := range m.tableColumns() {
		if col.Field == "Used" {
			break
		}
		x += col.Width + 1
	}
	var y int
	for _, r := range regions {
		if r.Action == "toggle" && r.Value == "0" {
			y = r.Y
			break
		}
	}
	next, _ := m.Update(tea.MouseMsg{X: x + 1, Y: y, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
	m = next.(model)
	if len(m.selected) != 1 || !m.selected[rows[0].Key] || m.panel != "" {
		t.Fatal("status cell changed selection instead of focusing")
	}
	m.openColumnFilter("Used")
	filter, _ := m.render()
	if strings.Contains(filter, "Keep pinned") {
		t.Fatal("obsolete Keep filter remains")
	}
}
