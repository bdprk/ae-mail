//go:build !js

package main

import (
	"os"
	"path/filepath"

	"github.com/egoist/mygo"
)

// Desktop storage: the account list lives in accounts.json under the user data
// directory and passwords in the system secret store.

func (a *app) statePath() string {
	dir, err := mygo.App.Path(mygo.PathUserData)
	if err != nil || dir == "" {
		return ""
	}
	return filepath.Join(dir, "accounts.json")
}

func (a *app) loadState() {
	path := a.statePath()
	if path == "" {
		return
	}
	if a.loadStateFromPath(path) {
		a.applyTheme()
	}
}

func (a *app) loadStateFromPath(path string) bool {
	data, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	return a.loadStateFromData(data)
}

func (a *app) saveState() {
	path := a.statePath()
	if path == "" {
		return
	}
	_ = a.saveStateToPath(path)
}

func (a *app) saveStateToPath(path string) error {
	data, err := a.savedStateJSON()
	if err != nil {
		return err
	}
	return writeFileAtomic(path, data, 0o600)
}

func writeFileAtomic(path string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(path)+".*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Chmod(perm); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, path); err != nil {
		return err
	}
	cleanup = false
	return nil
}

func platformSecretGet(id string) (string, bool) {
	if data, err := mygo.Secrets.Get(id); err == nil {
		return string(data), true
	}
	return "", false
}

func platformSecretSet(id, secret string) {
	_ = mygo.Secrets.Set(id, []byte(secret))
}

func platformSecretDelete(id string) {
	_ = mygo.Secrets.Delete(id)
}
