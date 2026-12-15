package main

type columnResize struct {
	index, startX, startWidth int
}

// Auto layout budgets every column before giving spare space to names/tags.
// Manual resizing freezes that layout so widening one column does not silently
// shrink another or move the handle away from the pointer.
func (m model) tableColumns() []column {
	cols := append([]column(nil), columns...)
	if len(m.columnWidths) == len(cols) {
		for n := range cols {
			cols[n].Width = m.columnWidths[n]
		}
		return cols
	}
	minimum := []int{10, 8, 11, 6, 7, 6, 6}
	budget := max(0, m.width-8-(len(cols)-1))
	used := 0
	for n := range cols {
		cols[n].Width = minimum[n]
		used += minimum[n]
	}
	for used < budget {
		grew := false
		for n := range cols {
			if used >= budget {
				break
			}
			if cols[n].Width < columns[n].Width {
				cols[n].Width++
				used++
				grew = true
			}
		}
		if !grew {
			break
		}
	}
	// Wide terminals spend remaining space on the fields with long references.
	for used < budget {
		n := 0
		if (budget-used)%2 == 0 {
			n = 1
		}
		cols[n].Width++
		used++
	}
	return cols
}

func (m *model) beginResize(index, x int) {
	m.finishDrag()
	cols := m.tableColumns()
	if index < 0 || index >= len(cols) || m.busy || m.panel != "" {
		return
	}
	m.columnWidths = make([]int, len(cols))
	for n, col := range cols {
		m.columnWidths[n] = col.Width
	}
	m.resize = &columnResize{index: index, startX: x, startWidth: cols[index].Width}
	m.filterEditing = false
	m.status = ""
}
func (m *model) moveResize(x int) {
	if m.resize == nil {
		return
	}
	m.columnWidths = append([]int(nil), m.columnWidths...)
	m.columnWidths[m.resize.index] = max(4, min(4096, m.resize.startWidth+x-m.resize.startX))
	m.left = min(m.left, m.maxHorizontal())
}
func (m model) resizeMarker(index, x, y int) string {
	fg, marker := fgDim, "┆"
	if m.resize != nil && m.resize.index == index || m.hoverX == x && m.hoverY == y {
		fg, marker = fgGreen, "↔"
	}
	return paint(marker, fg, bgHeader, true)
}

func columnWidth(cols []column) int {
	total := len(cols) - 1
	for _, col := range cols {
		total += col.Width
	}
	return total
}

// Keep the focused heading in view even after a column is widened past the viewport.
func (m *model) moveHeader(step int) {
	cols := m.tableColumns()
	index := 0
	for i, col := range cols {
		if col.Field == m.headerField {
			index = i
			break
		}
	}
	index = max(0, min(index+step, len(cols)-1))
	m.headerField = cols[index].Field
	start := 0
	for _, col := range cols[:index] {
		start += col.Width + 1
	}
	width := max(1, m.width-8)
	end := start + min(cols[index].Width, width)
	m.left = min(start, max(m.left, end-width))
}
