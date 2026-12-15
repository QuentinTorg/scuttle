package main

import "slices"

// A details-originated review has its own immutable target and evidence. Never
// borrow or temporarily replace table selection to implement single-image rm.
// Retaining the reviewed snapshot also makes concurrent retags fail fresh checks.
type imageReview struct {
	removals []Removal
	retry    bool
	snapshot Snapshot
}

func (m model) reviewRemovals() []Removal {
	if m.imageReview != nil {
		return m.imageReview.removals
	}
	return m.removals()
}
func (m model) reviewSnapshot() Snapshot {
	if m.imageReview != nil {
		return m.imageReview.snapshot
	}
	return m.snapshot
}
func (m model) canRemoveFocused() bool {
	if m.panel != "details" || m.snapshot.Builds > 0 {
		return false
	}
	row, ok := m.detailsRow()
	return ok && !m.blocked(row)
}
func (m *model) reviewFocusedImage() {
	if !m.canRemoveFocused() {
		m.status = "Removal blocked: this image is protected or a build is active."
		return
	}
	row, _ := m.detailsRow()
	image := row.Image
	refs := append([]string(nil), image.Tags...)
	if len(refs) == 0 {
		refs = []string{image.ID}
	}
	m.imageReview = &imageReview{removals: []Removal{{ID: image.ID, Refs: refs}}, snapshot: m.snapshot}
	m.reviewTab = ""
	m.panel = "confirm"
	m.panelOffset = 0
}

// Keep the review snapshot intact while updating the inventory. A successful
// tag removal can leave other aliases of the same image available.
func remainingImages(images []Image, removed []Removal) []Image {
	// Each reviewed image has one removal group containing its exact references.
	refs := make(map[string][]string, len(removed))
	for _, r := range removed {
		refs[r.ID] = r.Refs
	}
	remaining := make([]Image, 0, len(images))
	for _, image := range images {
		if deleted := refs[image.ID]; len(deleted) > 0 {
			if len(image.Tags) == 0 {
				if slices.Contains(deleted, image.ID) {
					continue
				}
			} else {
				image.Tags = slices.DeleteFunc(slices.Clone(image.Tags), func(tag string) bool {
					return slices.Contains(deleted, tag)
				})
				if len(image.Tags) == 0 {
					continue
				}
			}
		}
		remaining = append(remaining, image)
	}
	return remaining
}

// A retry is a new review of surviving ID/reference pairs only. Never pick up
// a moved tag, a newly added alias, or an unrelated checkbox from the table.
func (m model) retryTargets() []Removal {
	if m.panel != "results" || m.busy || m.status != "" || m.snapshot.Builds > 0 || m.snapshot.Daemon != m.lastSnapshot.Daemon {
		return nil
	}
	eligible := make(map[string]map[string]bool)
	for _, row := range m.rows {
		if m.blocked(row) {
			continue
		}
		if eligible[row.Image.ID] == nil {
			eligible[row.Image.ID] = make(map[string]bool)
		}
		eligible[row.Image.ID][row.Ref] = true
	}
	var targets []Removal
	for i, previous := range m.lastRemovals {
		if i < len(m.results) && m.results[i].OK {
			continue
		}
		target := Removal{ID: previous.ID}
		for _, ref := range previous.Refs {
			if eligible[previous.ID][ref] {
				target.Refs = append(target.Refs, ref)
			}
		}
		if len(target.Refs) > 0 {
			targets = append(targets, target)
		}
	}
	return targets
}
