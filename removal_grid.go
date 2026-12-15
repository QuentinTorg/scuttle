package main

import (
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
)

type reviewLine struct {
	cells        []string
	group        int
	outcomeColor string
}

type reviewGrid struct {
	headings []string
	widths   []int
	lines    []reviewLine
}

func newReviewGrid(width int, tab string, results bool) reviewGrid {
	var g reviewGrid
	switch tab {
	case "exact":
		g.headings = []string{"Field", "Full value"}
		g.widths = []int{13, width - 15}
	case "output":
		g.headings = []string{"Image ID", "Docker message"}
		g.widths = []int{12, width - 14}
	default:
		g.headings = []string{"Image / tag", "Tag scope"}
		g.widths = []int{0, 13}
		if width >= 85 {
			g.headings = append(g.headings, "Created")
			g.widths = append(g.widths, 10)
		}
		g.headings = append(g.headings, "Age", "Size")
		g.widths = append(g.widths, 6, 9)
		if results {
			g.headings = append(g.headings, "Result")
			g.widths = append(g.widths, 8)
		}
		nameWidth := width - 2*(len(g.widths)-1)
		for _, w := range g.widths {
			nameWidth -= w
		}
		g.widths[0] = nameWidth
	}
	return g
}

// Wrap each logical image independently. Its size, scope and outcome appear
// once even when several tags or long registry names span multiple lines.
func (g *reviewGrid) add(group int, outcomeColor string, values ...string) {
	start := len(g.lines)
	for n, value := range values {
		for line, part := range wrapLines(strings.Split(value, "\n"), g.widths[n]) {
			if start+line == len(g.lines) {
				g.lines = append(g.lines, reviewLine{make([]string, len(g.widths)), group, outcomeColor})
			}
			g.lines[start+line].cells[n] = part
		}
	}
}

func (g reviewGrid) paintRow(row reviewLine, header bool) string {
	bg := bgPanel
	if row.group%2 == 1 {
		bg = bgAlternate
	}
	if header {
		bg = bgHeader
	}
	var b strings.Builder
	for n, cell := range row.cells {
		if n > 0 {
			b.WriteString(paint("  ", fgMuted, bg, false))
		}
		fg := fgMuted
		if n == 0 {
			fg = fgText
		}
		if n == len(row.cells)-1 && row.outcomeColor != "" {
			fg = row.outcomeColor
		}
		if header {
			fg = fgBlue
		}
		b.WriteString(paint(pad(cell, g.widths[n]), fg, bg, header || n == 0))
	}
	return b.String()
}

func tagScope(total, selected int) string {
	switch {
	case total == 0:
		return "Untagged"
	case total == 1:
		return "Last tag"
	case total == selected:
		return fmt.Sprintf("All %d tags", total)
	default:
		return fmt.Sprintf("%d of %d tags", selected, total)
	}
}

const activeBuildWarning = "Build active at refresh. It may need these tags."

type removalPage struct {
	width, height, bodyHeight      int
	title, summary, target, accent string
	notes                          []string
	grid                           reviewGrid
}

func countNoun(n int, word string) string {
	if n != 1 {
		word += "s"
	}
	return fmt.Sprintf("%d %s", n, word)
}

func (m model) removalPage() removalPage {
	results := m.panel == "results"
	rs, snapshot := m.reviewRemovals(), m.reviewSnapshot()
	if results {
		rs, snapshot = m.lastRemovals, m.lastSnapshot
	}
	// Let the terminal set the available space. A narrow margin preserves the
	// dimmed library and its cancel backdrop even at the minimum terminal size.
	p := removalPage{width: m.width - 2*max(2, m.width/32) - 2, height: m.height - 2*max(1, m.height/18) - 2, title: "Review removal", accent: fgRed}
	width := p.width - 4
	p.grid = newReviewGrid(width, m.reviewTab, results)
	daemon := "  ·  daemon " + shortID(snapshot.Daemon)
	host := ellipsis(snapshot.Context, width-8-lipgloss.Width(daemon))
	p.target = host + daemon
	if host != clean(snapshot.Context) && m.reviewTab == "exact" {
		p.grid.add(-1, "", "Docker target", snapshot.Context+daemon)
	}
	images := imageMap(snapshot.Images)
	count, completed := 0, 0
	untagged := false
	var nominal int64
	now := time.Now()
	for n, r := range rs {
		image := images[r.ID]
		nominal += image.Size
		count += len(r.Refs)
		untagged = untagged || len(image.Tags) == 0
		outcome, color, message := "Not run", fgAmber, "No result returned."
		if (results || m.busy) && n < len(m.results) {
			result := m.results[n]
			message = result.Detail
			switch {
			case result.OK:
				outcome, color = "Done", fgGreen
				completed++
			case strings.HasPrefix(strings.ToLower(message), "skipped"):
				outcome = "Skipped"
			default:
				outcome = "Failed"
			}
		}
		switch m.reviewTab {
		case "output":
			p.grid.add(n, "", shortID(r.ID), message)
		case "exact":
			p.grid.add(n, "", "Image ID", r.ID)
			for _, ref := range r.Refs {
				if ref != r.ID {
					p.grid.add(n, "", "Tag", ref)
				}
			}
			if len(image.Tags) == 0 {
				for _, digest := range image.Digests {
					p.grid.add(n, "", "Linked digest", digest)
				}
			}
		default:
			name := strings.Join(r.Refs, "\n")
			if len(image.Tags) == 0 {
				name = "<untagged>  " + shortID(r.ID)
			}
			values := []string{name, tagScope(len(image.Tags), len(r.Refs))}
			if width >= 85 {
				values = append(values, image.Created.Local().Format("2006-01-02"))
			}
			values = append(values, age(image.Created, now), size(image.Size))
			if results {
				values = append(values, outcome)
			} else {
				color = ""
			}
			p.grid.add(n, color, values...)
			if results && outcome != "Done" {
				p.grid.add(n, "", ellipsis(clean(message), p.grid.widths[0]))
			}
		}
	}
	p.summary = countNoun(len(rs), "image") + "  ·  " + countNoun(count, "reference")
	if results {
		p.title, p.accent = "Removal results", fgGreen
		p.summary = fmt.Sprintf("%d completed  ·  %d incomplete", completed, len(rs)-completed)
		if completed < len(rs) {
			p.accent = fgAmber
		}
		if m.status != "" {
			p.notes = append(p.notes, ellipsis(m.status, width))
		}
	} else {
		if m.imageReview != nil {
			p.title = "Review this image only"
			if m.imageReview.retry {
				p.title = "Review retry"
			}
		}
		if m.busy {
			p.title = fmt.Sprintf("Removing %d of %d", len(m.results)+1, len(rs))
			p.summary = fmt.Sprintf("%d done · %d incomplete", completed, len(m.results)-completed)
		}
		p.notes = append(p.notes, size(nominal)+" nominal · Shared layers can limit disk savings.")
		if untagged {
			p.notes = append(p.notes, "Untagged build stages may need rebuilding.")
		}
		if snapshot.Builds > 0 {
			p.notes = append(p.notes, activeBuildWarning)
		} else if snapshot.BuildWarning != "" {
			warning := clean(snapshot.BuildWarning)
			// Preserve long diagnostics in Exact references without ever letting
			// unbounded metadata displace the confirmation or the target table.
			if lipgloss.Width(warning) > width {
				if m.reviewTab == "exact" {
					p.grid.add(len(rs), "", "Build status", warning)
				}
				warning = "Build status unknown. See Exact references."
			}
			p.notes = append(p.notes, warning)
		}
	}
	// Fixed chrome: inset, title, Docker target, gap, tabs, headings, gap,
	// footer rule, actions and lower inset. Only the grid rows scroll.
	p.bodyHeight = p.height - 10 - len(p.notes)
	return p
}

