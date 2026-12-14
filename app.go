package main

import (
	"context"
	"fmt"
	"os"
	"sort"
	"strings"
	"time"

	"ae-mail/internal/mail"
	"ae-mail/internal/oauth"
	"ae-mail/internal/store"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

type app struct {
	win    *mygo.Window
	closed bool

	accounts      []Account
	activeAccount string
	folders       []Folder
	folder        string

	messages    []Message
	selected    int
	selectedIDs ui.Selection[string]
	list        ui.ListState

	search         string
	filter         int
	lastSearch     string
	lastFilter     int
	focusSearch    bool
	threadView     bool
	threadFocusID  string
	threadAnchorID string

	sidebarWidth float32
	listWidth    float32
	showSidebar  bool
	chrome       windowChrome

	setup       *setupState
	compose     *composeState
	composeWin  *mygo.Window
	settings    bool
	accountMenu bool
	themeMode   int

	syncing            bool
	status             string
	err                string
	authHint           *mail.AuthHint
	authHintAccount    string
	oauthGoogleID      string
	oauthGoogleSecret  string
	oauthMicrosoftID   string
	secrets            map[string]string
	oauthTokens        map[string]*oauth.Tokens
	loadingBody        map[string]bool
	loadingAttachments map[string]bool
	bodyErr            map[string]string
	readCursor         string
	readDone           bool
	richBody           bool
	richDoc            *readerDocument
	remoteImages       map[string]bool
	remoteHTML         map[string]string
	loadingRemote      map[string]bool
	remoteFailed       map[string]bool
	autoLoadImages     bool
	trustedSenders     map[string]bool
	quickReply         string
	quickReplyFor      string
	quickReplyBusy     bool
	quickReplyErr      string

	store               *store.Store
	pool                *mail.Pool
	syncTrack           *syncTracker
	cacheDir            string
	cacheErr            string
	searchHits          []Message
	searchHitsSeed      string
	searchScope         string
	searching           bool
	remoteSearchHits    []Message
	remoteSearchScope   string
	remoteSearchOffset  int
	remoteSearchHasMore bool
	remoteSearching     bool
	remoteSearchErr     string
	threadExpanded      map[string]bool
	snoozedIDs          map[string]time.Time
	showSnoozed         bool
	snoozeTickerOn      bool
	newTrustedSender    string
	sigSavedAccount     string
	undo                *undoAction
	showUndo            bool
	sendUndo            *sendUndo
	showSendUndo        bool
	outboxCount         int
	retryingOutbox      bool
	autoSyncOn          bool
	updateStatus        string
	updateChecking      bool
	pendingUpdate       *mygo.Update
	installingUpdate    bool
}

func newApp() *app {
	a := &app{
		accounts:           nil,
		activeAccount:      "",
		folders:            defaultFolders(),
		folder:             "inbox",
		messages:           nil,
		selected:           -1,
		sidebarWidth:       216,
		listWidth:          336,
		showSidebar:        true,
		themeMode:          1,
		status:             "未连接",
		secrets:            map[string]string{},
		pool:               mail.NewPool(3),
		syncTrack:          newSyncTracker(),
		oauthTokens:        map[string]*oauth.Tokens{},
		loadingBody:        map[string]bool{},
		loadingAttachments: map[string]bool{},
		bodyErr:            map[string]string{},
		richBody:           true,
		threadView:         true,
		remoteImages:       map[string]bool{},
		remoteHTML:         map[string]string{},
		loadingRemote:      map[string]bool{},
		remoteFailed:       map[string]bool{},
		autoLoadImages:     true,
		trustedSenders:     map[string]bool{},
		threadExpanded:     map[string]bool{},
		snoozedIDs:         map[string]time.Time{},
	}
	a.list.Selected = &a.selected
	a.list.Selection = &a.selectedIDs
	// A right-click opens the row's menu without taking the bulk choice away.
	a.list.MenuKeepsSelection = true
	if os.Getenv("AE_DEMO") != "" {
		a.accounts = demoAccounts()
		a.activeAccount = "demo"
		a.folders = demoFolders()
		a.messages = demoMessages()
		a.selected = 0
		a.status = "已同步"
	} else {
		a.setup = newSetupState()
	}
	return a
}

func (a *app) activeAccountValue() *Account {
	for i := range a.accounts {
		if a.accounts[i].ID == a.activeAccount {
			return &a.accounts[i]
		}
	}
	if len(a.accounts) > 0 {
		return &a.accounts[0]
	}
	return nil
}

func (a *app) accountTitle() string {
	if acc := a.activeAccountValue(); acc != nil {
		return acc.Email
	}
	return "未添加账户"
}

func (a *app) view(c *ui.Context) {
	t := aeTheme(c.Theme().Dark)
	c.SetTheme(t)

	if a.setup != nil {
		a.setupView(c)
	} else {
		a.mainView(c)
	}
}

func (a *app) mainView(c *ui.Context) {
	if a.win != nil {
		a.handleShortcuts(c)
		a.fitPanes()
	}
	// The sidebar runs the full height of the window; the caption strip sits
	// over the content panes only, so the app keeps a single layer and no
	// title bar.
	ui.Split(c, &a.sidebarWidth, func() { a.sidebarView(c) }, func() {
		ui.Column(c).Fill().Children(func() {
			if a.win != nil {
				a.windowControls(c, a.win)
			} else {
				// Tests and screenshots have no window to drive.
				a.windowControlStrip(c, a.chrome)
			}
			if a.err != "" {
				a.errorBanner(c)
			}
			ui.Split(c, &a.listWidth, func() { a.messageListView(c) }, func() { a.readingView(c) }).Grow(1)
		})
	}).Fill()
}

// fitPanes keeps the reading pane wide enough on a small window by trimming
// the two navigation panes before the reader has to squeeze.
func (a *app) fitPanes() {
	width, _ := a.win.Size()
	if width < 1000 && a.sidebarWidth > 176 {
		a.sidebarWidth = 176
	}
	if width < 900 && a.listWidth > 280 {
		a.listWidth = 280
	}
}

func (a *app) errorBanner(c *ui.Context) {
	t := c.Theme()
	hint := a.authHint
	if hint != nil && !strings.Contains(a.err, hint.Summary) {
		// Another message replaced the failure the hint was written for.
		hint = nil
	}
	bg := ui.Hex("#FDF4F2")
	if t.Dark {
		bg = ui.Hex("#2A1512")
	}
	banner := ui.Column(c).Padding(8, 16).Gap(4).Background(bg).BorderWidth(0, 0, 1, 0).BorderColor(t.Border)
	banner.Children(func() {
		ui.Row(c).Gap(12).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, icon("circle-alert")).FontSize(14).TextColor(t.Danger)
			ui.Text(c, a.err).FontSize(12).TextColor(t.Danger).Grow(1).Wrap()
			if hint != nil && hint.Link != "" {
				uiQuietButtonTone(c, hint.LinkLabel, t.Danger, func() {
					_ = mygo.Shell.OpenExternal(hint.Link)
				})
			}
			if hint != nil && a.authHintAccount != "" {
				uiQuietButtonTone(c, "重新登录", t.Danger, func() {
					a.beginReauth(a.authHintAccount)
				})
			}
			uiQuietButtonTone(c, "知道了", t.TextMuted, func() {
				a.err = ""
				a.authHint = nil
				a.authHintAccount = ""
			})
		})
		if hint != nil {
			for i, step := range hint.Steps {
				ui.Text(c, fmt.Sprintf("%d. %s", i+1, step)).FontSize(12).TextColor(t.TextMuted).Padding(24, 0, 0, 0).Wrap()
			}
		}
	})
	enterPose(c, banner, a.err, 4)
}

