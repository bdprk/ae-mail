//go:build js

package main

import (
	"context"

	"ae-mail/internal/store"
)

// openCache opens the browser's in-memory cache: there is no SQLite in a
// browser, but the same store API keeps mail, drafts and the outbox working
// for the tab session.
func (a *app) openCache() {
	cache, err := store.OpenMemory(context.Background())
	if err != nil {
		a.cacheErr = err.Error()
		return
	}
	a.store = cache
	a.cacheDir = "（浏览器内存）"
}
