package main

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

func TestProtectionPersistenceScopesAndMergesInstances(t *testing.T) {
	path := filepath.Join(t.TempDir(), "docktidy", "protection.json")
	first, second := newProtectionStore(path), newProtectionStore(path)
	if err := first.refresh(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("read created settings before any opt-in")
	}
	if err := first.set("daemon-a", "image-a", true); err != nil {
		t.Fatal(err)
	}
	if err := second.set("daemon-a", "image-b", true); err != nil {
		t.Fatal(err)
	}
	if err := first.set("daemon-a", "image-a", false); err != nil {
		t.Fatal(err)
	}
	restarted := newProtectionStore(path)
	if err := restarted.refresh(); err != nil {
		t.Fatal(err)
	}
	if restarted.protected("daemon-a", "image-a") || !restarted.protected("daemon-a", "image-b") || restarted.protected("daemon-b", "image-b") {
		t.Fatal("restart lost merged state, removal, or daemon isolation")
	}
	info, err := os.Stat(path)
	if err != nil || runtime.GOOS != "windows" && info.Mode().Perm() != 0600 {
		t.Fatal("protection file permissions incorrect")
	}
}
func TestProtectionLockAndFailedReadPreservePolicy(t *testing.T) {
	path := filepath.Join(t.TempDir(), "protection.json")
	p := newProtectionStore(path)
	if err := p.set("daemon", "image", true); err != nil {
		t.Fatal(err)
	}
	lock, err := os.OpenFile(path+".lock", os.O_RDWR, 0600)
	if err != nil {
		t.Fatal(err)
	}
	if err = lockProtectionFile(lock); err != nil {
		lock.Close()
		t.Fatal(err)
	}
	if err = p.set("daemon", "image", false); err == nil {
		lock.Close()
		t.Fatal("concurrent writer bypassed file lock")
	}
	lock.Close()
	if !p.protected("daemon", "image") {
		t.Fatal("failed write changed cached protection")
	}
	if err = os.WriteFile(path, []byte("invalid JSON"), 0600); err != nil {
		t.Fatal(err)
	}
	if err = p.refresh(); err == nil {
		t.Fatal("corrupt settings silently ignored")
	}
	if err = p.set("daemon", "image", false); err == nil {
		t.Fatal("corrupt settings overwritten")
	}
	if !p.protected("daemon", "image") {
		t.Fatal("failed read dropped known protections")
	}
}
func TestDetailsProtectionKeepsInspectedIdentityInSelectedView(t *testing.T) {
	m := testModel(t)
	var target Row
	for _, r := range m.rows {
		if len(r.Image.Tags) == 2 {
			target = r
			break
		}
	}
	other := m.rows[0]
	for _, r := range m.rows {
		if r.Image.ID == target.Image.ID {
			m.selected[r.Key] = true
		}
	}
	m.selected[other.Key] = true
	m.mode = "Selected"
	for n, r := range m.visible() {
		if r.Key == target.Key {
			m.focus = n
			break
		}
	}
	next, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'i'}})
	m = next.(model)
	m, _ = click(t, m, "toggle-protection", "")
	inspected, ok := m.detailsRow()
	if !ok || inspected.Image.ID != target.Image.ID || m.panel != "details" {
		t.Fatal("protecting changed the inspected image")
	}
	if len(m.selected) != 1 || !m.selected[other.Key] {
		t.Fatal("protection failed to deselect only its own aliases")
	}
	if !m.protection.protected(m.snapshot.Daemon, target.Image.ID) || m.canRemoveFocused() {
		t.Fatal("protected image still removable")
	}
	m, _ = click(t, m, "remove-image", "")
	if m.panel != "details" {
		t.Fatal("protected image entered removal review")
	}
	m, _ = click(t, m, "toggle-protection", "")
	if m.protection.protected(m.snapshot.Daemon, target.Image.ID) || len(m.selected) != 1 {
		t.Fatal("unprotect selected or changed another image")
	}
	m, _ = click(t, m, "remove-image", "")
	if len(m.reviewRemovals()) != 1 || m.reviewRemovals()[0].ID != target.Image.ID {
		t.Fatal("review targets another selected image")
	}
}
func TestSubtleBadgeAndAutomaticSelectionExclusion(t *testing.T) {
	m := testModel(t)
	target := m.visible()[0]
	if err := m.protection.set(m.snapshot.Daemon, target.Image.ID, true); err != nil {
		t.Fatal(err)
	}
	m.selectVisible()
	if m.selected[target.Key] {
		t.Fatal("Select visible selected protected image")
	}
	view, regions := m.render()
	if !strings.Contains(view, "[protected]") {
		t.Fatal("protected badge not visible at default width")
	}
	for _, r := range regions {
		if r.Action == "toggle-protection" || r.Action == "pin" || r.Action == "pin-row" {
			t.Fatal("protection exposed as a main-screen action")
		}
	}
	m.width = 70
	view, _ = m.render()
	if !strings.Contains(view, "[P]") {
		t.Fatal("narrow protection indicator not visible")
	}
	assertOpaque(t, view, m.width, m.height)
}
func TestRemovalRechecksProtectionAfterReviewAndFailsClosed(t *testing.T) {
	for _, broken := range []bool{false, true} {
		m := testModel(t)
		backend := &recordingRemovalBackend{demoBackend: m.backend.(*demoBackend)}
		m.backend = backend
		path := filepath.Join(t.TempDir(), "protection.json")
		m.protection = newProtectionStore(path)
		row := m.visible()[0]
		m.selected[row.Key] = true
		m, _ = click(t, m, "review", "")
		m, cmd := click(t, m, "confirm", "")
		if cmd == nil {
			t.Fatal("review did not yield confirmation command")
		}
		external := newProtectionStore(path)
		if err := external.set(m.snapshot.Daemon, row.Image.ID, true); err != nil {
			t.Fatal(err)
		}
		if broken {
			if err := os.WriteFile(path, []byte("invalid"), 0600); err != nil {
				t.Fatal(err)
			}
		}
		message := cmd().(removedMsg)
		if len(backend.removals) != 0 || len(message.Results) != 1 || message.Results[0].OK {
			t.Fatal("removal bypassed latest protection or read failure")
		}
	}
}
func TestProtectionOnlySkipsItsOwnImage(t *testing.T) {
	m := testModel(t)
	rows := m.visible()
	if err := m.protection.set(m.snapshot.Daemon, rows[0].Image.ID, true); err != nil {
		t.Fatal(err)
	}
	backend := &recordingRemovalBackend{demoBackend: m.backend.(*demoBackend)}
	rs := []Removal{{ID: rows[0].Image.ID, Refs: []string{rows[0].Ref}}, {ID: rows[1].Image.ID, Refs: []string{rows[1].Ref}}}
	results := removeWithProtection(context.Background(), backend, m.protection, m.snapshot, rs)
	if len(results) != 2 || results[0].OK || !results[1].OK || len(backend.removals) != 1 || backend.removals[0].ID != rows[1].Image.ID {
		t.Fatal("guard skipped or removed the wrong image")
	}
}
