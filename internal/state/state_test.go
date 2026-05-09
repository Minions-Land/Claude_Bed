package state

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadMissingReturnsDefault(t *testing.T) {
	dir := t.TempDir()
	s, err := Load(filepath.Join(dir, "state.json"))
	if err != nil {
		t.Fatalf("expected no error on missing file, got %v", err)
	}
	if !s.Enabled {
		t.Errorf("default Enabled should be true")
	}
	if s.Port == 0 {
		t.Errorf("default Port should be nonzero")
	}
}

func TestRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	s := &State{Enabled: false, Port: 9999, AutoStart: true}
	if err := s.Save(path); err != nil {
		t.Fatal(err)
	}
	got, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if got.Port != 9999 || got.Enabled {
		t.Errorf("round-trip mismatch: %+v", got)
	}
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm() != 0600 {
		t.Errorf("expected mode 0600, got %o", fi.Mode().Perm())
	}
}