func (a *app) handleShortcuts(c *ui.Context) {
	if c.Shortcut(ui.Cmd, ui.KeyN) {
		a.openCompose()
	}
	if c.Shortcut(ui.Cmd, ui.KeyR) {
		a.sync()
	}
	if c.Shortcut(0, ui.KeyJ) {
		a.moveSelection(1)
	}
	if c.Shortcut(0, ui.KeyK) {
		a.moveSelection(-1)
	}
	if c.Shortcut(0, ui.KeyC) {
		a.openCompose()
	}
	if c.Shortcut(0, ui.KeyS) {
		if msg := a.selectedMessage(); msg != nil {
			a.toggleStarByID(msg.ID)
		}
	}
	if c.Shortcut(0, ui.KeyR) {
		if msg := a.selectedMessage(); msg != nil {
			a.openReply(msg, false)
		}
	}
	if c.Shortcut(0, ui.KeyA) {
		if msg := a.selectedMessage(); msg != nil {
			a.openReply(msg, true)
		}
	}
	if c.Shortcut(0, ui.KeyF) {
		if msg := a.selectedMessage(); msg != nil {
			a.openForward(msg)
		}
	}
	if c.Shortcut(0, ui.KeyE) {
		if msg := a.selectedMessage(); msg != nil {
			a.moveMessage(msg, "archive")
		}
	}
	if c.Shortcut(ui.Shift, ui.Key3) {
		if msg := a.selectedMessage(); msg != nil {
			a.moveMessage(msg, "trash")
		}
	}
	if c.Shortcut(0, ui.KeySlash) || c.Shortcut(ui.Cmd, ui.KeyF) {
		a.focusSearch = true
		a.refresh()
	}
	if c.Shortcut(0, ui.KeyU) || c.Shortcut(ui.Cmd|ui.Shift, ui.KeyU) {
		if msg := a.selectedMessage(); msg != nil {
			a.setSeenByID(msg, msg.Unread)
		}
	}
	if c.Shortcut(ui.Cmd|ui.Shift, ui.KeyA) {
		if msg := a.selectedMessage(); msg != nil {
			a.moveMessage(msg, "archive")
		}
	}
	if c.Shortcut(ui.Cmd|ui.Shift, ui.KeyD) {
		if msg := a.selectedMessage(); msg != nil {
			a.moveMessage(msg, "trash")
		}
	}
	if strings.TrimSpace(a.search) != "" && c.Shortcut(0, ui.KeyEscape) {
		a.clearSearch()
	}
}

func (a *app) clearSearch() {
	a.search = ""
	a.searchScope = ""
	a.searchHits = nil
	a.searchHitsSeed = ""
	a.searching = false
	a.selected = 0
	a.selectedIDs.Clear()
}

