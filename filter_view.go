package main

import (
	"fmt"

	"github.com/charmbracelet/lipgloss"
)

func (m model) filterChips(c *canvas) {
	if len(m.filters) == 0 {
		return
	}
	prefix := " "
	if m.mode == "Selected" {
		prefix += "PAUSED "
	}
	labels, fields := []string{}, []string{}
	total := len(prefix) + 8
	for _, col := range columns {
		if f, ok := m.filters[col.Field]; ok {
			labels = append(labels, f.label())
			fields = append(fields, col.Field)
			total += lipgloss.Width(f.label()) + 5
		}
	}
	if total > m.width-1 {
		for n, field := range fields {
			labels[n] = map[string]string{"Name": "Name", "Tag": "Tag", "Date": "Date", "Age": "Age", "Size": "Size", "Used": "Status", "ID": "ID"}[field]
		}
	}
	// Keep chips on one line so adding predicates never consumes the data table
	// on a small terminal. Full values remain in each column's filter editor.
	for {
		total = len(prefix) + 8
		longest := -1
		for n, label := range labels {
			total += lipgloss.Width(label) + 5
			if longest < 0 || len(label) > len(labels[longest]) {
				longest = n
			}
		}
		if total <= m.width-1 || longest < 0 || len(labels[longest]) <= 1 {
			break
		}
		labels[longest] = cut(labels[longest], len(labels[longest])-1)
	}
	line := prefix
	x := lipgloss.Width(prefix)
	y := len(c.lines)
	for n, label := range labels {
		text := " " + label + " x "
		line += c.button(text, "remove-filter", fields[n], x, y) + " "
		x += lipgloss.Width(text) + 1
	}
	line += c.button(" Clear ", "clear-filters", "", x, y)
	c.add(line)
}
func (m model) renderFilterPanel() (string, []region) {
	return m.renderOverlay(func(local model) (canvas, string) { return local.filterContent(), fgBlue })
}
func (m model) filterContent() canvas {
	inner := m.canvas()
	inner.width = min(82, m.width-4)
	inner.add(" " + paint("FILTER · "+fieldLabel(m.draft.Field), fgBlue, bgBase, true))
	inner.blank()
	ops := [][3]string{}
	for _, op := range filterOperators(m.draft.Field) {
		label := "( ) " + op
		if op == m.draft.Op {
			label = "(*) " + op
		}
		ops = append(ops, [3]string{label, "filter-op", op})
	}
	if m.draft.Field == "Used" {
		inner.add(" Match any selected status")
		statuses := [][3]string{}
		for _, status := range []string{"No containers", "Container referenced", "Build intermediate"} {
			mark := "[ ] "
			for _, s := range m.draft.Status {
				if s == status {
					mark = "[x] "
				}
			}
			statuses = append(statuses, [3]string{mark + status, "filter-status", status})
		}
		inner.buttons(statuses)
	} else {
		inner.buttons(ops)
		hint := ""
		switch m.draft.Field {
		case "Age":
			hint = "Use h, d, w, mo or y. Example: 30d."
		case "Date":
			hint = "YYYY-MM-DD · local dates · range includes both days."
		case "Size":
			hint = "Units: B, KB, MB, GB, TB, KiB, MiB, GiB, TiB."
		}
		if hint != "" {
			inner.add(" " + paint(hint, fgMuted, bgBase, false))
		}
		inputs := 1
		if m.draft.Op == "between" {
			inputs = 2
		}
		for n := 1; n <= inputs; n++ {
			label := "Value"
			if inputs == 2 {
				if n == 1 {
					label = "From"
				} else {
					label = "To"
				}
			}
			inner.add(" " + label + ":")
			value := m.draft.A
			if n == 2 {
				value = m.draft.B
			}
			if m.draft.Focus == n {
				value += " ▏"
			}
			if value == "" {
				value = "Click to enter a value"
			}
			y := len(inner.lines)
			inputWidth := inner.width - 14
			input := " " + pad(ellipsis(value, inputWidth-2), inputWidth-2) + " "
			line := " " + inner.button(input, "filter-input", fmt.Sprint(n), 1, y) + "  "
			line += inner.button(" Erase ", "filter-empty", fmt.Sprint(n), inputWidth+3, y)
			inner.add(line)
		}
	}
	inner.blank()
	if m.draft.Error != "" {
		inner.add(" " + paint(ellipsis(m.draft.Error, inner.width-2), fgRed, bgBase, true))
	}
	buttons := [][3]string{{"Apply", "filter-apply", ""}, {"Cancel", "close", ""}}
	if _, active := m.filters[m.draft.Field]; active {
		buttons = append(buttons, [3]string{"Clear filter", "filter-clear", ""})
	}
	inner.buttons(buttons)
	return inner
}
