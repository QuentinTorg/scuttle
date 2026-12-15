package main

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/lipgloss"
)

func viewName(mode string) string {
	switch mode {
	case "Unused":
		return "No containers"
	case "Selected", "Untagged":
		return mode
	default:
		return "All images"
	}
}

// Keep the normal path in three places: search above the table, selection in
// its checkbox gutter, and review at the bottom. Secondary commands live in
// popups so they stay reachable by mouse without taking rows from the inventory.
func (m model) chrome() (canvas, canvas) {
	top, footer := m.canvas(), m.canvas()
	title := " " + paint(" scuttle ", bgBase, fgBlue, true)
	count := fmt.Sprintf("%d images", len(m.snapshot.Images))
	if m.mode != "All" || m.filter != "" || len(m.filters) > 0 {
		count = fmt.Sprintf("%d rows shown", len(m.visible()))
	}
	title += "  " + paint(count, fgText, bgBase, false)
	target := m.snapshot.Context
	if m.demo {
		target = "Demo · simulated removals"
	} else if target == "" {
		target = "Docker unavailable"
		if m.busy {
			target = "Connecting to Docker…"
		}
	} else {
		target += " · " + shortID(m.snapshot.Daemon)
	}
	target = ellipsis(target, m.width-lipgloss.Width(title)-3)
	top.add(title + strings.Repeat(" ", m.width-lipgloss.Width(title)-lipgloss.Width(target)-1) + paint(target, fgMuted, bgBase, false))

	filters := "Filters"
	if m.mode != "All" {
		filters += " · " + viewName(m.mode)
	}
	if m.showIntermediates {
		filters += " + builds"
	}
	filters = " " + filters + " "
	menu := " Menu "
	menuX := m.width - 1 - len(menu)
	filtersX := menuX - 1 - lipgloss.Width(filters)
	searchWidth := min(48, filtersX-3)
	clear := ""
	if m.filter != "" {
		clear = " Clear "
		searchWidth = min(48, filtersX-4-len(clear))
	}
	value := "Search images…"
	if m.filterEditing || m.filter != "" {
		value = m.filter
		if m.filterEditing {
			value += "▏"
		}
	}
	y := len(top.lines)
	search := " " + pad(ellipsis(value, searchWidth-2), searchWidth-2) + " "
	line := " " + top.button(search, "filter", "", 1, y)
	if clear != "" {
		line += " " + top.button(clear, "clear-filter", "", 2+searchWidth, y)
	}
	line += strings.Repeat(" ", filtersX-lipgloss.Width(line))
	top.add(line + top.button(filters, "filters", "", filtersX, y) + " " + top.button(menu, "menu", "", menuX, y))
	m.filterChips(&top)
	if m.maxHorizontal() > 0 {
		top.buttons([][3]string{{"‹ Columns", "left", ""}, {"Columns ›", "right", ""}, {"Fit columns", "fit-columns", ""}})
	}

	if m.status != "" {
		footer.add(" " + paint(ellipsis(m.status, m.width-2), fgMuted, bgBase, false))
	}
	if m.snapshot.Builds > 0 {
		footer.add(" " + paint("Removal paused during active builds", fgAmber, bgBase, true))
	} else if m.snapshot.BuildWarning != "" {
		footer.add(" " + paint(ellipsis(m.snapshot.BuildWarning, m.width-2), fgAmber, bgBase, false))
	}
	m.removalBar(&footer)
	return top, footer
}

