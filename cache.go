package main

import (
	"context"
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"ae-mail/internal/mail"
	"ae-mail/internal/store"

	"github.com/egoist/mygo"
)

// openCache opens the local cache where accounts.json lives. A failure is not
// fatal: the app works as before, only without offline mail and search.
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

func (a *app) closeCache() {
	if a.store != nil {
		_ = a.store.Close()
		a.store = nil
	}
}

// update runs fn on the window's UI thread, or directly in tests and before
// the window exists.
func (a *app) update(fn func()) {
	if a.win == nil {
		fn()
		return
	}
	a.win.Update(fn)
}

func (a *app) refresh() {
	if a.win != nil {
		a.win.Invalidate()
	}
}

func messageFromCache(m store.CachedMessage) Message {
	out := fromMailSummary(m.AccountID, m.MessageSummary)
	out.Folder = m.Folder
	return out
}

func folderFromStore(f store.Folder) Folder {
	return Folder{
		ID:         f.ID,
		Name:       f.Name,
		Icon:       f.Icon,
		Unread:     f.Unread,
		Special:    f.Special,
		RemoteName: f.Remote,
	}
}

func storeFolder(f Folder) store.Folder {
	return store.Folder{
		ID:      f.ID,
		Name:    f.Name,
		Icon:    f.Icon,
		Remote:  f.RemoteName,
		Special: f.Special,
		Unread:  f.Unread,
	}
}

