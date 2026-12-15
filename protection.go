package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
)

type protectionData struct {
	Version int                        `json:"version"`
	Images  map[string]map[string]bool `json:"protected_images"`
}
type protectionStore struct {
	mu   sync.RWMutex
	path string
	data protectionData
}

func newProtectionStore(path string) *protectionStore {
	return &protectionStore{path: path, data: protectionData{Version: 1, Images: map[string]map[string]bool{}}}
}
func (p *protectionStore) read() (protectionData, error) {
	if p.path == "" {
		return p.data, nil
	}
	data := protectionData{Version: 1, Images: map[string]map[string]bool{}}
	raw, err := os.ReadFile(p.path)
	if os.IsNotExist(err) {
		return data, nil
	}
	if err != nil {
		return data, err
	}
	if err = json.Unmarshal(raw, &data); err != nil {
		return data, fmt.Errorf("invalid protection file: %w", err)
	}
	if data.Version != 1 {
		return data, fmt.Errorf("unsupported protection file version %d", data.Version)
	}
	if data.Images == nil {
		data.Images = map[string]map[string]bool{}
	}
	return data, nil
}
func (p *protectionStore) refresh() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	data, err := p.read()
	if err == nil {
		p.data = data
	}
	return err
}
func (p *protectionStore) protected(daemon, id string) bool {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.data.Images[daemon][id]
}
func (p *protectionStore) set(daemon, id string, on bool) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if daemon == "" || id == "" {
		return fmt.Errorf("image and daemon identity are required")
	}
	if p.path != "" {
		if err := os.MkdirAll(filepath.Dir(p.path), 0700); err != nil {
			return err
		}
		// Lock a stable sidecar inode, not the atomically replaced JSON file. OS
		// locks release on process exit; parallel instances cannot overwrite changes.
		lock, err := os.OpenFile(p.path+".lock", os.O_CREATE|os.O_RDWR, 0600)
		if err != nil {
			return err
		}
		defer lock.Close()
		if err = lockProtectionFile(lock); err != nil {
			return fmt.Errorf("cannot lock protections; retry: %w", err)
		}
	}
	data, err := p.read()
	if err != nil {
		return err
	}
	// Copy before editing so a failed save leaves the in-memory policy intact.
	next := protectionData{Version: 1, Images: map[string]map[string]bool{}}
	for scope, images := range data.Images {
		next.Images[scope] = map[string]bool{}
		for image, value := range images {
			next.Images[scope][image] = value
		}
	}
	if next.Images[daemon] == nil {
		next.Images[daemon] = map[string]bool{}
	}
	if on {
		next.Images[daemon][id] = true
	} else {
		delete(next.Images[daemon], id)
	}
	if len(next.Images[daemon]) == 0 {
		delete(next.Images, daemon)
	}
	if p.path != "" {
		raw, err := json.MarshalIndent(next, "", "  ")
		if err != nil {
			return err
		}
		f, err := os.CreateTemp(filepath.Dir(p.path), ".protection-*")
		if err != nil {
			return err
		}
		defer os.Remove(f.Name())
		if _, err = f.Write(raw); err == nil {
			err = f.Sync()
		}
		closeErr := f.Close()
		if err != nil {
			return err
		}
		if closeErr != nil {
			return closeErr
		}
		if err = os.Rename(f.Name(), p.path); err != nil {
			return err
		}
	}
	p.data = next
	return nil
}

// Recheck protection at execution time, including changes by another instance.
// A read error fails closed. Docker still revalidates containers, builds and
// tags before each exact removal; no protection setting bypasses those checks.
func removeWithProtection(ctx context.Context, b Backend, p *protectionStore, s Snapshot, rs []Removal) []Result {
	out := []Result{}
	for _, r := range rs {
		if err := p.refresh(); err != nil {
			out = append(out, Result{shortID(r.ID), "Skipped: cannot verify protection: " + err.Error(), false})
			continue
		}
		if p.protected(s.Daemon, r.ID) {
			out = append(out, Result{shortID(r.ID), "Skipped: image is protected from removal.", false})
			continue
		}
		out = append(out, b.Remove(ctx, s, []Removal{r})...)
	}
	return out
}
func (m model) detailsRow() (Row, bool) {
	if m.detailKey != "" {
		for _, r := range m.rows {
			if r.Key == m.detailKey {
				return r, true
			}
		}
		return Row{}, false
	}
	rows := m.visible()
	if m.focus < 0 || m.focus >= len(rows) {
		return Row{}, false
	}
	return rows[m.focus], true
}
func (m *model) toggleProtection() {
	if m.panel != "details" {
		return
	}
	row, ok := m.detailsRow()
	if !ok {
		return
	}
	// Anchor the popup to its reference before deselecting protected aliases,
	// since Selected view will immediately hide them from the underlying table.
	m.detailKey = row.Key
	on := !m.protection.protected(m.snapshot.Daemon, row.Image.ID)
	if err := m.protection.set(m.snapshot.Daemon, row.Image.ID, on); err != nil {
		m.status = "Could not save protection: " + err.Error()
		return
	}
	if on {
		for _, r := range m.rows {
			if r.Image.ID == row.Image.ID {
				delete(m.selected, r.Key)
			}
		}
	}
	m.status = ""
}

// Keep one authoritative protection file across the rename: existing installs
// reuse their old file; new installs use scuttle. Never copy or silently ignore
// an unreadable policy, which could make protected images selectable.
func protectionLocation(dir string) (string, error) {
	current := filepath.Join(dir, "scuttle", "protection.json")
	for _, path := range []string{current, filepath.Join(dir, "docktidy", "protection.json")} {
		if _, err := os.Stat(path); err == nil {
			return path, nil
		} else if !os.IsNotExist(err) {
			return "", err
		}
	}
	return current, nil
}
