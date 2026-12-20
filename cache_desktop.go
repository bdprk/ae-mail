//go:build !js

package main

import (
	"context"
	"path/filepath"

	"ae-mail/internal/store"

	"github.com/egoist/mygo"
)

// openCache opens the local SQLite cache where accounts.json lives. A failure
// is not fatal: the app works as before, only without offline mail and search.
func (a *app) openCache() {
	dir, err := mygo.App.Path(mygo.PathUserData)
	if err != nil {
		a.cacheErr = err.Error()
		return
	}
	cache, err := store.Open(context.Background(), filepath.Join(dir, "cache"))
	if err != nil {
		a.cacheErr = err.Error()
		return
	}
	a.store = cache
	a.cacheDir = cache.Dir()
}