func (a *app) sidebarView(c *ui.Context) {
	t := c.Theme()
	ui.Column(c).Fill().Background(uiSidebarSurface(t)).BorderWidth(0, 1, 0, 0).BorderColor(t.Border).DragWindow().Children(func() {
		ui.Box(c).Padding(16, 16, 10, 16).Children(func() {
			ui.Row(c).Gap(12).AlignItems(ui.Center).Children(func() {
				ui.Image(c, logoBitmap).Size(24, 24).Radius(8)
				ui.Text(c, "AE Mail").FontSize(14).FontWeight(600).Grow(1)
			})
		})
		ui.Box(c).Padding(0, 16, 12, 16).Children(func() {
			search := ui.SearchField(c, &a.search).FillWidth().Placeholder("搜索邮件")
			if a.focusSearch {
				search.AutoFocus()
				a.focusSearch = false
			}
		})
		ui.Box(c).Padding(0, 16, 16, 16).Children(func() {
			ui.PrimaryButton(c, "").FillWidth().Height(40).Radius(12).
				Justify(ui.Center).AlignItems(ui.Center).Gap(8).Label("写邮件").Children(func() {
				ui.Icon(c, icon("pen-line")).FontSize(15)
				ui.Text(c, "写邮件").FontSize(14).FontWeight(600).SingleLine()
			}).OnClick(a.openCompose)
		})
		a.accountHeader(c)
		ui.Box(c).Padding(12, 12, 4, 12).Children(func() {
			ui.Text(c, "邮箱").FontSize(12).FontWeight(500).TextColor(t.TextMuted)
		})
		a.foldersView(c)

		if a.outboxCount > 0 {
			ui.Row(c).Padding(4, 12, 0, 12).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Icon(c, icon("send")).FontSize(14).TextColor(t.TextMuted)
				ui.Text(c, fmt.Sprintf("发件箱 %d 封待发送", a.outboxCount)).FontSize(12).TextColor(t.TextMuted).Grow(1).SingleLine()
				uiQuietButton(c, "重试", a.retryOutbox)
			})
		}
		ui.Divider(c)
		ui.Row(c).Padding(12, 12).Gap(8).AlignItems(ui.Center).Children(func() {
			dot := t.TextMuted
			if strings.HasPrefix(a.status, "已") || strings.HasPrefix(a.status, "刚刚") {
				dot = t.Success
			}
			if a.syncing {
				dot = t.Warning
			}
			dotEl := ui.Box(c).Size(6, 6).Radius(3)
			dotEl.Background(dotEl.AnimateColor("status-dot", dot, motionAnim(motionStandard)))
			text := a.status
			if a.syncing {
				text = "正在同步…"
			}
			enterPose(c, ui.Text(c, text).FontSize(12).TextColor(t.TextMuted).Grow(1), text, 2)
			sync := ui.ButtonBase(c).Label("同步").Tooltip("同步邮件").Width(28).Height(28).Center().Radius(8)
			syncBg := ui.Transparent
			if sync.Hovered() {
				syncBg = t.SurfaceHover
			}
			sync.Background(sync.AnimateColor("status-sync-bg", syncBg, motionAnim(motionFast))).Children(func() {
				spin := ui.Icon(c, icon("refresh-cw")).FontSize(15).TextColor(t.TextMuted)
				if a.syncing {
					spin.Rotate(spin.Loop("sync-spin", time.Second, ui.Linear) * 360)
				}
			})
			if sync.Clicked() {
				a.sync()
			}
			uiIconButton(c, "settings", "账户设置", a.openSettings)
		})
	})
}

// foldersView draws the mailboxes with one selection pill that travels
// between them, rather than each row painting its own highlight.
func (a *app) foldersView(c *ui.Context) {
	t := c.Theme()
	const rowH, gap float32 = 34, 2
	list := ui.Column(c).FillWidth().Grow(1).Gap(gap).Focusable().Role(ui.RoleTree).Label("邮箱")
	if list.Shortcut(0, ui.KeyDown) {
		a.stepFolder(1)
	}
	if list.Shortcut(0, ui.KeyUp) {
		a.stepFolder(-1)
	}
	if list.Shortcut(0, ui.KeyHome) {
		a.chooseFolderIndex(0)
	}
	if list.Shortcut(0, ui.KeyEnd) {
		a.chooseFolderIndex(len(a.folders) - 1)
	}

	chosen := 0
	for i := range a.folders {
		if a.folders[i].ID == a.folder {
			chosen = i
		}
	}
	top := list.AnimateTo("folder-pill", float32(chosen)*(rowH+gap), motionExpandAnim())
	stretch := pillStretch(list.Velocity("folder-pill"), 6)
	pillColor := uiAccentSoft(t)
	list.Children(func() {
		ui.Box(c).Absolute().Left(0).Right(0).Top(top).Height(rowH + stretch).Radius(8).
			Background(pillColor).ZIndex(0)
		for _, f := range a.folders {
			f := f
			selected := f.ID == a.folder
			row := ui.ButtonBase(c).Label(f.Name).FillWidth().Height(rowH).Padding(0, 12).
				Radius(8).Gap(12).AlignItems(ui.Center).ZIndex(1).Role(ui.RoleTreeItem).TabStop(false)
			if row.Shortcut(0, ui.KeyDown) {
				a.stepFolder(1)
			}
			if row.Shortcut(0, ui.KeyUp) {
				a.stepFolder(-1)
			}
			bg := ui.Transparent
			if !selected && row.Hovered() {
				bg = t.SurfaceHover
			}
			row.Background(row.AnimateColor("folder-row-bg", bg, motionAnim(motionFast)))
			fg := t.TextMuted
			if selected {
				fg = t.Accent
			} else if row.Hovered() {
				fg = t.Text
			}
			row.Children(func() {
				ui.Icon(c, icon(f.Icon)).FontSize(16).TextColor(fg)
				text := ui.Text(c, f.Name).FontSize(14).TextColor(fg).Grow(1).SingleLine()
				if selected {
					text.FontWeight(600)
				}
				if f.Unread > 0 {
					uiCountBadge(c, fmt.Sprint(f.Unread), false)
				}
			})
			if row.Clicked() {
				a.chooseFolder(f.ID)
			}
		}
	})
}

// chooseFolder shows another mailbox, as a click on it does.
func (a *app) chooseFolder(id string) {
	if id == a.folder {
		return
	}
	a.folder = id
	a.onFolderChanged()
	a.refresh()
}

