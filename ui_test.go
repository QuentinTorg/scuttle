package main

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"
)

func TestMain(m *testing.M) {
	// Exercise actual escape-sequence-bearing rendering, not only the no-color
	// fallback used by many CI environments; hitboxes are terminal-cell based.
	lipgloss.SetColorProfile(termenv.ANSI256)
	os.Exit(m.Run())
}

func TestExplicitColorModes(t *testing.T) {
	old := lipgloss.ColorProfile()
	defer lipgloss.SetColorProfile(old)
	t.Setenv("NO_COLOR", "1")
	if err := configureColor("always"); err != nil {
		t.Fatal(err)
	}
	if lipgloss.ColorProfile() == termenv.Ascii {
		t.Fatal("explicit color theme was disabled by NO_COLOR")
	}
	if err := configureColor("never"); err != nil {
		t.Fatal(err)
	}
	if lipgloss.ColorProfile() != termenv.Ascii {
		t.Fatal("monochrome mode did not disable colors")
	}
	if err := configureColor("basic"); err != nil || lipgloss.ColorProfile() != termenv.ANSI {
		t.Fatal("basic mode must use the 16-color palette")
	}
	if configureColor("unexpected") == nil {
		t.Fatal("invalid mode accepted")
	}
}

func testModel(t *testing.T) model {
	t.Helper()
	b := newDemo()
	s, err := b.Load(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	m := newModel(b, true)
	n, _ := m.Update(loadedMsg{s, nil})
	return n.(model)
}
func click(t *testing.T, m model, action, value string) (model, tea.Cmd) {
	t.Helper()
	_, regions := m.render()
	for _, r := range regions {
		if r.Action == action && r.Value == value {
			n, cmd := m.Update(tea.MouseMsg{X: r.X + r.W/2, Y: r.Y, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
			return n.(model), cmd
		}
	}
	t.Fatalf("missing clickable control %s %q", action, value)
	return m, nil
}
func TestMouseStableSortPersistsAcrossRefresh(t *testing.T) {
	m := testModel(t)
	m, _ = click(t, m, "sort", "Date")
	m, _ = click(t, m, "sort", "Date")
	before := map[string][]string{}
	for _, r := range m.rows {
		before[r.Repo] = append(before[r.Repo], r.Key)
	}
	m, _ = click(t, m, "sort", "Name")
	after := map[string][]string{}
	for _, r := range m.rows {
		after[r.Repo] = append(after[r.Repo], r.Key)
	}
	for name, keys := range before {
		if strings.Join(keys, ",") != strings.Join(after[name], ",") {
			t.Fatalf("date order lost within %s", name)
		}
	}
	s := m.snapshot
	for a, b := 0, len(s.Images)-1; a < b; a, b = a+1, b-1 {
		s.Images[a], s.Images[b] = s.Images[b], s.Images[a]
	}
	n, _ := m.Update(loadedMsg{s, nil})
	m = n.(model)
	for name, keys := range after {
		var got []string
		for _, r := range m.rows {
			if r.Repo == name {
				got = append(got, r.Key)
			}
		}
		if strings.Join(keys, ",") != strings.Join(got, ",") {
			t.Fatalf("refresh changed sort order within %s", name)
		}
	}
}
func TestSelectionHiddenByFilterIncludedInReview(t *testing.T) {
	m := testModel(t)
	var chosen Row
	for index, r := range m.visible() {
		if !m.blocked(r) {
			m.focus = index
			chosen = r
			m.toggleRow(index)
			break
		}
	}
	m.filter = "no-such-image"
	m.clamp()
	if len(m.visible()) != 0 || !m.selected[chosen.Key] {
		t.Fatal("filter lost selection")
	}
	if len(m.removals()) != 1 {
		t.Fatal("hidden selection absent from removal review")
	}
	view, _ := m.render()
	if !strings.Contains(view, "1 hidden") {
		t.Fatal("hidden selection count missing")
	}
	m, _ = click(t, m, "filters", "")
	m, _ = click(t, m, "mode", "Selected")
	if len(m.visible()) != 1 || m.filter != "" {
		t.Fatal("Show selected did not reveal the hidden selection")
	}
	m, _ = click(t, m, "review", "")
	if m.panel != "confirm" {
		t.Fatal("review failed")
	}
	m, _ = click(t, m, "review-tab", "exact")
	if !strings.Contains(reviewGridText(m.removalPage().grid), chosen.Ref) {
		t.Fatal("review omitted hidden selected reference")
	}
}
func TestMouseCanCompleteDemoRemoval(t *testing.T) {
	m := testModel(t)
	var index int
	for i, r := range m.visible() {
		if !m.blocked(r) {
			index = i
			break
		}
	}
	m.focus = index
	m.revealFocus()
	m, _ = click(t, m, "toggle", fmt.Sprint(index))
	if len(m.selected) != 1 {
		t.Fatal("checkbox click did not select")
	}
	m, _ = click(t, m, "review", "")
	m, cmd := click(t, m, "confirm", "")
	if cmd == nil {
		t.Fatal("confirmation did not issue removal command")
	}
	n, refresh := m.Update(cmd())
	m = n.(model)
	if m.panel != "results" || len(m.results) != 1 || !m.results[0].OK {
		t.Fatal("simulated removal result missing")
	}
	n, _ = m.Update(refresh())
	m = n.(model)
	if len(m.selected) != 0 {
		t.Fatal("removed row stayed selected after refresh")
	}
}
func TestContainerReferencesBlockSelection(t *testing.T) {
	m := testModel(t)
	for index, r := range m.visible() {
		if len(r.Containers) > 0 {
			m.toggleRow(index)
			if m.selected[r.Key] {
				t.Fatal("container-backed image selectable")
			}
		}
	}
}

func TestMouseLayoutFitsTerminal(t *testing.T) {
	for _, width := range []int{55, 60, 70, 72, 80, 100, 120, 180} {
		for _, height := range []int{16, 22, 24, 40} {
			t.Run(fmt.Sprintf("%dx%d", width, height), func(t *testing.T) {
				m := testModel(t)
				m.width = width
				m.height = height
				for _, panel := range []string{"", "details", "confirm", "results", "menu", "filters"} {
					m.panel = panel
					m.panelOffset = 999
					view, regions := m.render()
					lines := strings.Split(view, "\n")
					if len(lines) > height {
						t.Errorf("%q panel has %d lines for %d rows", panel, len(lines), height)
					}
					for _, line := range lines {
						if lipgloss.Width(line) > width {
							t.Errorf("%q panel line exceeds width: %d > %d", panel, lipgloss.Width(line), width)
						}
					}
					for _, r := range regions {
						if r.X < 0 || r.Y < 0 || r.X+r.W > width || r.Y >= height {
							t.Errorf("%q invalid hitbox %+v", panel, r)
						}
					}
				}
			})
		}
	}
}
func TestAgeAndRepeatedSortDirection(t *testing.T) {
	now := time.Now()
	if age(now.Add(-48*time.Hour), now) != "2.0d" {
		t.Fatal("incorrect age")
	}
	m := testModel(t)
	m.sortBy("Name")
	m.sortBy("Name")
	if !m.sorts[0].Desc {
		t.Fatal("header did not toggle descending")
	}
	m.sortBy("Size")
	m.sortBy("Name")
	if m.sorts[0].Desc {
		t.Fatal("new primary sort should start ascending")
	}
}

func TestMouseScrollbarAndLongFilter(t *testing.T) {
	m := testModel(t)
	_, regions := m.render()
	last := ""
	for _, r := range regions {
		if r.Action == "scroll-to" {
			last = r.Value
		}
	}
	if last == "" {
		t.Fatal("scrollbar missing")
	}
	m, _ = click(t, m, "scroll-to", last)
	if m.top == 0 {
		t.Fatal("scrollbar did not scroll")
	}
	m, _ = click(t, m, "filter", "")
	n, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(strings.Repeat("very-long-filter-", 30))})
	m = n.(model)
	for _, width := range []int{55, 80, 120} {
		m.width = width
		view, regions := m.render()
		if len(strings.Split(view, "\n")) > m.height {
			t.Fatal("long filter overflows viewport")
		}
		for _, line := range strings.Split(view, "\n") {
			if lipgloss.Width(line) > width {
				t.Fatal("long filter overflows width")
			}
		}
		for _, r := range regions {
			if r.X+r.W > width {
				t.Fatal("long filter moves hitbox offscreen")
			}
		}
	}
}

func TestRetagRefreshDoesNotSelectNewContent(t *testing.T) {
	m := testModel(t)
	var key string
	for index, r := range m.visible() {
		if !m.blocked(r) {
			m.toggleRow(index)
			key = r.Key
			break
		}
	}
	s := m.snapshot
	s.Images = append([]Image{}, s.Images...)
	for i := range s.Images {
		if strings.HasPrefix(key, s.Images[i].ID+"|") {
			s.Images[i].ID = "sha256:new-content-after-retag"
		}
	}
	n, _ := m.Update(loadedMsg{s, nil})
	m = n.(model)
	if len(m.selected) != 0 {
		t.Fatal("selection survived a tag moving to new image contents")
	}
}

func TestMouseClickOutsideFilterBlursIt(t *testing.T) {
	m := testModel(t)
	m, _ = click(t, m, "filter", "")
	if !m.filterEditing {
		t.Fatal("filter did not focus")
	}
	m, _ = click(t, m, "sort", "Date")
	if m.filterEditing {
		t.Fatal("clicking a header left keyboard input trapped in filter")
	}
}

func TestDaemonIdentityScopesSelection(t *testing.T) {
	m := testModel(t)
	key := m.visible()[0].Key
	m.selected[key] = true
	s := m.snapshot
	s.Context = "another-name-for-same-daemon"
	next, _ := m.Update(loadedMsg{Snapshot: s})
	m = next.(model)
	if !m.selected[key] {
		t.Fatal("context rename discarded selection on same daemon")
	}
	s.Daemon = "different-daemon"
	next, _ = m.Update(loadedMsg{Snapshot: s})
	m = next.(model)
	if len(m.selected) != 0 {
		t.Fatal("selection leaked across Docker daemons")
	}
}

func TestAgeAndCreatedShareChronology(t *testing.T) {
	m := testModel(t)
	m.width = 70
	if view, _ := m.render(); !strings.Contains(view, "AGE ↑") {
		t.Fatal("default age direction hidden on a narrow terminal")
	}
	check := func(field string, oldestFirst bool) {
		t.Helper()
		if m.sorts[0].Field != field {
			t.Fatalf("expected %s as primary sort, got %v", field, m.sorts)
		}
		for _, key := range m.sorts[1:] {
			if isTimeSort(key.Field) {
				t.Fatalf("duplicate time sort: %v", m.sorts)
			}
		}
		for i := 1; i < len(m.rows); i++ {
			order := m.rows[i-1].Image.Created.Compare(m.rows[i].Image.Created)
			if oldestFirst && order > 0 || !oldestFirst && order < 0 {
				t.Fatalf("rows %d and %d out of order with %v", i-1, i, m.sorts)
			}
		}
	}
	check("Age", false)
	m, _ = click(t, m, "sort", "Date")
	check("Date", false)
	m, _ = click(t, m, "sort", "Date")
	check("Date", true)
	m, _ = click(t, m, "sort", "Age")
	check("Age", true)
	m, _ = click(t, m, "sort", "Age")
	check("Age", false)
	m, _ = click(t, m, "sort", "Name")
	m, _ = click(t, m, "menu", "")
	m, _ = click(t, m, "reset-sort", "")
	check("Age", false)
}