// Anchor the review target to the bottom edge, including during refreshes
// and build warnings. Its border is part of the mouse target on every row.
func (m model) removalBar(c *canvas) {
	const width = 26
	x := c.width - width - 1
	y := len(c.lines)
	selected, hidden, nominal, anchorVisible := m.selectionSummary()
	ready := selected > 0 && !m.busy && m.snapshot.Builds == 0
	edge, fg, bg := fgMuted, fgText, bgHeader
	if ready {
		edge, fg, bg = fgRed, bgBase, fgRed
		if m.hoverY >= m.height-3 && m.hoverX >= x && m.hoverX < x+width {
			edge, bg = fgText, fgText
		}
	}

	title := fmt.Sprintf("Remove selected (%d)", selected)
	if len(title) > width-2 {
		title = "Remove selected"
	}
	middle := strings.Repeat(" ", (width-2-len(title))/2) + title
	outline := strings.Repeat("─", width-2)
	button := [3]string{
		paint("╭"+outline+"╮", edge, bgBase, false),
		paint("│", edge, bgBase, false) + paint(pad(middle, width-2), fg, bg, true) + paint("│", edge, bgBase, false),
		paint("╰"+outline+"╯", edge, bgBase, false),
	}

	// Footer controls are laid out locally and appended after the table.
	// Convert hover to that same coordinate space before painting Clear.
	c.hoverY -= m.height - y - len(button)
	info := "Check a box to select. Double-click a row for details."
	if lipgloss.Width(info) > x-2 {
		info = "Check a box to select an image."
	}
	left := [3]string{"", " " + paint(info, fgMuted, bgBase, false), ""}
	if m.headerField != "" {
		left[0] = " " + paint("h/l column · Enter sort · j/Esc back", fgBlue, bgBase, true)
	}
	if selected > 0 {
		summary := fmt.Sprintf("%d selected", selected)
		if hidden > 0 {
			summary += fmt.Sprintf(" · %d hidden", hidden)
		}
		clear := " Clear "
		summary = ellipsis(summary, x-3-len(clear))
		clearX := 2 + lipgloss.Width(summary)
		left[1] = " " + paint(summary, fgGreen, bgBase, true) + " " + c.button(clear, "clear-selection", "", clearX, y+1)
		note := size(nominal) + " nominal"
		rangeLabel := " Select range "
		if m.choosingRangeEnd {
			note = "Click the last checkbox"
			rangeLabel = " Cancel range "
		}
		left[2] = " " + paint(note, fgMuted, bgBase, false)
		if anchorVisible {
			buttonX := lipgloss.Width(left[2]) + 1
			left[2] += " " + c.button(rangeLabel, "range-end", "", buttonX, y+2)
			hint := "  Shift/Ctrl-click last box"
			if !m.choosingRangeEnd && lipgloss.Width(left[2])+len(hint) < x {
				left[2] += paint(hint, fgMuted, bgBase, false)
			}
		}
	}
	for n, row := range button {
		c.regions = append(c.regions, region{x, y + n, width, "review", ""})
		c.add(fitStyled(left[n], x) + row)
	}
}

func (m model) libraryMenu() (canvas, string) {
	c := m.canvas()
	c.width = min(62, m.width-6)
	if m.panel == "filters" {
		c.add(" " + paint("Filters", fgBlue, bgBase, true))
		c.blank()
		c.line(" Show")
		var views [][3]string
		for _, mode := range []string{"All", "Unused", "Untagged", "Selected"} {
			label := viewName(mode)
			if mode == m.mode {
				label = "• " + label
			}
			views = append(views, [3]string{label, "mode", mode})
		}
		c.buttons(views)
		c.blank()
		c.line(" Filter by column")
		var fields [][3]string
		for _, col := range columns {
			label := col.Field
			if col.Field == "Used" {
				label = "Status"
			}
			if _, active := m.filters[col.Field]; active {
				label += " *"
			}
			fields = append(fields, [3]string{label, "column-filter", col.Field})
		}
		c.buttons(fields)
		c.blank()
		check := "[ ]"
		if m.showIntermediates {
			check = "[x]"
		}
		c.buttons([][3]string{{check + " Show build intermediates", "toggle-intermediates", ""}, {"Close", "close", ""}})
	} else {
		c.add(" " + paint("Menu", fgBlue, bgBase, true))
		c.blank()
		c.buttons([][3]string{{"Refresh images", "refresh", ""}, {"Fit columns", "fit-columns", ""}, {"Reset sort", "reset-sort", ""}})
		c.blank()
		c.line(" Drag checkboxes or Shift/Ctrl-click the last box for a range.")
		c.line(" Double-click a row or press i to inspect an image.")
		c.line(" j/k move · gg/G top/end · Enter toggle · Shift+Enter/V range")
		c.line(" Click a heading to sort. Drag its divider to resize.")
		c.blank()
		c.buttons([][3]string{{"Quit Scuttle", "quit", ""}, {"Close", "close", ""}})
	}
	return c, fgBlue
}
