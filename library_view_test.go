package main

import (
	"errors"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

func TestCompactLibraryMouseActions(t *testing.T) {
	m := testModel(t)
	// Resizing through a nearly collapsed window must preserve usable controls
	// when the terminal returns, even with an active query and selection.
	m.toggleRow(0)
	m.filter = "example"
	for _, width := range []int{1, 18, 70} {
		next, _ := m.Update(tea.WindowSizeMsg{Width: width, Height: 22})
		m = next.(model)
	}
	m, _ = click(t, m, "clear-filter", "")
	m, _ = click(t, m, "clear-selection", "")
	if m.pageSize() != 13 {
		t.Fatalf("expected 13 rows, got %d", m.pageSize())
	}
	_, rs := m.render()
	for _, r := range rs {
		switch r.Action {
		case "clear-selection", "clear-filter", "left", "right", "refresh", "reset-sort", "column-filter":
			t.Fatalf("unexpected idle control: %s", r.Action)
		}
	}
	m, _ = click(t, m, "menu", "")
	if !strings.Contains(m.View(), "Double-click") {
		t.Fatal("inspection help missing")
	}
	m, cmd := click(t, m, "refresh", "")
	if cmd == nil || !m.busy || m.panel != "" {
		t.Fatal("refresh via menu failed")
	}
	next, _ := m.Update(cmd())
	m = next.(model)
	m, _ = click(t, m, "menu", "")
	m, cmd = click(t, m, "quit", "")
	if cmd == nil {
		t.Fatal("mouse quit unavailable")
	}
}

func TestRefreshFailureAndBuildWarningRemainVisible(t *testing.T) {
	m := testModel(t)
	m.demo = false
	m.snapshot.Context = "host: ssh://build-host"
	m.snapshot.Builds = 1
	m.toggleRow(0)
	next, _ := m.Update(loadedMsg{Err: errors.New("example connection failure")})
	m = next.(model)
	view := m.View()
	for _, state := range []string{"example connection failure", "Build active", "ssh://build-host"} {
		if !strings.Contains(view, state) {
			t.Fatalf("missing state %q", state)
		}
	}
	m, cmd := click(t, m, "review", "")
	if m.panel != "confirm" || cmd != nil || !strings.Contains(m.View(), "Build active") {
		t.Fatal("expected review with build warning")
	}
}

func TestRemovalButtonStaysAnchoredAndReviewsFromItsEntireFace(t *testing.T) {
	for _, width := range []int{70, 112} {
		m := testModel(t)
		m.width, m.height = width, 22
		for _, state := range []string{"empty", "selected", "building", "busy"} {
			m.selected = map[string]bool{}
			m.snapshot.Builds = 0
			m.busy = false
			if state != "empty" {
				m.toggleRow(0)
			}
			if state == "building" {
				m.snapshot.Builds = 1
			}
			if state == "busy" {
				m.busy = true
				m.status = "Refreshing…"
			}
			_, regions := m.render()
			var rows []region
			for _, r := range regions {
				if r.Action == "review" {
					rows = append(rows, r)
				}
			}
			if len(rows) != 3 {
				t.Fatalf("%s: review has %d rows", state, len(rows))
			}
			for i, r := range rows {
				if r.Y != m.height-3+i || r.X+r.W != width-1 || r.W < 22 {
					t.Fatalf("%s: review moved: %+v", state, r)
				}
				for _, x := range []int{r.X, r.X + r.W - 1} {
					next, cmd := m.Update(tea.MouseMsg{X: x, Y: r.Y, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
					if (next.(model).panel == "confirm") != (state == "selected" || state == "building") || cmd != nil {
						t.Fatalf("%s: unexpected action at %d,%d", state, x, r.Y)
					}
				}
			}
		}
	}
}
