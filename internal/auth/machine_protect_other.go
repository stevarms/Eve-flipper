//go:build !windows

package auth

import (
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
)

const machineProtectPrefix = "localkey:v1:"

func protectMachineData(plain []byte) (string, error) {
	key, err := loadLocalMachineKey()
	if err != nil {
		return "", err
	}
	sealed, err := sealRaw(key, plain, machineWrappingAAD())
	if err != nil {
		return "", err
	}
	return machineProtectPrefix + base64.RawURLEncoding.EncodeToString(sealed), nil
}

func unprotectMachineData(wrapped string) ([]byte, error) {
	if !strings.HasPrefix(wrapped, machineProtectPrefix) {
		return nil, fmt.Errorf("unsupported machine key wrapper")
	}
	key, err := loadLocalMachineKey()
	if err != nil {
		return nil, err
	}
	raw, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(wrapped, machineProtectPrefix))
	if err != nil {
		return nil, err
	}
	return openRaw(key, raw, machineWrappingAAD())
}

var machineKeyMu sync.Mutex

// loadLocalMachineKey returns the key that wraps every standard-vault data
// key, creating it on first use. Everything sealed under it is unreadable
// without it, so: one creator per process (machineKeyMu), one per machine
// (O_EXCL: a second process that loses the race reads the winner's key),
// and a file that exists but does not parse is an error -- never silently
// replaced with a fresh key.
func loadLocalMachineKey() ([]byte, error) {
	machineKeyMu.Lock()
	defer machineKeyMu.Unlock()
	path, err := localMachineKeyPath()
	if err != nil {
		return nil, err
	}
	if key, err := readLocalMachineKey(path); err == nil || !errors.Is(err, os.ErrNotExist) {
		return key, err
	}
	key, err := randomBytes(32)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	// Write the whole key to a temp file, then hard-link it into place: the
	// link either creates the complete file or fails because another
	// process already did, so a crash can never leave a half-written key.
	tmp, err := os.CreateTemp(filepath.Dir(path), ".vault_machine.key.*")
	if err != nil {
		return nil, err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write([]byte(base64.RawURLEncoding.EncodeToString(key))); err != nil {
		tmp.Close()
		return nil, err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return nil, err
	}
	if err := tmp.Close(); err != nil {
		return nil, err
	}
	if err := os.Chmod(tmp.Name(), 0o600); err != nil {
		return nil, err
	}
	if err := os.Link(tmp.Name(), path); err != nil {
		if errors.Is(err, os.ErrExist) {
			return readLocalMachineKey(path)
		}
		return nil, err
	}
	return key, nil
}

func readLocalMachineKey(path string) ([]byte, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	key, err := base64.RawURLEncoding.DecodeString(strings.TrimSpace(string(raw)))
	if err != nil || len(key) != 32 {
		return nil, fmt.Errorf("vault machine key %s is unreadable; restore it from a backup (replacing it would make stored logins unreadable)", path)
	}
	return key, nil
}

func localMachineKeyPath() (string, error) {
	base, err := os.UserConfigDir()
	if err != nil || strings.TrimSpace(base) == "" {
		base, err = os.UserHomeDir()
		if err != nil {
			return "", err
		}
	}
	dirName := "EveFlipper"
	if runtime.GOOS == "darwin" {
		dirName = "EVE Flipper"
	}
	return filepath.Join(base, dirName, "vault_machine.key"), nil
}
