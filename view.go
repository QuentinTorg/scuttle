package main

import (
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"
)

// A restrained, explicit palette keeps state legible across terminal themes.
// Backgrounds cover the entire viewport, rather than relying on the user's
// default terminal color for borders, controls, or selection contrast.
const (
	bgBase          = "#0f1724"
	bgPanel         = "#172235"
	bgAlternate     = "#141f30"
	bgHeader        = "#24334b"
	bgFocus         = "#253f5c"
	bgSelected      = "#153c39"
	bgSelectedFocus = "#20534c"
	fgText          = "#dce5f3"
	fgMuted         = "#91a2b9"
	fgDim           = "#647a95"
	fgBorder        = "#3a506c"
	fgBlue          = "#78c7ff"
	fgGreen         = "#72dfbd"
	fgAmber         = "#f1c27b"
	fgRed           = "#ff8b9c"
)

// Choose indexed colors explicitly. Rounding the two halves of a button
// independently can map coral and navy to the same almost-black color.
var indexedTheme = map[string]struct{ ansi256, ansi string }{
	bgBase: {"233", "0"}, bgPanel: {"234", "0"}, bgAlternate: {"233", "0"},
	bgHeader: {"236", "4"}, bgFocus: {"24", "4"},
	bgSelected: {"23", "0"}, bgSelectedFocus: {"23", "4"},
	fgText: {"255", "15"}, fgMuted: {"252", "7"}, fgDim: {"250", "7"},
	fgBorder: {"245", "7"}, fgBlue: {"117", "14"}, fgGreen: {"121", "10"},
	fgAmber: {"222", "11"}, fgRed: {"210", "9"},
}

func themeColor(color string, profile termenv.Profile) string {
	switch profile {
	case termenv.ANSI256:
		return indexedTheme[color].ansi256
	case termenv.ANSI:
		return indexedTheme[color].ansi
	default:
		return color
	}
}

func paint(text, fg, bg string, bold bool) string {
	profile := lipgloss.ColorProfile()
	return lipgloss.NewStyle().Foreground(lipgloss.Color(themeColor(fg, profile))).Background(lipgloss.Color(themeColor(bg, profile))).Bold(bold).Render(text)
}
func fitStyled(text string, width int) string {
	if width <= 0 {
		return ""
	}
	text = ansi.Truncate(text, width, "")
	return text + strings.Repeat(" ", max(0, width-lipgloss.Width(text)))
}
func ellipsis(text string, width int) string {
	return ansi.Truncate(clean(text), max(0, width), "…")
}

type column struct {
	Field, Label string
	Width        int
}

var columns = []column{
	{"Name", "IMAGE NAME", 26}, {"Tag", "TAG", 26}, {"Date", "CREATED", 12},
	{"Age", "AGE", 8}, {"Size", "SIZE", 10}, {"Used", "STATUS", 13}, {"ID", "IMAGE ID", 14},
}

type canvas struct {
	lines                 []string
	regions               []region
	width, hoverX, hoverY int
	mode                  string
	editing, busy         bool
	canLeft, canRight     bool
	showIntermediates     bool
	background            string
	canRemoveImage        bool
}

func (m model) canvas() canvas {
	background := ""
	if profile := lipgloss.ColorProfile(); profile != termenv.Ascii {
		background = "\x1b[" + profile.Color(themeColor(bgBase, profile)).Sequence(true) + "m"
	}
	return canvas{canRemoveImage: m.canRemoveFocused(), background: background, width: m.width, hoverX: m.hoverX, hoverY: m.hoverY, mode: m.mode, editing: m.filterEditing, busy: m.busy, canLeft: m.left > 0, canRight: m.left < m.maxHorizontal(), showIntermediates: m.showIntermediates}
}