func (m model) removalTabs() [][2]string {
	tabs := [][2]string{{"Selection", ""}, {"Exact references", "exact"}}
	if m.panel == "results" {
		tabs[0][0] = "Results"
		tabs = append(tabs, [2]string{"Docker output", "output"})
	}
	return tabs
}

func (m model) removalContent() (canvas, string) {
	p := m.removalPage()
	c := m.canvas()
	c.width = p.width
	width := c.width - 4
	c.blank()
	title := paint(p.title, p.accent, bgBase, true)
	c.add("  " + fitStyled(title, width-lipgloss.Width(p.summary)) + paint(p.summary, fgText, bgBase, true))
	c.add("  " + paint("Docker  ", fgMuted, bgBase, false) + paint(p.target, fgText, bgBase, false))
	c.blank()
	tabs := m.removalTabs()
	x, y := 2, len(c.lines)
	line := "  "
	for _, tab := range tabs {
		label := " " + tab[0] + " "
		if tab[1] == m.reviewTab {
			label = "• " + tab[0] + " "
			line += paint(label, fgBlue, bgHeader, true)
		} else {
			line += c.button(label, "review-tab", tab[1], x, y)
		}
		line += "  "
		x += lipgloss.Width(label) + 2
	}
	c.add(line)
	c.add("  " + p.grid.paintRow(reviewLine{cells: p.grid.headings}, true))
	offset := min(m.panelOffset, max(0, len(p.grid.lines)-p.bodyHeight))
	// Give small selections a line between images when every target still fits.
	// Never spend a scrollable row on decoration or separate aliases of one ID.
	rows := p.grid.lines
	spaced := m.reviewTab == "" && len(rows) > 0 && len(rows)+rows[len(rows)-1].group <= p.bodyHeight
	end := len(c.lines) + p.bodyHeight
	for i := offset; i < len(rows) && len(c.lines) < end; i++ {
		if spaced && i > 0 && rows[i].group != rows[i-1].group {
			c.blank()
		}
		c.add("  " + p.grid.paintRow(rows[i], false))
	}
	for len(c.lines) < end {
		c.blank()
	}
	c.blank()
	for n, note := range p.notes {
		color := fgAmber
		if n == 0 && (m.panel == "confirm" || m.busy) {
			color = fgMuted
		}
		c.add("  " + paint(ellipsis(note, width), color, bgBase, false))
	}
	c.add("  " + paint(strings.Repeat("─", width), fgBorder, bgBase, false))
	y = len(c.lines)
	line = "  "
	if len(p.grid.lines) > p.bodyHeight {
		line += c.button(" ↑ ", "scroll-up", "", 2, y) + " " + c.button(" ↓ ", "scroll-down", "", 6, y)
		line += paint(fmt.Sprintf("  %d–%d / %d", offset+1, offset+p.bodyHeight, len(p.grid.lines)), fgMuted, bgBase, false)
	}
	var actions [][2]string
	if m.panel == "results" {
		if len(m.retryTargets()) > 0 {
			actions = append(actions, [2]string{" Review retry ", "retry"})
		}
		actions = append(actions, [2]string{" Close (Enter) ", "close"})
	} else if !m.busy {
		actions = [][2]string{{" Cancel ", "close"}, {"   Confirm removal   ", "confirm"}}
	}
	right := c.width - 2
	for _, a := range actions {
		right -= lipgloss.Width(a[0]) + 1
	}
	line = fitStyled(line, right+1)
	for _, a := range actions {
		line += c.button(a[0], a[1], "", lipgloss.Width(line), y) + " "
	}
	c.add(line)
	c.blank()
	return c, p.accent
}
