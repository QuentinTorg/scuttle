package main

import (
	"context"
	"crypto/sha256"
	"flag"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"
)

const version = "0.1.0"

func configureColor(mode string) error {
	switch mode {
	case "auto":
		lipgloss.SetColorProfile(termenv.EnvColorProfile())
	case "basic":
		lipgloss.SetColorProfile(termenv.ANSI)
	case "never":
		lipgloss.SetColorProfile(termenv.Ascii)
	case "always":
		// This full-screen interface explicitly opts into a visual theme. Raw
		// terminal detection retains capability fallback without letting an
		// inherited NO_COLOR silently erase every clickable control's styling.
		profile := termenv.ColorProfile()
		if profile == termenv.Ascii {
			profile = termenv.ANSI
		}
		lipgloss.SetColorProfile(profile)
	default:
		return fmt.Errorf("invalid color mode %q: use always, auto, basic, or never", mode)
	}
	return nil
}

func main() {
	demo := flag.Bool("demo", false, "Use sample data; all removals are simulated and Docker is never contacted")
	printVersion := flag.Bool("version", false, "Print version and exit")
	colorMode := flag.String("color", "always", "Color mode: always (themed default), auto (honor NO_COLOR), basic (16 colors), or never")
	flag.Parse()
	if *printVersion {
		fmt.Println("scuttle " + version)
		return
	}
	if err := configureColor(*colorMode); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	var backend Backend = Docker{runDocker}
	if *demo {
		backend = newDemo()
	}
	m := newModel(backend, *demo)
	if !*demo {
		dir, err := os.UserConfigDir()
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		path, err := protectionLocation(dir)
		if err != nil {
			fmt.Fprintln(os.Stderr, "Cannot locate protection settings:", err)
			os.Exit(1)
		}
		m.protection = newProtectionStore(path)
	}
	// All-motion reporting provides hover feedback and clickable hitboxes as
	// well as wheel scrolling. No Docker mutation or build runs on launch.
	_, err := tea.NewProgram(m, tea.WithAltScreen(), tea.WithMouseAllMotion(), tea.WithFilter(terminalKeys)).Run()
	// Release Shift+mouse capture on every return, including terminal errors.
	fmt.Print("\x1b[>0s")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

type demoBackend struct {
	mu sync.Mutex
	s  Snapshot
}

func newDemo() *demoBackend {
	now := time.Now()
	var images []Image
	for n := 0; n < 36; n++ {
		name := "example/dev"
		if n%3 == 0 {
			name = "example/runtime"
		}
		if n%5 == 0 {
			name = "example/test"
		}
		tags := []string{fmt.Sprintf("%s:iteration-%02d", name, n)}
		if n == 1 {
			tags = append(tags, name+":latest")
		}
		if n%7 == 0 {
			tags = nil
		}
		images = append(images, Image{ID: fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(fmt.Sprint("demo-", n)))), Tags: tags, Created: now.Add(-time.Duration(n*24+3) * time.Hour), Size: int64(n+1) * 123456789})
		images[len(images)-1].Kind = kindTagged
		if len(tags) == 0 {
			images[len(images)-1].Kind = kindDangling
		}
	}
	return &demoBackend{s: Snapshot{Context: "demo (no Docker)", Daemon: "demo-daemon", Images: images, At: now, Containers: []Container{{"demo-container", "/running-example", images[2].ID, "running"}}}}
}
func (d *demoBackend) Load(context.Context) (Snapshot, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	s := d.s
	s.Images = append([]Image{}, s.Images...)
	return s, nil
}
func (d *demoBackend) Remove(_ context.Context, _ Snapshot, rs []Removal) []Result {
	d.mu.Lock()
	defer d.mu.Unlock()
	var result []Result
	for _, r := range rs {
		for n := 0; n < len(d.s.Images); n++ {
			i := d.s.Images[n]
			if i.ID != r.ID {
				continue
			}
			left := []string{}
			for _, tag := range i.Tags {
				found := false
				for _, ref := range r.Refs {
					if tag == ref {
						found = true
					}
				}
				if !found {
					left = append(left, tag)
				}
			}
			if len(left) == 0 {
				d.s.Images = append(d.s.Images[:n], d.s.Images[n+1:]...)
			} else {
				i.Tags = left
				d.s.Images[n] = i
			}
			break
		}
		result = append(result, Result{shortID(r.ID), "DEMO: simulated removal of " + strings.Join(r.Refs, ", "), true})
	}
	return result
}
