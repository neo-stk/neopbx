package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/neo-stk/neopbx/neopbx-server/pbxcli"
)

// clidocs writes every file of the reference from the command table, names
// the version in commands.json, removes a page of a group that is gone and
// leaves other files alone. The website runs it to make its pages.
func TestClidocsWritesTheReference(t *testing.T) {
	dir := t.TempDir()
	for name, text := range map[string]string{"gone.md": "old", "gone.json": "{}", "notes.txt": "kept"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := write(dir, "1.2.3"); err != nil {
		t.Fatal(err)
	}
	tab, err := pbxcli.Load()
	if err != nil {
		t.Fatal(err)
	}
	want, err := tab.Reference("1.2.3")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range pbxcli.ReferenceNames(want) {
		got, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil || !bytes.Equal(got, want[name]) {
			t.Errorf("%s is not the reference's (%v)", name, err)
		}
	}
	for _, name := range []string{"gone.md", "gone.json"} {
		if _, err := os.Stat(filepath.Join(dir, name)); !os.IsNotExist(err) {
			t.Errorf("%s is still there", name)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "notes.txt")); err != nil {
		t.Errorf("notes.txt is gone: %v", err)
	}
	var d struct {
		Version string         `json:"version"`
		Counts  map[string]int `json:"counts"`
	}
	raw, _ := os.ReadFile(filepath.Join(dir, "commands.json"))
	if err := json.Unmarshal(raw, &d); err != nil || d.Version != "1.2.3" || d.Counts["commands"] != len(tab.Commands) {
		t.Errorf("commands.json: %+v %v", d, err)
	}
}