func (m model) maxHorizontal() int {
	return max(0, columnWidth(m.tableColumns())-max(1, m.width-8))
}
func (c *canvas) add(text string) {
	line := paint(fitStyled(text, c.width), fgText, bgBase, false)
	if c.background != "" {
		// Nested styles reset SGR, including the outer background. Restore our
		// canvas background after those resets so gaps and padded cells stay opaque
		// without changing the terminal's own default colors.
		line = strings.NewReplacer("\x1b[0m", "\x1b[0m"+c.background, "\x1b[m", "\x1b[m"+c.background, "\x1b[49m", c.background).Replace(line)
		line = c.background + line + "\x1b[0m"
	}
	c.lines = append(c.lines, line)
}
func (c *canvas) blank()           { c.add("") }
func (c *canvas) line(text string) { c.add(clean(text)) }
func (c *canvas) append(other canvas) {
	offset := len(c.lines)
	c.lines = append(c.lines, other.lines...)
	for _, r := range other.regions {
		r.Y += offset
		c.regions = append(c.regions, r)
	}
}
func (c *canvas) hover(x, y, w int) bool { return c.hoverY == y && c.hoverX >= x && c.hoverX < x+w }
func (c *canvas) button(label, action, value string, x, y int) string {
	profile := lipgloss.ColorProfile()
	if (profile == termenv.Ascii || profile == termenv.ANSI || action == "range-end" || action == "confirm") && len(label) >= 2 && action != "toggle-protection" {
		// Delimit controls whose fill can disappear into a terminal theme.
		label = "[" + label[1:len(label)-1] + "]"
	}
	fg, bg, bold := fgText, bgHeader, false
	if action == "toggle-protection" {
		fg, bg = fgMuted, bgBase
		if strings.Contains(label, "[x]") {
			fg = fgAmber
		}
	}
	disabled := c.busy && action != "review-tab" && action != "close" && action != "scroll-up" && action != "scroll-down"
	if action == "remove-image" && !c.canRemoveImage {
		disabled = true
	}
	if action == "left" && !c.canLeft || action == "right" && !c.canRight {
		disabled = true
	}
	if action == "remove-filter" {
		fg, bg, bold = bgBase, fgGreen, true
	}
	if action == "mode" && value == c.mode || action == "filter" && c.editing || action == "toggle-intermediates" && c.showIntermediates {
		fg, bg, bold = bgBase, fgBlue, true
	}
	if action == "filter-apply" {
		fg, bg, bold = bgBase, fgBlue, true
	}
	if action == "confirm" || action == "remove-image" {
		fg, bg, bold = bgBase, fgRed, true
	}
	if action == "close" {
		fg = fgBlue
	}
	if disabled {
		fg, bg, bold = fgDim, bgPanel, false
	}
	if c.hover(x, y, lipgloss.Width(label)) && !disabled {
		fg, bg, bold = bgBase, fgBlue, true
		if action == "filter-apply" || action == "filter" && c.editing {
			bg = fgText
		}
	}
	c.regions = append(c.regions, region{x, y, lipgloss.Width(label), action, value})
	return paint(label, fg, bg, bold)
}
func (c *canvas) buttons(buttons [][3]string) {
	line := " "
	x := 1
	y := len(c.lines)
	flush := func() { c.add(line); line = " "; x = 1; y = len(c.lines) }
	for _, b := range buttons {
		label := " " + ellipsis(b[0], max(1, c.width-5)) + " "
		w := lipgloss.Width(label)
		if x+w > c.width-1 && x > 1 {
			flush()
		}
		line += c.button(label, b[1], b[2], x, y) + "  "
		x += w + 2
	}
	if x > 1 {
		flush()
	}
}

func (m model) selectionSummary() (int, int, int64, bool) {
	visible := 0
	anchorVisible := false
	for _, r := range m.visible() {
		if m.selected[r.Key] {
			anchorVisible = anchorVisible || r.Key == m.anchorKey
			visible++
		}
	}
	ids := map[string]bool{}
	var nominal int64
	for _, r := range m.rows {
		if m.selected[r.Key] && !ids[r.Image.ID] {
			ids[r.Image.ID] = true
			nominal += r.Image.Size
		}
	}
	return len(m.selected), len(m.selected) - visible, nominal, anchorVisible
}
func (m model) allSelectableChecked(rows []Row) bool {
	n := 0
	for _, r := range rows {
		if !m.blocked(r) {
			n++
			if !m.selected[r.Key] {
				return false
			}
		}
	}
	return n > 0
}

