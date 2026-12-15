package main

import (
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"
)

func TestIndexedActionContrast(t *testing.T) {
	old := lipgloss.ColorProfile()
	defer lipgloss.SetColorProfile(old)
	for _, profile := range []termenv.Profile{termenv.ANSI, termenv.ANSI256} {
		lipgloss.SetColorProfile(profile)
		luminance := func(role string) float64 {
			r, g, b := termenv.ConvertToRGB(profile.Color(themeColor(role, profile))).LinearRgb()
			return .2126*r + .7152*g + .0722*b
		}
		for _, pair := range [][2]string{{bgBase, fgRed}, {fgText, bgHeader}, {bgBase, fgBlue}, {fgDim, bgPanel}, {fgMuted, bgSelected}, {fgText, bgFocus}, {fgGreen, bgSelectedFocus}} {
			a, b := luminance(pair[0]), luminance(pair[1])
			if (max(a, b)+.05)/(min(a, b)+.05) < 4.5 {
				t.Errorf("insufficient text contrast for profile %d: %v", profile, pair)
			}
		}
		// Check the visible labels on the actual frames, including the layered
		// confirmation popup. All canvas padding must use the same palette.
		m := testModel(t)
		m.width, m.height = 80, 24
		for _, state := range []string{"idle", "selected", "confirm"} {
			label, fg, bg := "Remove selected (0)", fgText, bgHeader
			switch state {
			case "selected":
				m.toggleRow(0)
				label, fg, bg = "Remove selected (1)", bgBase, fgRed
			case "confirm":
				m, _ = click(t, m, "review", "")
				label, fg, bg = "Confirm removal", bgBase, fgRed
			}
			frame, _ := m.render()
			assertOpaque(t, frame, m.width, m.height)
			pos := strings.Index(frame, label)
			if pos < 0 {
				t.Fatalf("missing %s", label)
			}
			// These labels are painted as a single style span, optionally padded.
			start := strings.LastIndex(frame[:pos], "\x1b[")
			if start < 0 {
				t.Fatal("missing color span")
			}
			prefix := frame[start:pos]
			wantFG := profile.Color(themeColor(fg, profile)).Sequence(false)
			wantBG := profile.Color(themeColor(bg, profile)).Sequence(true)
			end := strings.IndexByte(prefix, 'm')
			if end < 0 {
				t.Fatal("unterminated color span")
			}
			sgr := ";" + prefix[2:end] + ";"
			if !strings.Contains(sgr, ";"+wantFG+";") || !strings.Contains(sgr, ";"+wantBG+";") {
				t.Fatalf("%s colors %q; expected %s and %s", label, sgr, wantFG, wantBG)
			}
		}
	}
}