func (a *app) chooseFolderIndex(i int) {
	if i < 0 || i >= len(a.folders) {
		return
	}
	a.chooseFolder(a.folders[i].ID)
}

// stepFolder moves the choice by d mailboxes, as the arrows do.
func (a *app) stepFolder(d int) {
	if len(a.folders) == 0 {
		return
	}
	chosen := 0
	for i := range a.folders {
		if a.folders[i].ID == a.folder {
			chosen = i
		}
	}
	chosen = max(0, min(chosen+d, len(a.folders)-1))
	a.chooseFolderIndex(chosen)
}

func (a *app) accountHeader(c *ui.Context) {
	t := c.Theme()
	acc := a.activeAccountValue()
	name := "添加账户"
	email := "连接你的邮箱"
	if acc != nil {
		name = acc.Name
		email = acc.Email
	}
	m := ui.MenuBase(c, &a.accountMenu)
	trigger := m.Trigger.FillWidth().Padding(8, 12).Gap(12).AlignItems(ui.Center).Radius(12)
	if trigger.Hovered() {
		trigger.Background(t.SurfaceHover)
	}
	trigger.Children(func() {
		uiAvatar(c, name, 32, false)
		ui.Column(c).Grow(1).Gap(4).Children(func() {
			ui.Text(c, name).FontSize(14).FontWeight(600).SingleLine()
			ui.Text(c, email).FontSize(12).TextColor(t.TextMuted).SingleLine()
		})
		ui.Icon(c, icon("chevron-down")).FontSize(14).TextColor(t.TextMuted)
	})
	m.Popup(func(panel ui.Element) {
		panel.Width(256).Padding(6).Radius(12).Background(t.Surface).Border(1, t.Border)
		for _, account := range a.accounts {
			item := m.RadioItem(account.ID == a.activeAccount).Padding(8, 12).Radius(8)
			if item.Highlighted() {
				item.Background(t.SurfaceHover)
			}
			item.Children(func() {
				ui.Text(c, account.Email).FontSize(14).SingleLine()
			})
			if item.Clicked() {
				a.switchAccount(account.ID)
			}
		}
		item := m.Item().Padding(8, 12).Radius(8)
		if item.Highlighted() {
			item.Background(t.SurfaceHover)
		}
		item.Children(func() {
			ui.Text(c, "添加账户…").FontSize(14)
		})
		if item.Clicked() {
			a.openAddAccount()
		}
	})
}

func (a *app) switchAccount(id string) {
	if id == a.activeAccount {
		return
	}
	a.activeAccount = id
	a.folder = "inbox"
	a.selected = 0
	a.selectedIDs.Clear()
	a.err = ""
	a.saveState()
	if id == "demo" {
		a.folders = demoFolders()
		a.messages = demoMessages()
		a.status = "已同步"
		a.win.Invalidate()
		return
	}
	a.folders = defaultFolders()
	a.messages = nil
	a.status = "正在加载…"
	a.win.Invalidate()
	if a.applyCachedFolders(id) {
		a.loadCachedMessages(a.folder)
		a.status = "正在同步…"
	}
	go a.sync()
}

func (a *app) visibleMessages() []Message {
	folder := a.folder
	demo := a.activeAccountValue() != nil && a.activeAccountValue().ID == "demo"
	rawQuery := strings.TrimSpace(a.search)
	parsed := parseSearchQuery(rawQuery)
	source, usingSearchHits := a.searchSource(rawQuery, parsed)
	ftsSeed := ""
	if usingSearchHits {
		ftsSeed = a.searchHitsSeed
	}

	var out []Message
	for _, m := range source {
		if !usingSearchHits && demo && !matchesDemoFolder(m, folder) {
			continue
		}
		if !matchesFilterChip(m, a.filter) {
			continue
		}
		if rawQuery != "" && !matchesSearchQueryWithFTS(m, parsed, ftsSeed) {
			continue
		}
		out = append(out, m)
	}
	return out
}

func (a *app) searchSource(rawQuery string, parsed searchQuery) ([]Message, bool) {
	if rawQuery != "" && a.isSearching() {
		// Search runs in SQLite over every cached folder of every account.
		// Queries without any FTS5-indexable terms (e.g. "is:unread
		// has:attachment") cannot be matched directly by FTS5, so fall back to
		// filtering the active list when searchHits is empty.
		if len(a.searchHits) > 0 || parsed.ftsSeedTerm() != "" {
			return a.searchHits, true
		}
	}
	return a.messages, false
}

func matchesDemoFolder(m Message, folder string) bool {
	switch folder {
	case "starred":
		return m.Starred
	case "drafts":
		return m.Folder == "drafts"
	case "inbox", "unified", "":
		return m.Folder != "drafts"
	default:
		return m.Folder == folder
	}
}

func matchesFilterChip(m Message, filter int) bool {
	switch filter {
	case 1:
		return m.Unread
	case 2:
		return m.Starred
	case 3:
		return m.HasFiles
	default:
		return true
	}
}

func (a *app) selectedMessage() *Message {
	msgs := a.displayedMessages()
	if a.selected < 0 || a.selected >= len(msgs) {
		return nil
	}
	return &msgs[a.selected]
}

func (a *app) moveSelection(delta int) {
	msgs := a.displayedMessages()
	if len(msgs) == 0 {
		return
	}
	next := a.selected + delta
	if next < 0 {
		next = 0
	}
	if next >= len(msgs) {
		next = len(msgs) - 1
	}
	a.selected = next
	a.list.Choose(next)
	a.list.ScrollIntoView(next)
	a.refresh()
}