func (m model) tableCell(value string, width int, fg, bg string, bold bool) string {
	// Use the trailing padding cell before truncating a date or a size.
	return paint(" "+pad(ellipsis(value, width-1), width-1), fg, bg, bold)
}
func (m model) gridLine(cols []column, values []string, colors []string, bg string, header bool, y int) string {
	var line strings.Builder
	x := 6 - m.left
	for n, col := range cols {
		if n > 0 {
			if header {
				line.WriteString(m.resizeMarker(n-1, x-1, y))
			} else {
				line.WriteString(paint("│", fgBorder, bg, false))
			}
		}
		fg := fgText
		if len(colors) > n {
			fg = colors[n]
		}
		if header {
			last := n == len(columns)-1
			width := col.Width
			if last {
				width--
			}
			label, headerBG := " "+values[n], bgHeader
			if m.headerField == col.Field {
				label = ">" + values[n]
				fg, headerBG = bgBase, fgBlue
			}
			line.WriteString(paint(pad(ellipsis(label, width), width), fg, headerBG, true))
			if last {
				line.WriteString(m.resizeMarker(n, x+col.Width-1, y))
			}
		} else {
			line.WriteString(m.tableCell(values[n], col.Width, fg, bg, n == 0))
		}
		x += col.Width + 1
	}
	return line.String()
}
func styledWindow(text string, left, width int, bg string) string {
	text = ansi.TruncateLeft(text, left, "")
	text = ansi.Truncate(text, width, "")
	// Individual cells reset their styles. Paint the trailing viewport padding
	// separately so the row band continues beyond the final logical column.
	return text + paint(strings.Repeat(" ", max(0, width-lipgloss.Width(text))), fgText, bg, false)
}

