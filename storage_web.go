//go:build js

package main

import (
	"errors"
	"syscall/js"
)

// Web storage: accounts and preferences live in localStorage, passwords in
// sessionStorage so they are gone when the tab closes, matching how the admin
// panel keeps its own credentials.

const (
	stateStorageKey     = "aemail.state"
	secretStoragePrefix = "aemail.secret:"
)

func (a *app) statePath() string { return "" }

func (a *app) loadState() {
	value, ok := webStorageGet("localStorage", stateStorageKey)
	if !ok {
		return
	}
	if a.loadStateFromData([]byte(value)) {
		a.applyTheme()
	}
}

func (a *app) loadStateFromPath(path string) bool { return false }

func (a *app) saveState() {
	data, err := a.savedStateJSON()
	if err != nil {
		return
	}
	webStorageSet("localStorage", stateStorageKey, string(data))
}

func (a *app) saveStateToPath(path string) error {
	return errors.New("web: state is saved in localStorage")
}

func platformSecretGet(id string) (string, bool) {
	return webStorageGet("sessionStorage", secretStoragePrefix+id)
}

func platformSecretSet(id, secret string) {
	webStorageSet("sessionStorage", secretStoragePrefix+id, secret)
}

func platformSecretDelete(id string) {
	webStorageRemove("sessionStorage", secretStoragePrefix+id)
}

// platformBaseURL is the origin the page is served from; the JMAP endpoint
// lives at /jmap/ on the same origin.
func platformBaseURL() string {
	location := js.Global().Get("location")
	if location.IsUndefined() || location.IsNull() {
		return ""
	}
	return location.Get("origin").String()
}

func webStorageGet(kind, key string) (string, bool) {
	storage := js.Global().Get(kind)
	if storage.IsUndefined() || storage.IsNull() {
		return "", false
	}
	value := storage.Call("getItem", key)
	if value.IsNull() || value.IsUndefined() {
		return "", false
	}
	return value.String(), true
}

func webStorageSet(kind, key, value string) {
	storage := js.Global().Get(kind)
	if storage.IsUndefined() || storage.IsNull() {
		return
	}
	storage.Call("setItem", key, value)
}

func webStorageRemove(kind, key string) {
	storage := js.Global().Get(kind)
	if storage.IsUndefined() || storage.IsNull() {
		return
	}
	storage.Call("removeItem", key)
}