func (a *app) toggleStar(i int) {
	msgs := a.displayedMessages()
	if i < 0 || i >= len(msgs) {
		return
	}
	id := msgs[i].ID
	for j := range a.messages {
		if a.messages[j].ID == id {
			a.messages[j].Starred = !a.messages[j].Starred
			return
		}
	}
}

func formatListTime(t time.Time) string {
	// Headers carry the sender's zone (GitHub writes -0800, some servers
	// write UTC). Show the reader's wall clock, and compare calendar days in
	// that same zone.
	t = t.In(time.Local)
	now := time.Now()
	if t.Year() == now.Year() && t.Month() == now.Month() && t.Day() == now.Day() {
		return t.Format("15:04")
	}
	if t.Year() == now.Year() {
		return t.Format("1月2日")
	}
	return t.Format("2006/1/2")
}

func formatFullTime(t time.Time) string {
	return t.In(time.Local).Format("2006年1月2日 15:04")
}

func (a *app) withIMAP(ctx context.Context, acc Account, secret string, fn func(*mail.Client) error) error {
	if a.pool == nil {
		a.pool = mail.NewPool(3)
	}
	return a.pool.Do(ctx, toMailAccount(acc), secret, fn)
}

func (a *app) sync() {
	if a.syncing {
		return
	}
	acc := a.activeAccountValue()
	if acc == nil {
		return
	}
	if acc.ID == "demo" {
		a.syncing = true
		a.status = "正在同步…"
		a.win.Invalidate()
		go func() {
			time.Sleep(900 * time.Millisecond)
			a.win.Update(func() {
				a.syncing = false
				a.status = "刚刚同步"
			})
		}()
		return
	}
	if a.folder == "unified" {
		// Every account's inbox is on screen; refresh them together.
		a.syncUnified()
		return
	}
	secret := a.secretForAccount(acc)
	if secret == "" {
		a.setReauthNeeded(*acc)
		return
	}
	a.syncing = true
	a.status = "正在同步…"
	a.err = ""
	a.win.Invalidate()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
		defer cancel()
		var folders []mail.Folder
		err := a.withIMAP(ctx, *acc, secret, func(client *mail.Client) error {
			var listErr error
			folders, listErr = client.ListFolders(ctx)
			return listErr
		})
		if err != nil {
			a.win.Update(func() {
				a.syncing = false
				a.status = "同步失败"
				a.setSyncError(*acc, err)
			})
			return
		}
		remote := "INBOX"
		for _, f := range folders {
			if f.SpecialUse == mail.SpecialUseInbox {
				remote = f.Name
				break
			}
		}
		outMessages, freshCount, err := a.syncFolderDelta(ctx, *acc, secret, "inbox", remote, 100)
		if err != nil {
			a.win.Update(func() {
				a.syncing = false
				a.status = "同步失败"
				a.setSyncError(*acc, err)
			})
			return
		}
		outFolders := make([]Folder, 0, len(folders))
		for _, f := range folders {
			outFolders = append(outFolders, fromMailFolder(f))
		}
		a.cacheFolders(acc.ID, outFolders)
		a.win.Update(func() {
			oldCount := len(a.messages)
			a.syncing = false
			a.status = "刚刚同步"
			a.folders = a.withUnified(withStandardFolders(outFolders))
			if a.folder == "inbox" || a.folder == "" {
				a.messages = outMessages
			}
			if a.selected >= len(a.messages) {
				a.selected = len(a.messages) - 1
			}
			if a.selected < 0 && len(a.messages) > 0 {
				a.selected = 0
			}
			if freshCount > 0 && oldCount > 0 && a.folder == "inbox" {
				_ = mygo.NewNotification(mygo.NotificationOptions{
					Title: "AE Mail",
					Body:  fmt.Sprintf("收到 %d 封新邮件", freshCount),
				}).Show()
			}
		})
		a.retryOutbox()
	}()
}

func (a *app) onFolderChanged() {
	a.selectedIDs.Clear()
	acc := a.activeAccountValue()
	if acc == nil {
		return
	}
	a.selected = 0
	if acc.ID == "demo" {
		a.messages = demoMessages()
		a.refresh()
		return
	}
	switch a.folder {
	case "drafts", "starred":
		// Local views: drafts live in the cache, starred spans every folder.
		a.loadCachedMessages(a.folder)
		a.status = "本地缓存"
		a.refresh()
		return
	case "unified":
		a.loadCachedMessages("unified")
		a.status = "本地缓存"
		a.refresh()
		go a.syncUnified()
		return
	}
	// Show what we have on disk, then refresh from the server.
	if a.loadCachedMessages(a.folder) {
		a.refresh()
	}
	go a.loadFolder(a.folder)
}

func (a *app) loadFolder(folderID string) {
	acc := a.activeAccountValue()
	if acc == nil || acc.ID == "demo" {
		return
	}
	switch folderID {
	case "drafts", "starred", "unified":
		return
	}
	if strings.HasPrefix(folderID, "label-") {
		a.win.Update(func() {
			a.messages = nil
			a.selected = -1
			a.status = "标签尚未同步"
		})
		return
	}
	secret := a.secretForAccount(acc)
	if secret == "" {
		a.win.Update(func() { a.setReauthNeeded(*acc) })
		return
	}
	a.win.Update(func() {
		a.syncing = true
		a.status = "正在加载…"
		a.err = ""
	})
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	remote := a.remoteForFolder(folderID)
	out, _, err := a.syncFolderDelta(ctx, *acc, secret, folderID, remote, 100)
	if err != nil {
		a.win.Update(func() {
			a.syncing = false
			a.status = "加载失败"
			a.setSyncError(*acc, err)
		})
		return
	}
	a.win.Update(func() {
		a.syncing = false
		a.status = "刚刚同步"
		if a.folder != folderID {
			return
		}
		a.messages = out
		a.selected = 0
		if len(out) == 0 {
			a.selected = -1
		}
	})
}