func (m model) renderTable(c *canvas, bodyHeight int) {
	rows := m.visible()
	cols := m.tableColumns()
	w := m.width - 2
	contentWidth := max(1, w-6)
	contentX := 6
	protectionStatus := "[P]"
	for _, col := range cols {
		if col.Field == "Used" && col.Width >= 13 {
			protectionStatus = "[protected]"
		}
	}
	c.add(" " + paint("╭"+strings.Repeat("─", w-2)+"╮", fgBorder, bgBase, false))
	headerY := len(c.lines)
	values := []string{}
	colors := []string{}
	x := contentX
	for n, col := range cols {
		label := col.Label
		switch col.Field {
		case "Name":
			if col.Width < 14 {
				label = "NAME"
			}
		case "Date":
			if col.Width < 11 {
				label = "DATE"
			}
		case "ID":
			if col.Width < 12 {
				label = "ID"
			}
		}
		fg := fgMuted
		for idx, k := range m.sorts {
			if k.Field == col.Field {
				dir := "↑"
				if k.Desc {
					dir = "↓"
				}
				if idx == 0 {
					label += " " + dir
				} else {
					label += fmt.Sprintf(" %s%d", dir, idx+1)
				}
				fg = fgBlue
			}
		}
		values = append(values, label)
		colors = append(colors, fg)
		left, right := max(contentX, x-m.left), min(m.width-2, x-m.left+col.Width)
		if right > left {
			if c.hover(left, headerY, right-left) {
				colors[len(colors)-1] = fgGreen
			}
			c.regions = append(c.regions, region{left, headerY, right - left, "sort", col.Field})
		}
		handleX := x - m.left + col.Width
		if n == len(columns)-1 {
			handleX--
		}
		if handleX >= contentX && handleX < contentX+contentWidth {
			c.regions = append(c.regions, region{handleX, headerY, 1, "resize", fmt.Sprint(n)})
		}
		x += col.Width + 1
	}
	check := "[ ]"
	checked := 0
	for _, r := range rows {
		if m.selected[r.Key] {
			checked++
		}
	}
	if m.allSelectableChecked(rows) {
		check = "[x]"
	} else if checked > 0 {
		check = "[-]"
	}
	c.add(" " + paint("│", fgBorder, bgHeader, false) + paint(check, fgBlue, bgHeader, true) + paint("│", fgBorder, bgHeader, false) + styledWindow(m.gridLine(cols, values, colors, bgHeader, true, headerY), m.left, contentWidth, bgHeader) + paint("│", fgBorder, bgHeader, false))
	c.regions = append(c.regions, region{2, headerY, 3, "select-visible", ""})
	// A distinct header rule makes the whole column strip an obvious target.
	c.add(" " + paint("├"+strings.Repeat("─", w-2)+"┤", fgBorder, bgBase, false))
	start := min(m.top, max(0, len(rows)-bodyHeight))
	end := min(len(rows), start+bodyHeight)
	for index := start; index < start+bodyHeight; index++ {
		y := len(c.lines)
		bg := bgPanel
		if index%2 == 1 {
			bg = bgAlternate
		}
		if index >= end {
			text := ""
			if index == start && len(rows) == 0 {
				switch {
				case m.busy:
					text = "  Reading images…"
				case m.mode == "Selected" && len(m.selected) == 0:
					text = "  No selection yet. Open Filters to show all images."
				case m.filter != "" || len(m.filters) > 0 || m.mode != "All":
					text = "  No matches. Try another search or filter."
				case m.snapshot.Daemon == "":
					text = "  Inventory unavailable. Use Menu to refresh."
				default:
					text = "  No images on this Docker host."
				}
			}
			c.add(" " + paint("│", fgBorder, bgBase, false) + paint(pad(text, w-2), fgMuted, bgPanel, false) + paint("│", fgBorder, bgBase, false))
			continue
		}
		r := rows[index]
		focused := m.headerField == "" && (m.focus == index || m.hoverY == y)
		if focused {
			bg = bgFocus
		}
		if m.selected[r.Key] {
			bg = bgSelected
			if focused {
				bg = bgSelectedFocus
			}
		}
		check, checkColor := "[ ]", fgDim
		if m.selected[r.Key] {
			check, checkColor = "[x]", fgGreen
		}
		status, statusColor := "", fgDim
		if len(r.Containers) > 0 {
			check, checkColor = "[!]", fgAmber
			status, statusColor = "In use", fgAmber
		}
		if r.Image.Kind == kindIntermediate {
			check, checkColor = "[!]", fgAmber
			status, statusColor = "BUILD", fgAmber
		}
		if m.protection.protected(m.snapshot.Daemon, r.Image.ID) {
			check, checkColor = "[!]", fgAmber
			status, statusColor = protectionStatus, fgAmber
		}
		nameColor := fgText
		if m.selected[r.Key] {
			nameColor = fgGreen
		}
		ageText := age(r.Image.Created, time.Now())
		if days := int(time.Since(r.Image.Created).Hours() / 24); days >= 1 {
			ageText = fmt.Sprintf("%dd", days)
		}
		values := []string{r.Repo, r.Tag, r.Image.Created.Local().Format("2006-01-02"), ageText, size(r.Image.Size), status, shortID(r.Image.ID)}
		colors := []string{nameColor, fgMuted, fgMuted, fgText, fgText, statusColor, fgDim}
		right := paint("│", fgBorder, bgBase, false)
		if len(rows) > bodyHeight {
			thumb := max(1, bodyHeight*bodyHeight/len(rows))
			thumbStart := start * (bodyHeight - thumb) / max(1, len(rows)-bodyHeight)
			if index-start >= thumbStart && index-start < thumbStart+thumb {
				right = paint("┃", fgBlue, bgBase, true)
			}
		}
		borderColor := fgBorder
		if focused {
			borderColor = fgBlue
		}
		c.add(" " + paint("│", borderColor, bg, false) + paint(check, checkColor, bg, true) + paint("│", fgBorder, bg, false) + styledWindow(m.gridLine(cols, values, colors, bg, false, y), m.left, contentWidth, bg) + right)
		// The body focuses/inspects; only the checkbox starts a selection
		// gesture. The scrollbar stays on top of both navigation targets.
		c.regions = append(c.regions, region{1, y, m.width - 2, "row", fmt.Sprint(index)})
		c.regions = append(c.regions, region{2, y, 3, "toggle", fmt.Sprint(index)})
		if len(rows) > bodyHeight {
			offset := (index - start) * (len(rows) - bodyHeight) / max(1, bodyHeight-1)
			c.regions = append(c.regions, region{m.width - 2, y, 1, "scroll-to", fmt.Sprint(offset)})
		}
	}
	c.add(" " + paint("╰"+strings.Repeat("─", w-2)+"╯", fgBorder, bgBase, false))
}