// cacheFolders stores the account's folder list and folders in memory.
func (a *app) cacheFolders(accountID string, folders []Folder) {
	if a.store == nil || accountID == "" {
		return
	}
	list := make([]store.Folder, 0, len(folders))
	for _, f := range folders {
		if f.ID == "starred" || f.ID == "drafts" || f.ID == "unified" {
			continue
		}
		list = append(list, storeFolder(f))
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = a.store.SaveFolders(ctx, accountID, list)
}

// applyCachedFolders shows the last known folders before the network answers.
func (a *app) applyCachedFolders(accountID string) bool {
	if a.store == nil || accountID == "" || accountID == "demo" {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	folders, err := a.store.Folders(ctx, accountID)
	if err != nil || len(folders) == 0 {
		return false
	}
	out := make([]Folder, 0, len(folders))
	for _, f := range folders {
		out = append(out, folderFromStore(f))
	}
	out = withStandardFolders(out)
	a.folders = a.withUnified(out)
	return true
}

// withStandardFolders adds the local-only views every account has and keeps
// the sidebar in a predictable order no matter what order the server lists.
func withStandardFolders(folders []Folder) []Folder {
	seen := make(map[string]bool, len(folders)+6)
	uniq := make([]Folder, 0, len(folders)+6)
	for _, f := range folders {
		if f.ID == "" || seen[f.ID] {
			continue
		}
		seen[f.ID] = true
		uniq = append(uniq, f)
	}
	standard := []Folder{
		{ID: "starred", Name: "星标邮件", Icon: "star"},
		{ID: "sent", Name: "已发送", Icon: "send"},
		{ID: "drafts", Name: "草稿", Icon: "file-text"},
		{ID: "archive", Name: "归档", Icon: "archive"},
		{ID: "junk", Name: "垃圾邮件", Icon: "circle-alert"},
		{ID: "trash", Name: "废纸篓", Icon: "trash-2"},
	}
	for _, f := range standard {
		if seen[f.ID] {
			continue
		}
		seen[f.ID] = true
		uniq = append(uniq, f)
	}
	sortFolders(uniq)
	return uniq
}

func folderRank(id string) int {
	switch id {
	case "unified":
		return 0
	case "inbox":
		return 1
	case "drafts":
		return 2
	case "sent":
		return 3
	case "archive":
		return 4
	case "junk":
		return 5
	case "trash":
		return 6
	case "starred":
		return 7
	}
	return 8
}

func sortFolders(folders []Folder) {
	sort.SliceStable(folders, func(i, j int) bool {
		return folderRank(folders[i].ID) < folderRank(folders[j].ID)
	})
}

// withUnified adds the all-accounts inbox when more than one real account is
// configured.
func (a *app) withUnified(folders []Folder) []Folder {
	if len(a.accounts) < 2 {
		return folders
	}
	real := 0
	for _, acc := range a.accounts {
		if acc.ID != "demo" {
			real++
		}
	}
	if real < 2 {
		return folders
	}
	unified := Folder{ID: "unified", Name: "所有收件箱", Icon: "inbox"}
	out := make([]Folder, 0, len(folders)+1)
	out = append(out, unified)
	return append(out, folders...)
}

// loadCachedMessages replaces the list with cached mail. It returns false when
// there is nothing cached to show.
func (a *app) loadCachedMessages(folderID string) bool {
	if a.store == nil {
		return false
	}
	acc := a.activeAccountValue()
	if acc == nil || acc.ID == "demo" {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()

	if folderID == "drafts" {
		drafts, err := a.store.Drafts(ctx, acc.ID)
		if err != nil {
			return false
		}
		a.messages = messagesFromDrafts(drafts)
		a.resetSelection()
		return len(a.messages) > 0
	}

	accountID := acc.ID
	lookup := folderID
	if folderID == "unified" {
		// Every account's inbox: no account filter, the inbox folder.
		accountID = ""
		lookup = ""
	}
	cached, err := a.store.Messages(ctx, accountID, lookup, 200)
	if err != nil {
		return false
	}
	out := make([]Message, 0, len(cached))
	for _, m := range cached {
		out = append(out, messageFromCache(m))
	}
	a.messages = out
	a.resetSelection()
	a.setFolderUnread(folderID, out)
	if folderID == "unified" {
		// The inbox badge stands for every account while the unified view is on.
		if n, err := a.store.CountUnread(ctx, ""); err == nil {
			for i := range a.folders {
				if a.folders[i].ID == "inbox" {
					a.folders[i].Unread = n
				}
			}
		}
	}
	return len(out) > 0
}

// setFolderUnread keeps the sidebar badge in step with the cached list, so an
// offline account still shows how much unread mail it has.
func (a *app) setFolderUnread(folderID string, msgs []Message) {
	if folderID == "" || folderID == "starred" || folderID == "unified" || folderID == "drafts" {
		return
	}
	n := 0
	for _, m := range msgs {
		if m.Unread {
			n++
		}
	}
	for i := range a.folders {
		if a.folders[i].ID == folderID {
			a.folders[i].Unread = n
			return
		}
	}
}

func (a *app) bumpFolderUnread(folderID string, delta int) {
	if folderID == "" || delta == 0 {
		return
	}
	for i := range a.folders {
		if a.folders[i].ID == folderID {
			n := a.folders[i].Unread + delta
			if n < 0 {
				n = 0
			}
			a.folders[i].Unread = n
			return
		}
	}
}

func messagesFromDrafts(drafts []store.Draft) []Message {
	out := make([]Message, 0, len(drafts))
	for _, d := range drafts {
		subject := strings.TrimSpace(d.Subject)
		if subject == "" {
			subject = "(无主题)"
		}
		out = append(out, Message{
			ID:        draftMessageID(d.ID),
			AccountID: d.AccountID,
			Folder:    "drafts",
			Subject:   subject,
			Preview:   draftPreview(d.Body),
			Body:      d.Body,
			To:        splitAddressList(d.To),
			Cc:        splitAddressList(d.Cc),
			Date:      d.UpdatedAt,
			Unread:    false,
		})
	}
	return out
}

func draftMessageID(id string) string { return "draft:" + id }

func isDraftMessage(m Message) bool { return strings.HasPrefix(m.ID, "draft:") }

func draftIDFromMessage(m Message) string { return strings.TrimPrefix(m.ID, "draft:") }

func draftPreview(body string) string {
	body = strings.TrimSpace(strings.ReplaceAll(body, "\r\n", "\n"))
	if i := strings.IndexByte(body, '\n'); i >= 0 {
		body = body[:i]
	}
	if len([]rune(body)) > 80 {
		return string([]rune(body)[:80])
	}
	return body
}

func splitAddressList(s string) []string {
	var out []string
	for _, part := range strings.Split(s, ",") {
		if part = strings.TrimSpace(part); part != "" {
			out = append(out, part)
		}
	}
	return out
}

func (a *app) resetSelection() {
	a.selected = 0
	if len(a.messages) == 0 {
		a.selected = -1
	}
}

// cacheSummaries writes synced headers and refreshes the visible list from the
// cache, so the list keeps the read state and bodies the cache knows.
func (a *app) cacheSummaries(accountID, folderID string, summaries []mail.MessageSummary) {
	if a.store == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := a.store.SaveSummaries(ctx, accountID, folderID, summaries); err != nil {
		return
	}
}

// ensureSearch runs a cache search when the query changed. It is called once
// per frame from the list, never from visibleMessages.
func (a *app) ensureSearch() {
	query := strings.TrimSpace(a.search)
	if query == a.searchScope {
		return
	}
	parsed := parseSearchQuery(query)
	seed := parsed.ftsSeedTerm()
	a.searchScope = query
	a.searchHits = nil
	a.searchHitsSeed = ""
	a.searching = seed != "" && a.isSearching()
	if !a.searching {
		return
	}
	go func(scope, ftsQuery string) {
		time.Sleep(160 * time.Millisecond)
		ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
		defer cancel()
		hits, err := a.store.Search(ctx, "", ftsQuery, 120)
		a.update(func() {
			if a.searchScope != scope {
				return
			}
			a.searching = false
			if err != nil {
				a.searchHits = nil
				a.searchHitsSeed = ""
				a.refresh()
				return
			}
			out := make([]Message, 0, len(hits))
			for _, hit := range hits {
				out = append(out, messageFromCache(hit))
			}
			a.searchHits = out
			a.searchHitsSeed = ftsQuery
			a.refresh()
		})
	}(query, seed)
}

// touchRead marks a message read locally and on the server, once.
func (a *app) touchRead(msg *Message) {
	if msg == nil || !msg.Unread || msg.AccountID == "demo" {
		return
	}
	if a.readDone {
		return
	}
	a.readDone = true
	msg.Unread = false
	a.bumpFolderUnread(a.folderFor(msg), -1)
	for i := range a.messages {
		if a.messages[i].ID == msg.ID && a.messages[i].AccountID == msg.AccountID {
			a.messages[i].Unread = false
		}
	}
	for i := range a.searchHits {
		if a.searchHits[i].ID == msg.ID && a.searchHits[i].AccountID == msg.AccountID {
			a.searchHits[i].Unread = false
		}
	}
	accountID, folder, uid := msg.AccountID, a.folderFor(msg), msg.UID
	if a.store != nil {
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			_ = a.store.SetSeen(ctx, accountID, folder, uid, true)
		}()
	}
	acc := a.accountByID(accountID)
	if acc == nil {
		return
	}
	secret := a.secretForAccount(acc)
	remote := a.remoteForFolder(folder)
	if secret == "" || remote == "" || uid == 0 {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		client, err := mail.Connect(ctx, toMailAccount(*acc), secret)
		if err != nil {
			return
		}
		defer client.Close()
		_ = client.SetFlag(ctx, remote, uid, "\\Seen", true)
	}()
}

// folderFor returns the folder a message came from. For a list that is the
// selected folder; search results carry their own.
func (a *app) folderFor(msg *Message) string {
	if msg != nil && msg.Folder != "" {
		return msg.Folder
	}
	if a.folder == "unified" {
		return "inbox"
	}
	return a.folder
}

func (a *app) remoteForFolder(folderID string) string {
	if folderID == "unified" {
		folderID = "inbox"
	}
	for _, f := range a.folders {
		if f.ID == folderID && f.RemoteName != "" {
			return f.RemoteName
		}
	}
	switch folderID {
	case "inbox", "":
		return "INBOX"
	case "sent":
		return "Sent"
	case "trash":
		return "Trash"
	case "archive":
		return "Archive"
	case "drafts":
		return "Drafts"
	}
	return folderID
}

// isStandardFolder reports whether a logical folder is one AE Mail creates on
// the server when it is missing.
func isStandardFolder(id string) bool {
	switch id {
	case "archive", "trash":
		return true
	}
	return false
}

// cacheStatus is the line the sidebar shows about the local cache.
func (a *app) cacheStatus() string {
	if a.cacheErr != "" {
		return "本地缓存不可用"
	}
	if a.store == nil {
		return ""
	}
	return fmt.Sprintf("本地缓存 %s", a.store.Dir())
}

func (a *app) isSearching() bool {
	return a.store != nil && a.activeAccount != "demo" && strings.TrimSpace(a.search) != ""
}

func (a *app) folderLabel(id string) string {
	switch id {
	case "inbox", "unified", "":
		return "收件箱"
	case "sent":
		return "已发送"
	case "trash":
		return "废纸篓"
	case "archive":
		return "归档"
	case "junk":
		return "垃圾邮件"
	case "drafts":
		return "草稿"
	case "starred":
		return "星标"
	}
	for _, f := range a.folders {
		if f.ID == id {
			return f.Name
		}
	}
	return id
}
