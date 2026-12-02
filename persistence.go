package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"time"

	"github.com/egoist/mygo"
)

type savedState struct {
	ActiveAccount           string    `json:"active_account"`
	ThemeMode               int       `json:"theme_mode"`
	Accounts                []Account `json:"accounts"`
	AutoLoadImages          *bool     `json:"auto_load_images,omitempty"`
	TrustedSenders          []string  `json:"trusted_senders,omitempty"`
	OAuthGoogleClientID     string    `json:"oauth_google_client_id,omitempty"`
	OAuthGoogleClientSecret string    `json:"oauth_google_client_secret,omitempty"`
	OAuthMicrosoftClientID  string    `json:"oauth_microsoft_client_id,omitempty"`
}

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
	var saved savedState
	if err := json.Unmarshal(data, &saved); err != nil {
		return false
	}
	// The theme belongs to the installation, not to an account: keep it
	// even when every account has been removed and onboarding is shown.
	a.themeMode = saved.ThemeMode
	a.oauthGoogleID = saved.OAuthGoogleClientID
	a.oauthGoogleSecret = saved.OAuthGoogleClientSecret
	a.oauthMicrosoftID = saved.OAuthMicrosoftClientID
	if saved.AutoLoadImages != nil {
		a.autoLoadImages = *saved.AutoLoadImages
	}
	a.trustedSenders = make(map[string]bool, len(saved.TrustedSenders))
	for _, sender := range saved.TrustedSenders {
		if key := normalizeSenderEmail(sender); key != "" {
			a.trustedSenders[key] = true
		}
	}
	if len(saved.Accounts) == 0 {
		return true
	}
	a.accounts = saved.Accounts
	a.setup = nil
	a.activeAccount = saved.ActiveAccount
	if a.activeAccount == "" {
		a.activeAccount = a.accounts[0].ID
	}
	a.folders = defaultFolders()
	a.messages = nil
	a.selected = -1
	a.status = "正在加载…"
	for _, acc := range a.accounts {
		if acc.ID == "demo" {
			continue
		}
		if secret, err := mygo.Secrets.Get("account:" + acc.ID); err == nil {
			a.secrets[acc.ID] = string(secret)
		}
	}
	return true
}

// applyTheme switches the UI palette to the saved preference. It is shared by
// startup and the settings page so the two can never disagree.
func (a *app) applyTheme() {
	switch a.themeMode {
	case 1:
		mygo.Theme.SetSource(mygo.ThemeLight)
	case 2:
		mygo.Theme.SetSource(mygo.ThemeDark)
	default:
		mygo.Theme.SetSource(mygo.ThemeSystem)
	}
}

func (a *app) saveState() {
	path := a.statePath()
	if path == "" {
		return
	}
	_ = a.saveStateToPath(path)
}

func (a *app) saveStateToPath(path string) error {
	trusted := make([]string, 0, len(a.trustedSenders))
	seenTrusted := make(map[string]bool, len(a.trustedSenders))
	for sender, ok := range a.trustedSenders {
		if !ok {
			continue
		}
		key := normalizeSenderEmail(sender)
		if key != "" && !seenTrusted[key] {
			seenTrusted[key] = true
			trusted = append(trusted, key)
		}
	}
	sort.Strings(trusted)

	data, err := json.MarshalIndent(savedState{
		ActiveAccount:           a.activeAccount,
		ThemeMode:               a.themeMode,
		Accounts:                a.accounts,
		AutoLoadImages:          &a.autoLoadImages,
		TrustedSenders:          trusted,
		OAuthGoogleClientID:     a.oauthGoogleID,
		OAuthGoogleClientSecret: a.oauthGoogleSecret,
		OAuthMicrosoftClientID:  a.oauthMicrosoftID,
	}, "", "  ")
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

func (a *app) rememberSecret(accountID, secret string) {
	if accountID == "" || secret == "" {
		return
	}
	a.secrets[accountID] = secret
	_ = mygo.Secrets.Set("account:"+accountID, []byte(secret))
}

func (a *app) syncAfterLoad() {
	a.win.Update(func() { a.openCache() })
	a.win.Update(func() {
		if a.activeAccount != "" && a.activeAccount != "demo" {
			a.applyCachedFolders(a.activeAccount)
			// Show whatever the cache has before the network answers, even when
			// the folder list itself was never stored.
			a.loadCachedMessages(a.folder)
		}
	})
	a.refreshOutboxCount()
	if a.activeAccount == "" || a.activeAccount == "demo" {
		return
	}
	a.sync()
	a.retryOutbox()
	a.startAutoSync()
}

// startAutoSync checks the inbox in the background so new mail shows up
// without pressing refresh.
func (a *app) startAutoSync() {
	if a.autoSyncOn || a.activeAccount == "" || a.activeAccount == "demo" {
		return
	}
	a.autoSyncOn = true
	go func() {
		ticker := time.NewTicker(3 * time.Minute)
		defer ticker.Stop()
		for range ticker.C {
			if a.win == nil {
				continue
			}
			a.win.Update(func() {
				if a.setup != nil || a.syncing {
					return
				}
				a.sync()
			})
		}
	}()
}

func defaultFolders() []Folder {
	return []Folder{
		{ID: "inbox", Name: "收件箱", Icon: "inbox", Special: "inbox"},
		{ID: "drafts", Name: "草稿", Icon: "file-text", Special: "drafts"},
		{ID: "sent", Name: "已发送", Icon: "send", Special: "sent"},
		{ID: "archive", Name: "归档", Icon: "archive", Special: "archive"},
		{ID: "junk", Name: "垃圾邮件", Icon: "circle-alert", Special: "junk"},
		{ID: "trash", Name: "废纸篓", Icon: "trash-2", Special: "trash"},
		{ID: "starred", Name: "星标邮件", Icon: "star", Special: "starred"},
	}
}