// syncUnified refreshes every account's inbox for the all-inboxes view.
func (a *app) syncUnified() {
	if a.syncing {
		return
	}
	a.syncing = true
	a.status = "正在同步…"
	a.win.Invalidate()
	defer func() {
		a.win.Update(func() {
			a.syncing = false
			a.status = "刚刚同步"
			if a.folder == "unified" {
				a.loadCachedMessages("unified")
			}
		})
	}()
	var firstErr error
	var failedAccount Account
	for i := range a.accounts {
		acc := a.accounts[i]
		if acc.ID == "demo" {
			continue
		}
		secret := a.secretForAccount(&acc)
		if secret == "" {
			if firstErr == nil {
				firstErr = fmt.Errorf("%w: stored credential is empty", mail.ErrAuth)
				failedAccount = acc
			}
			continue
		}
		ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
		client, err := mail.Connect(ctx, toMailAccount(acc), secret)
		if err != nil {
			cancel()
			if firstErr == nil {
				firstErr = err
				failedAccount = acc
			}
			continue
		}
		remote := "INBOX"
		if folders, ferr := client.ListFolders(ctx); ferr == nil {
			a.cacheFolders(acc.ID, func() []Folder {
				out := make([]Folder, 0, len(folders))
				for _, f := range folders {
					out = append(out, fromMailFolder(f))
				}
				return out
			}())
			for _, f := range folders {
				if f.SpecialUse == mail.SpecialUseInbox {
					remote = f.Name
					break
				}
			}
		}
		if summaries, serr := client.SyncFolder(ctx, remote, 80); serr == nil {
			a.cacheSummaries(acc.ID, "inbox", summaries)
		} else if firstErr == nil {
			firstErr = serr
			failedAccount = acc
		}
		client.Close()
		cancel()
	}
	if firstErr != nil {
		a.win.Update(func() { a.setSyncError(failedAccount, firstErr) })
	}
}

func (a *app) accountByID(id string) *Account {
	for i := range a.accounts {
		if a.accounts[i].ID == id {
			return &a.accounts[i]
		}
	}
	return nil
}

// accountLabel is the short name the unified inbox shows for a message's
// account, so two accounts never blur together.
func (a *app) accountLabel(accountID string) string {
	acc := a.accountByID(accountID)
	if acc == nil {
		return ""
	}
	if strings.TrimSpace(acc.Name) != "" {
		return truncate(acc.Name, 12)
	}
	return truncate(displayNameFromEmail(acc.Email), 12)
}

func (a *app) moveMessage(msg *Message, targetID string) {
	if msg == nil {
		return
	}
	var target *Folder
	for i := range a.folders {
		if a.folders[i].ID == targetID {
			target = &a.folders[i]
			break
		}
	}
	if target == nil {
		a.err = "找不到目标文件夹"
		return
	}
	from := a.folderFor(msg)
	if targetID == from {
		// Deleting in the trash is the final one: there is nowhere left to
		// move the message to.
		if from == "trash" {
			a.deleteMessageForGood(msg)
			return
		}
		a.status = "已位于" + target.Name
		a.refresh()
		return
	}
	if msg.AccountID == "demo" {
		a.removeMessage(msg.ID)
		return
	}
	acc := a.accountByID(msg.AccountID)
	if acc == nil {
		return
	}
	secret := a.secretForAccount(acc)
	remoteTarget := a.remoteForFolder(targetID)
	if secret == "" {
		a.err = "无法移动：账户需要重新登录"
		return
	}
	removed := *msg
	uid := msg.UID
	accountID := msg.AccountID
	remoteFrom := a.remoteForFolder(from)
	a.err = ""
	a.removeMessage(removed.ID)
	a.offerUndo(&removed, from, targetID)
	a.status = "已移动到" + target.Name
	a.refresh()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		err := a.withIMAP(ctx, *acc, secret, func(client *mail.Client) error {
			moveErr := client.Move(ctx, remoteFrom, uid, remoteTarget)
			if moveErr != nil && isStandardFolder(targetID) {
				// Servers without an Archive/Trash folder get one on first use.
				if cerr := client.CreateFolder(ctx, remoteTarget); cerr == nil {
					moveErr = client.Move(ctx, remoteFrom, uid, remoteTarget)
				}
			}
			return moveErr
		})
		if err != nil {
			a.update(func() {
				a.insertMessage(removed)
				a.setSyncError(*acc, err)
				a.status = "移动失败"
				a.refresh()
			})
			return
		}
		if a.store != nil {
			cctx, ccancel := context.WithTimeout(context.Background(), 5*time.Second)
			_ = a.store.MoveMessage(cctx, accountID, from, uid, targetID)
			ccancel()
		}
	}()
}

// deleteMessageForGood removes a message from the trash for good: the
// server expunges it, so there is no undo.
func (a *app) deleteMessageForGood(msg *Message) {
	if msg == nil {
		return
	}
	id, accountID, folder, uid := msg.ID, msg.AccountID, a.folderFor(msg), msg.UID
	if accountID == "demo" {
		a.removeMessage(id)
		a.status = "已永久删除"
		a.refresh()
		return
	}
	acc := a.accountByID(accountID)
	if acc == nil {
		return
	}
	secret := a.secretForAccount(acc)
	if secret == "" {
		a.err = "无法删除：账户需要重新登录"
		return
	}
	removed := *msg
	remote := a.remoteForFolder(folder)
	a.err = ""
	a.removeMessage(id)
	a.status = "已永久删除"
	a.refresh()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		err := a.withIMAP(ctx, *acc, secret, func(client *mail.Client) error {
			return client.Delete(ctx, remote, []uint32{uid})
		})
		if err != nil {
			a.update(func() {
				a.insertMessage(removed)
				a.setSyncError(*acc, err)
				a.status = "删除失败"
				a.refresh()
			})
			return
		}
		if a.store != nil {
			cctx, ccancel := context.WithTimeout(context.Background(), 5*time.Second)
			_ = a.store.DeleteMessage(cctx, accountID, folder, uid)
			ccancel()
		}
	}()
}

