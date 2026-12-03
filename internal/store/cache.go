// Package store persists privacy-limited state with atomic replacement.
// FEATURE: Local Persistence
package store

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"

	"github.com/gennaro-tedesco/gh-radar/internal/domain"
)

const cacheVersion = 3

type cacheEnvelope struct {
	Version int   `json:"version"`
	State   State `json:"state"`
}

func CachePath(account domain.Account) (string, error) {
	root, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256([]byte(account.Host + "\x00" + account.Login))
	namespace := hex.EncodeToString(sum[:12])
	return filepath.Join(root, "gh-radar", namespace, "state.json"), nil
}

func LoadCache(path string, account domain.Account) (State, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return State{}, err
	}
	var envelope cacheEnvelope
	if err := json.Unmarshal(data, &envelope); err != nil {
		return State{}, err
	}
	if envelope.Version != cacheVersion {
		return State{}, errors.New("unsupported cache version")
	}
	if envelope.State.Account.Host != account.Host || envelope.State.Account.Login != account.Login {
		return State{}, errors.New("cache account mismatch")
	}
	envelope.State.MigrateDismissed()
	return envelope.State, nil
}

func SaveCache(path string, state State) error {
	data, err := json.Marshal(cacheEnvelope{Version: cacheVersion, State: state})
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	file, err := os.CreateTemp(filepath.Dir(path), ".state-*")
	if err != nil {
		return err
	}
	temp := file.Name()
	defer os.Remove(temp)
	if err := file.Chmod(0o600); err != nil {
		file.Close()
		return err
	}
	if _, err := file.Write(data); err != nil {
		file.Close()
		return err
	}
	if err := file.Sync(); err != nil {
		file.Close()
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	return os.Rename(temp, path)
}
