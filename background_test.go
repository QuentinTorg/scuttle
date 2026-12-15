package main

import (
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"
)

// Track the SGR subset emitted by our styles, including extended color
// arguments, so a literal blank after a reset cannot silently become transparent.
func assertOpaque(t *testing.T, text string, width, height int) {
	t.Helper()
	sgr := regexp.MustCompile("\x1b\\[([0-9;]*)m")
	lines := strings.Split(text, "\n")
	if len(lines) != height {
		t.Fatalf("expected %d rows, got %d", height, len(lines))
	}
	for y, line := range lines {
		bg := false
		end := 0
		check := func(s string) {
			if s != "" && !bg {
				t.Fatalf("default background on row %d: %q", y, s)
			}
		}
		for _, match := range sgr.FindAllStringSubmatchIndex(line, -1) {
			check(line[end:match[0]])
			codes := strings.Split(line[match[2]:match[3]], ";")
			for n := 0; n < len(codes); n++ {
				code, _ := strconv.Atoi(codes[n])
				switch {
				case code == 0 || code == 49:
					bg = false
				case code >= 40 && code <= 47 || code >= 100 && code <= 107:
					bg = true
				case code == 38 || code == 48:
					if code == 48 {
						bg = true
					}
					if n+1 < len(codes) && codes[n+1] == "5" {
						n += 2
					} else if n+1 < len(codes) && codes[n+1] == "2" {
						n += 4
					}
				}
			}
			end = match[1]
		}
		check(line[end:])
		if lipgloss.Width(line) != width {
			t.Fatalf("row %d does not fill viewport", y)
		}
	}
}
func TestBackgroundCoversEveryCell(t *testing.T) {
	old := lipgloss.ColorProfile()
	defer lipgloss.SetColorProfile(old)
	for _, profile := range []termenv.Profile{termenv.ANSI256, termenv.TrueColor} {
		lipgloss.SetColorProfile(profile)
		for _, panel := range []string{"", "details", "confirm", "results"} {
			m := testModel(t)
			m.panel = panel
			view, _ := m.render()
			assertOpaque(t, view, m.width, m.height)
		}
		m := testModel(t)
		m.width = 55
		m.height = 16
		view, _ := m.render()
		assertOpaque(t, view, m.width, m.height)
	}
}
