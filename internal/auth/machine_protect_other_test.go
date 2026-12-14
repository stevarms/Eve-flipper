//go:build !windows

package auth

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestLocalMachineKeyIsStableAndNeverReplaced(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	t.Setenv("HOME", dir)

	first, err := loadLocalMachineKey()
	if err != nil {
		t.Fatal(err)
	}
	second, err := loadLocalMachineKey()
	if err != nil || !bytes.Equal(first, second) {
		t.Fatalf("second load = %x, %v; want the same key", second, err)
	}

	path, err := localMachineKeyPath()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("not a key"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := loadLocalMachineKey(); err == nil {
		t.Fatal("an unreadable key file must be an error, not silently replaced")
	}
	if raw, _ := os.ReadFile(path); string(raw) != "not a key" {
		t.Fatal("the unreadable key file was overwritten")
	}
	if leftovers, _ := filepath.Glob(filepath.Join(filepath.Dir(path), ".vault_machine.key.*")); len(leftovers) != 0 {
		t.Fatalf("temp files left behind: %v", leftovers)
	}
}
