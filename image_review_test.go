package main

import (
	"context"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

type recordingRemovalBackend struct {
	*demoBackend
	removals []Removal
	evidence Snapshot
}

func (b *recordingRemovalBackend) Remove(ctx context.Context, s Snapshot, rs []Removal) []Result {
	b.removals = rs
	b.evidence = s
	return b.demoBackend.Remove(ctx, s, rs)
}
func TestDetailsRemovalOnlyTargetsInspectedIDAndKeepsOtherSelections(t *testing.T) {
	m := testModel(t)
	backend := &recordingRemovalBackend{demoBackend: m.backend.(*demoBackend)}
	m.backend = backend
	var target Row
	for _, r := range m.rows {
		if len(r.Image.Tags) == 2 {
			target = r
			break
		}
	}
	other := m.rows[0]
	m.selected[other.Key] = true
	m.selected[target.Key] = true
	for n, r := range m.visible() {
		if r.Key == target.Key {
			m.focus = n
			break
		}
	}
	m.revealFocus()
	n, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'i'}})
	m = n.(model)
	m, _ = click(t, m, "remove-image", "")
	if m.panel != "confirm" || m.imageReview == nil || len(m.selected) != 2 {
		t.Fatal("scoped review mutated selection")
	}
	rs := m.reviewRemovals()
	if len(rs) != 1 || rs[0].ID != target.Image.ID || len(rs[0].Refs) != 2 {
		t.Fatal("review scope includes other images or omits aliases")
	}
	m, _ = click(t, m, "review-tab", "exact")
	review := reviewGridText(m.removalPage().grid)
	if strings.Contains(review, other.Image.ID) || !strings.Contains(review, target.Image.ID) || m.removalPage().title != "Review this image only" {
		t.Fatal("review does not isolate image")
	}
	m, cmd := click(t, m, "confirm", "")
	if cmd == nil {
		t.Fatal("confirmation command missing")
	}
	next, refresh := m.Update(cmd())
	m = next.(model)
	if len(backend.removals) != 1 || backend.removals[0].ID != target.Image.ID {
		t.Fatal("backend received bulk selection")
	}
	next, _ = m.Update(refresh())
	m = next.(model)
	if len(m.selected) != 1 || !m.selected[other.Key] {
		t.Fatal("unrelated selected image lost")
	}
	for _, r := range m.rows {
		if r.Image.ID == target.Image.ID {
			t.Fatal("alias survived simulated image removal")
		}
	}
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = next.(model)
	if m.panel != "" || !m.selected[other.Key] {
		t.Fatal("Enter did not close results while retaining other selections")
	}
}
func TestDetailsReviewDoesNotRequireSelectionAndCancellationKeepsBulkScope(t *testing.T) {
	m := testModel(t)
	rows := m.visible()
	m.focus = 1
	m.panel = "details"
	m, _ = click(t, m, "remove-image", "")
	if len(m.selected) != 0 || len(m.reviewRemovals()) != 1 {
		t.Fatal("single image review requires table selection")
	}
	_, confirm := click(t, m, "confirm", "")
	if confirm == nil {
		t.Fatal("single-image confirmation was blocked by empty table selection")
	}
	m, _ = click(t, m, "backdrop", "")
	if m.panel != "" || m.imageReview != nil {
		t.Fatal("dismiss retained stale scoped target")
	}
	m.selected[rows[0].Key] = true
	m, _ = click(t, m, "review", "")
	if len(m.reviewRemovals()) != 1 || m.reviewRemovals()[0].ID != rows[0].Image.ID {
		t.Fatal("later bulk review inherited scoped target")
	}
}
func TestDetailsReviewRetainsEvidenceAcrossRefreshAndProtection(t *testing.T) {
	m := testModel(t)
	m.focus = 0
	m.panel = "details"
	m, _ = click(t, m, "remove-image", "")
	original := m.imageReview.snapshot
	changed := m.snapshot
	changed.Images = append([]Image(nil), changed.Images...)
	changed.Images[0].Tags = []string{"changed:tag"}
	n, _ := m.Update(loadedMsg{Snapshot: changed})
	m = n.(model)
	if !equalStrings(m.reviewSnapshot().Images[0].Tags, original.Images[0].Tags) {
		t.Fatal("review evidence silently replaced by refresh")
	}
	m, _ = click(t, m, "close", "")
	for _, protection := range []string{"container", "intermediate", "build"} {
		t.Run(protection, func(t *testing.T) {
			m := testModel(t)
			m.focus = 0
			m.panel = "details"
			switch protection {
			case "container":
				m.rows[0].Containers = []Container{{ID: "stopped"}}
			case "intermediate":
				m.showIntermediates = true
				m.rows[0].Image.Kind = kindIntermediate
			case "build":
				m.snapshot.Builds = 1
			}
			m, _ = click(t, m, "remove-image", "")
			if m.panel != "details" || m.imageReview != nil {
				t.Fatal("protected image entered removal review")
			}
		})
	}
}