// emptyTrash removes every message in the trash for good.
func (a *app) emptyTrash() {
	acc := a.activeAccountValue()
	if acc == nil {
		return
	}
	cleared := 0
	for i := range a.messages {
		if a.folderFor(&a.messages[i]) == "trash" {
			cleared++
		}
	}
	if cleared == 0 {
		a.status = "废纸篓已经是空的"
		a.refresh()
		return
	}
	if acc.ID == "demo" {
		kept := a.messages[:0]
		for _, m := range a.messages {
			if a.folderFor(&m) != "trash" {
				kept = append(kept, m)
			}
		}
		a.messages = kept
		a.selectedIDs.Clear()
		if a.selected >= len(a.messages) {
			a.selected = len(a.messages) - 1
		}
		a.status = "已清空废纸篓"
		a.refresh()
		return
	}
	secret := a.secretForAccount(acc)
	if secret == "" {
		a.setReauthNeeded(*acc)
		return
	}
	remote := a.remoteForFolder("trash")
	accountID := acc.ID
	a.status = "正在清空废纸篓…"
	a.refresh()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		client, err := mail.Connect(ctx, toMailAccount(*acc), secret)
		if err == nil {
			defer client.Close()
			err = client.EmptyFolder(ctx, remote)
		}
		a.update(func() {
			if err != nil {
				a.setSyncError(*acc, err)
				a.status = "清空失败"
				a.refresh()
				return
			}
			kept := a.messages[:0]
			for _, m := range a.messages {
				if m.AccountID == accountID && a.folderFor(&m) == "trash" {
					continue
				}
				kept = append(kept, m)
			}
			a.messages = kept
			a.selectedIDs.Clear()
			if a.selected >= len(a.messages) {
				a.selected = len(a.messages) - 1
			}
			for i := range a.folders {
				if a.folders[i].ID == "trash" {
					a.folders[i].Unread = 0
				}
			}
			a.status = "已清空废纸篓"
			if a.store != nil {
				go func() {
					cctx, ccancel := context.WithTimeout(context.Background(), 10*time.Second)
					defer ccancel()
					_ = a.store.EmptyFolder(cctx, accountID, "trash")
				}()
			}
			a.refresh()
		})
	}()
}

// selectAllMessages chooses every message the list shows.
func (a *app) selectAllMessages() {
	for _, msg := range a.displayedMessages() {
		a.selectedIDs.Add(msg.ID)
	}
	a.refresh()
}

// clearSelection takes the bulk choice away.
func (a *app) clearSelection() {
	a.selectedIDs.Clear()
	a.refresh()
}

func (a *app) removeMessage(id string) {
	for i := range a.messages {
		if a.messages[i].ID == id {
			a.messages = append(a.messages[:i], a.messages[i+1:]...)
			if a.selected >= len(a.messages) {
				a.selected = len(a.messages) - 1
			}
			break
		}
	}
	for i := range a.searchHits {
		if a.searchHits[i].ID == id {
			a.searchHits = append(a.searchHits[:i], a.searchHits[i+1:]...)
			break
		}
	}
}

// insertMessage puts a message back where it belongs after an undo, keeping
// the list in date order so the restored row lands in its old place.
func (a *app) insertMessage(msg Message) {
	if msg.ID == "" {
		return
	}
	for i := range a.messages {
		if a.messages[i].ID == msg.ID && a.messages[i].AccountID == msg.AccountID {
			return
		}
	}
	a.messages = append(a.messages, msg)
	sort.SliceStable(a.messages, func(i, j int) bool {
		return a.messages[i].Date.After(a.messages[j].Date)
	})
	for i := range a.messages {
		if a.messages[i].ID == msg.ID && a.messages[i].AccountID == msg.AccountID {
			a.selected = i
			break
		}
	}
	a.refresh()
}

func (a *app) ensureBody(msg *Message) {
	if msg == nil || msg.AccountID == "demo" || isDraftMessage(*msg) {
		return
	}
	key := msg.ID
	if key == "" {
		key = fmt.Sprintf("%s:%d", msg.AccountID, msg.UID)
	}
	if a.loadingBody[key] || msg.Body != "" || msg.HTML != "" {
		return
	}
	var acc *Account
	for i := range a.accounts {
		if a.accounts[i].ID == msg.AccountID {
			acc = &a.accounts[i]
			break
		}
	}
	if acc == nil {
		return
	}
	secret := a.secretForAccount(acc)
	folder := a.folderFor(msg)
	uid := msg.UID
	accountID := acc.ID
	a.loadingBody[key] = true

	offline := func() {
		a.win.Update(func() {
			delete(a.loadingBody, key)
			a.bodyErr[key] = "正文还没有缓存到本机，重新登录账户后可以下载"
		})
	}

	if a.store != nil {
		// A cached body is instant and works offline, with or without a password.
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
			defer cancel()
			text, html, ok, err := a.store.Body(ctx, accountID, folder, uid)
			if err == nil && ok && (text != "" || html != "") {
				a.win.Update(func() {
					delete(a.loadingBody, key)
					delete(a.bodyErr, key)
					a.applyBody(accountID, folder, uid, text, html)
				})
				return
			}
			if secret == "" {
				offline()
				return
			}
			a.fetchBody(acc, secret, accountID, folder, uid, key)
		}()
		return
	}
	if secret == "" {
		offline()
		return
	}
	go a.fetchBody(acc, secret, accountID, folder, uid, key)
}

