package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestScuttleRenameReusesExistingProtections(t *testing.T) {
	dir := t.TempDir()
	current := filepath.Join(dir, "scuttle", "protection.json")
	path, err := protectionLocation(dir)
	if err != nil || path != current {
		t.Fatal("fresh install should use scuttle protection path")
	}
	legacy := filepath.Join(dir, "docktidy", "protection.json")
	p := newProtectionStore(legacy)
	if err = p.set("daemon", "image", true); err != nil {
		t.Fatal(err)
	}
	path, err = protectionLocation(dir)
	if err != nil || path != legacy {
		t.Fatal("legacy protection file not reused")
	}
	restarted := newProtectionStore(path)
	if err = restarted.refresh(); err != nil || !restarted.protected("daemon", "image") {
		t.Fatal("rename dropped existing protection")
	}
	if _, err = os.Stat(current); !os.IsNotExist(err) {
		t.Fatal("rename copied policy and created diverging files")
	}
	// Explicitly existing current-name policy takes precedence for both aliases.
	if err = newProtectionStore(current).set("daemon", "image", true); err != nil {
		t.Fatal(err)
	}
	path, err = protectionLocation(dir)
	if err != nil || path != current {
		t.Fatal("current-name policy not preferred")
	}
	invalid := filepath.Join(dir, "not-a-directory")
	if err = os.WriteFile(invalid, []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = protectionLocation(invalid); err == nil {
		t.Fatal("invalid policy path silently ignored")
	}
}
