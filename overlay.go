package main

import (
	"strings"

	"github.com/charmbracelet/x/ansi"
)

// Compose every modal over the same table renderer. Only modal hitboxes escape
// this function: the visible background must never become an input target.
func (m model) renderOverlay(build func(model) (canvas, string)) (string, []region) {
	local := m
	local.hoverX, local.hoverY = -1, -1
	content, color := build(local)
	left := (m.width - content.width - 2) / 2
	top := (m.height - len(content.lines) - 2) / 2
	if m.hoverX >= left+1 && m.hoverX < left+1+content.width && m.hoverY >= top+1 && m.hoverY < top+1+len(content.lines) {
		// Render controls in popup-local coordinates so hover feedback and click
		// targets agree after centering, including when the terminal is resized.
		local.hoverX, local.hoverY = m.hoverX-left-1, m.hoverY-top-1
		content, color = build(local)
	}

	background := m
	background.panel = ""
	background.hoverX, background.hoverY = -1, -1
	text, _ := background.render()
	lines := strings.Split(text, "\n")
	for n, line := range lines {
		lines[n] = paint(ansi.Strip(line), fgDim, bgBase, false)
	}
	frame := m.canvas()
	frame.width = content.width + 2
	frame.add(paint("╭"+strings.Repeat("─", content.width)+"╮", color, bgBase, false))
	for _, line := range content.lines {
		frame.add(paint("│", color, bgBase, false) + line + paint("│", color, bgBase, false))
	}
	frame.add(paint("╰"+strings.Repeat("─", content.width)+"╯", color, bgBase, false))
	for n, line := range frame.lines {
		y := top + n
		// ANSI-aware clipping preserves terminal-cell alignment at the popup edges,
		// including when a background image name contains a wide Unicode character.
		before := fitStyled(ansi.Cut(lines[y], 0, left), left)
		right := left + frame.width
		after := fitStyled(ansi.Cut(lines[y], right, m.width), m.width-right)
		lines[y] = before + line + after
	}
	// A backdrop click is Cancel, while the entire popup (including blank
	// padding and borders) absorbs clicks. Specific controls take precedence.
	regions := make([]region, 0, m.height+len(frame.lines)+len(content.regions))
	for y := 0; y < m.height; y++ {
		regions = append(regions, region{0, y, m.width, "backdrop", ""})
	}
	for y := top; y < top+len(frame.lines); y++ {
		regions = append(regions, region{left, y, frame.width, "modal", ""})
	}
	for _, r := range content.regions {
		r.X += left + 1
		r.Y += top + 1
		regions = append(regions, r)
	}
	output := m.canvas()
	for _, line := range lines {
		output.add(line)
	}
	return strings.Join(output.lines, "\n"), regions
}