func (a *app) fetchBody(acc *Account, secret, accountID, folder string, uid uint32, key string) {
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	var full *mail.Message
	err := a.withIMAP(ctx, *acc, secret, func(client *mail.Client) error {
		var ferr error
		full, ferr = client.FetchMessage(ctx, a.remoteForFolder(folder), uid, true)
		return ferr
	})
	if err == nil && full != nil {
		out := fromMailMessage(accountID, full)
		a.win.Update(func() {
			delete(a.loadingBody, key)
			delete(a.loadingAttachments, key)
			delete(a.bodyErr, key)
			a.applyBody(accountID, folder, uid, out.Body, out.HTML)
			a.applyAttachments(accountID, folder, uid, out.Attachments)
		})
		a.cacheBody(accountID, folder, uid, out.Body, out.HTML)
		return
	}
	a.win.Update(func() {
		delete(a.loadingBody, key)
		delete(a.loadingAttachments, key)
		a.bodyErr[key] = connectionError(err)
	})
}

// ensureAttachments fetches the full message once when a cached body has no
// attachment bytes yet. It is safe to call from the view: the guard keeps a
// selection from starting the same fetch every frame.
func (a *app) ensureAttachments(msg *Message) {
	if msg == nil || msg.AccountID == "demo" || len(msg.Attachments) > 0 || isDraftMessage(*msg) {
		return
	}
	key := msg.ID
	if key == "" {
		key = fmt.Sprintf("%s:%d", msg.AccountID, msg.UID)
	}
	if a.loadingAttachments[key] || a.loadingBody[key] || a.bodyErr[key] != "" {
		return
	}
	acc := a.accountByID(msg.AccountID)
	if acc == nil {
		return
	}
	secret := a.secretForAccount(acc)
	if secret == "" {
		a.bodyErr[key] = "附件还没有缓存到本机，重新登录账户后可以下载"
		return
	}
	a.loadingAttachments[key] = true
	folder := a.folderFor(msg)
	go a.fetchBody(acc, secret, acc.ID, folder, msg.UID, key)
}

// applyAttachments writes fetched attachment bytes into every list that shows
// the message. The store keeps body text only, so attachment bytes are fetched
// on demand and live in memory for the session.
func (a *app) applyAttachments(accountID, folder string, uid uint32, attachments []Attachment) {
	apply := func(list []Message) {
		for i := range list {
			if list[i].AccountID == accountID && list[i].UID == uid {
				if folder != "" && list[i].Folder != "" && list[i].Folder != folder {
					continue
				}
				list[i].Attachments = attachments
				if len(attachments) > 0 {
					list[i].HasFiles = true
				}
			}
		}
	}
	apply(a.messages)
	apply(a.searchHits)
	a.refresh()
}

func (a *app) cacheBody(accountID, folder string, uid uint32, text, html string) {
	if a.store == nil || uid == 0 {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = a.store.SaveBody(ctx, accountID, folder, uid, text, html)
	}()
}

// applyBody writes a fetched or cached body into every list that shows it.
func (a *app) applyBody(accountID, folder string, uid uint32, text, html string) {
	apply := func(list []Message) {
		for i := range list {
			if list[i].AccountID == accountID && list[i].UID == uid {
				if folder != "" && list[i].Folder != "" && list[i].Folder != folder {
					continue
				}
				list[i].Body = text
				list[i].HTML = html
				list[i].Unread = false
			}
		}
	}
	apply(a.messages)
	apply(a.searchHits)
	a.refresh()
}

func (a *app) remoteFolderName() string {
	for _, f := range a.folders {
		if f.ID == a.folder && f.RemoteName != "" {
			return f.RemoteName
		}
	}
	if a.folder == "inbox" || a.folder == "" {
		return "INBOX"
	}
	return a.folder
}

func (a *app) openSettings() {
	a.setup = &setupState{mode: setupSettings}
}

func (a *app) openCompose() {
	a.compose = newComposeState(a.activeAccountValue(), nil)
	a.compose.mode = "new"
	a.showComposeWindow()
}

func (a *app) openAddAccount() {
	a.setup = newSetupState()
}

// removeAccount forgets the credentials and every cached byte of one mailbox.
func (a *app) removeAccount(id string) {
	if id == "" || id == "demo" {
		return
	}
	out := a.accounts[:0]
	for _, acc := range a.accounts {
		if acc.ID != id {
			out = append(out, acc)
		}
	}
	a.accounts = out
	delete(a.secrets, id)
	delete(a.oauthTokens, id)
	_ = mygo.Secrets.Delete("account:" + id)
	if a.store != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		_ = a.store.DeleteAccount(ctx, id)
		cancel()
	}
	a.status = "账户已移除"
	a.err = ""
	if a.activeAccount == id {
		if len(a.accounts) > 0 {
			a.activeAccount = a.accounts[0].ID
			a.folder = "inbox"
			a.messages = nil
			a.selected = -1
			a.applyCachedFolders(a.activeAccount)
			a.loadCachedMessages(a.folder)
			go a.sync()
		} else {
			a.activeAccount = ""
			a.messages = nil
			a.selected = -1
			a.folders = defaultFolders()
			a.setup = newSetupState()
		}
	}
	a.saveState()
	a.refreshOutboxCount()
	a.refresh()
}
