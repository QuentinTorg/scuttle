package main

// A details-originated review has its own immutable target and evidence. Never
// borrow or temporarily replace table selection to implement single-image rm.
// Retaining the reviewed snapshot also makes concurrent retags fail fresh checks.
type imageReview struct {
	removal  Removal
	snapshot Snapshot
}

func (m model) reviewRemovals() []Removal {
	if m.imageReview != nil {
		return []Removal{m.imageReview.removal}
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
	m.imageReview = &imageReview{removal: Removal{ID: image.ID, Refs: refs}, snapshot: m.snapshot}
	m.reviewTab = ""
	m.panel = "confirm"
	m.panelOffset = 0
}
