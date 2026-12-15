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

func TestResultsUpdateTableBeforeRefreshCompletes(t *testing.T) {
	m := testModel(t)
	var alias, untagged, failed Row
	for _, row := range m.rows {
		if m.blocked(row) {
			continue
		}
		switch len(row.Image.Tags) {
		case 0:
			untagged = row
		case 1:
			failed = row
		case 2:
			alias = row
		}
	}
	msg := removedMsg{Snapshot: m.snapshot}
	for _, row := range []Row{alias, untagged, failed} {
		m.selected[row.Key] = true
		msg.Removals = append(msg.Removals, Removal{ID: row.Image.ID, Refs: []string{row.Ref}})
		msg.Results = append(msg.Results, Result{OK: row.Key != failed.Key})
	}
	m.anchorKey = alias.Key
	next, refresh := m.Update(msg)
	m = next.(model)
	if refresh == nil || !m.busy || !strings.Contains(m.View(), "Refreshing image list") {
		t.Fatal("missing background refresh or progress indication")
	}
	if len(imageMap(m.lastSnapshot.Images)[alias.Image.ID].Tags) != 2 {
		t.Fatal("results lost the original alias evidence")
	}
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = next.(model)
	if m.panel != "" || !m.busy || m.anchorKey != "" || len(m.selected) != 1 || !m.selected[failed.Key] {
		t.Fatal("closing results during refresh lost the failed selection or retained a successful one")
	}
	images := imageMap(m.snapshot.Images)
	if _, found := images[untagged.Image.ID]; found {
		t.Fatal("successfully removed untagged image is still visible")
	}
	if tags := images[alias.Image.ID].Tags; len(tags) != 1 || tags[0] == alias.Ref {
		t.Fatal("wrong remaining tags after removing one alias")
	}
	for _, row := range m.rows {
		if row.Key == alias.Key || row.Key == untagged.Key {
			t.Fatal("removed reference stayed in the table")
		}
	}
	// Simulate another client restoring references while the read was pending.
	next, _ = m.Update(refresh())
	m = next.(model)
	if m.busy || len(m.rows) != len(rowsFor(msg.Snapshot)) || len(m.selected) != 1 || !m.selected[failed.Key] {
		t.Fatal("fresh inventory did not reconcile with the table after closing results")
	}
}

type partialBackend struct {
	*demoBackend
	calls []context.Context
}

func (b *partialBackend) Remove(ctx context.Context, s Snapshot, rs []Removal) []Result {
	b.calls = append(b.calls, ctx)
	if len(b.calls) == 1 {
		return []Result{{Detail: "Docker conflict"}}
	}
	return b.demoBackend.Remove(ctx, s, rs)
}

func TestBatchProgressAndScopedRetry(t *testing.T) {
	m := testModel(t)
	b := &partialBackend{demoBackend: m.backend.(*demoBackend)}
	m.backend = b
	m.toggleRow(0)
	m.toggleRow(1)
	targets := m.removals()
	m, _ = click(t, m, "review", "")
	m, cmd := click(t, m, "confirm", "")
	next, second := m.Update(cmd())
	m = next.(model)
	if second == nil || len(b.calls) != 1 || !strings.Contains(m.View(), "Removing 2 of 2") {
		t.Fatal("batch did not report progress after first failure")
	}
	next, refresh := m.Update(second())
	m = next.(model)
	if len(b.calls) != 2 || b.calls[0] == b.calls[1] || !m.results[1].OK || len(m.retryTargets()) != 0 {
		t.Fatal("second removal did not run separately, or retry enabled before refresh")
	}
	for _, ctx := range b.calls {
		if _, ok := ctx.Deadline(); !ok {
			t.Fatal("missing per-image deadline")
		}
	}
	next, _ = m.Update(refresh())
	m = next.(model)
	m.selected[m.rows[len(m.rows)-1].Key] = true
	m, cmd = click(t, m, "retry", "")
	retry := m.reviewRemovals()
	if cmd != nil || m.panel != "confirm" || len(retry) != 1 || retry[0].ID != targets[0].ID || len(retry[0].Refs) != 1 || retry[0].Refs[0] != targets[0].Refs[0] {
		t.Fatalf("incorrect retry review: %+v", retry)
	}
	m, cmd = click(t, m, "confirm", "")
	next, _ = m.Update(cmd())
	if len(b.calls) != 3 || !next.(model).results[0].OK {
		t.Fatal("retry failed")
	}
}