func (m model) renderPanel() (string, []region) {
	if m.isRemovalPanel() {
		return m.renderOverlay(model.removalContent)
	}
	return m.renderOverlay(model.panelContent)
}
func (m model) panelContent() (canvas, string) {
	c := m.canvas()
	c.width = min(100, m.width-8)
	lines := wrapLines(m.detailsLines(), c.width-4)
	row, ok := m.detailsRow()
	mark := "[ ]"
	if ok && m.protection.protected(m.snapshot.Daemon, row.Image.ID) {
		mark = "[x]"
	}
	actions := [][3]string{{mark + " Protect from removal", "toggle-protection", ""}, {"Close", "close", ""}, {"Remove this image", "remove-image", ""}}
	c.add(" " + paint("Image details", fgBlue, bgBase, true))
	controls := m.canvas()
	controls.width = c.width
	controls.buttons(actions)
	if m.status != "" {
		controls.add(" " + paint(ellipsis(m.status, c.width-2), fgAmber, bgBase, false))
	}
	// Reserve footer space before slicing so long grids always have reachable
	// mouse navigation and the action row stays visible at minimum height.
	bodyHeight := max(1, min(30, m.height-4)-len(c.lines)-len(controls.lines)-1)
	scrolls := len(lines) > bodyHeight
	if scrolls {
		bodyHeight--
	}
	bodyHeight = min(bodyHeight, max(1, len(lines)))
	offset := min(m.panelOffset, max(0, len(lines)-bodyHeight))
	c.add(" " + paint(strings.Repeat("─", c.width-2), fgBorder, bgBase, false))
	for n := 0; n < bodyHeight; n++ {
		text := ""
		if offset+n < len(lines) {
			text = lines[offset+n]
		}
		fg, bold := fgText, false
		if strings.HasSuffix(text, ":") {
			fg, bold = fgBlue, true
		}
		if strings.HasPrefix(text, "sha256:") {
			fg = fgMuted
		}
		c.add("  " + paint(pad(text, c.width-4), fg, bgPanel, bold) + "  ")
	}
	if scrolls {
		y := len(c.lines)
		prev, next := " ↑ ", " ↓ "
		c.add(" " + c.button(prev, "scroll-up", "", 1, y) + " " + c.button(next, "scroll-down", "", 5, y) + paint(fmt.Sprintf("  %d–%d of %d", offset+1, offset+bodyHeight, len(lines)), fgMuted, bgBase, false))
	}
	c.append(controls)
	return c, fgBlue
}
func (m model) fitsTable() bool { return m.width >= 70 && m.height >= 22 }

func (m model) render() (string, []region) {
	c := m.canvas()
	if !m.fitsTable() {
		c.line("scuttle · enlarge the terminal to at least 70 columns × 22 rows.")
		if m.width >= 20 && m.height >= 2 && m.panel == "" {
			c.buttons([][3]string{{"Refresh", "refresh", ""}, {"Quit", "quit", ""}})
		}
		for len(c.lines) < m.height {
			c.blank()
		}
		c.lines = c.lines[:min(len(c.lines), m.height)]
		return strings.Join(c.lines, "\n"), c.regions
	}
	if m.panel == "menu" || m.panel == "filters" {
		return m.renderOverlay(model.libraryMenu)
	}
	if m.panel == "filter" {
		return m.renderFilterPanel()
	}
	if m.panel != "" {
		return m.renderPanel()
	}
	top, footer := m.chrome()
	c.append(top)
	bodyHeight := max(1, m.height-len(top.lines)-len(footer.lines)-4)
	m.renderTable(&c, bodyHeight)
	c.append(footer)
	for len(c.lines) < m.height {
		c.blank()
	}
	return strings.Join(c.lines, "\n"), c.regions
}
