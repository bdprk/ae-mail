package main

import (
	"context"
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"ae-mail/internal/mail"
	"ae-mail/internal/oauth"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

type setupMode int

const (
	setupAdd setupMode = iota
	setupSettings
	setupReauth
)

type setupState struct {
	mode setupMode

	step int // 0: address, 1: discovered settings

	email    string
	password string
	// appPassword switches Gmail back to an application-specific password when
	// the user does not want to register an OAuth client.
	appPassword bool

	discovering bool
	testing     bool
	found       *discoveredAccount
	showDetail  bool
	manual      bool
	err         string
	hint        *mail.AuthHint
	reauthID    string

	oauthSetup        bool
	oauthProvider     string
	oauthClientID     string
	oauthClientSecret string

	// qq is the in-flight QQ Mail QR sign-in, if the user started one.
	qq *qqLoginState

	confirmRemove string
	trustedErr    string

	imapHost string
	imapPort string
	imapTLS  int
	smtpHost string
	smtpPort string
	smtpTLS  int
	username string
}

func newSetupState() *setupState {
	return &setupState{mode: setupAdd}
}

func (a *app) setupView(c *ui.Context) {
	// The view is built top-down, and the top bar's back button clears
	// a.setup while the frame is still being built. Keep the state this
	// pass started with, and stop once it is gone.
	s := a.setup
	if s == nil {
		s = newSetupState()
		a.setup = s
	}
	if s.mode == setupSettings && c.Shortcut(0, ui.KeyEscape) {
		a.setup = nil
		return
	}
	if s.mode == setupReauth && c.Shortcut(0, ui.KeyEscape) {
		a.setup = nil
		return
	}
	t := c.Theme()
	bg := uiSidebarSurface(t)
	if s.mode == setupAdd && s.step == 0 {
		bg = t.Background
	}
	ui.Column(c).Fill().Background(bg).Children(func() {
		if a.win != nil {
			a.windowControls(c, a.win)
		} else {
			a.windowControlStrip(c, a.chrome)
		}
		if s.mode == setupAdd && s.step == 0 {
			ui.Column(c).Fill().Justify(ui.Center).AlignItems(ui.Center).Padding(32, 24).Gap(24).DragWindow().Children(func() {
				a.setupBrand(c)
				a.setupTitle(c)
				a.setupAddressStep(c)
			})
			return
		}
		a.setupTopBar(c)
		if a.setup == nil || (s.mode == setupAdd && s.step == 0) {
			// 返回 closed this page or went back to the address step in
			// the same pass; nothing below belongs to it any more.
			return
		}
		ui.Scroll(c).Fill().Children(func() {
			stepCol := ui.Column(c).Width(940).Margin(0, ui.Auto).AlignItems(ui.Center).Padding(32, 24, 48, 24).Gap(24)
			stepCol.Children(func() {
				if s.mode == setupSettings {
					a.settingsView(c)
					return
				}
				if s.mode == setupReauth {
					a.reauthView(c)
					return
				}
				a.setupResultStep(c)
			})
			enterPose(c, stepCol, fmt.Sprintf("setup-step-%d-%d", s.mode, s.step), 6)
		})
	})
}

func (a *app) setupBrand(c *ui.Context) {
	brand := ui.Column(c).AlignItems(ui.Center).Gap(12)
	brand.Children(func() {
		ui.Image(c, logoBitmap).Size(56, 56).Radius(16)
		ui.Text(c, "AE Mail").FontSize(14).FontWeight(600).TextColor(c.Theme().TextMuted)
	})
	enterPose(c, brand, "setup-brand", 8)
}

func (a *app) setupTopBar(c *ui.Context) {
	ui.Row(c).Height(48).Padding(8, 16).DragWindow().AlignItems(ui.Center).Gap(8).Children(func() {
		if ui.ButtonBase(c).Label("返回").Tooltip("返回").Width(32).Height(32).Center().Radius(8).
			Children(func() {
				ui.Icon(c, icon("arrow-left")).FontSize(18).TextColor(c.Theme().Text)
			}).Clicked() {
			a.cancelQQLogin()
			if a.setup.mode == setupSettings || a.setup.mode == setupReauth || a.setup.step > 0 {
				if a.setup.mode == setupSettings || a.setup.mode == setupReauth {
					a.setup = nil
				} else {
					a.setup.step = 0
				}
			}
		}
		ui.Spacer(c)
	})
}

func (a *app) setupTitle(c *ui.Context) {
	ui.Text(c, "登录你的邮箱").FontSize(28).FontWeight(600).LetterSpacing(-0.28)
}

func (a *app) setupAddressStep(c *ui.Context) {
	t := c.Theme()
	s := a.setup
	provider, hasProvider := mail.ProviderForEmail(s.email)
	if webBuild {
		// The browser build signs in to this site's own mail server, so
		// provider-specific shortcuts (OAuth, QR codes) do not apply.
		hasProvider = false
	}
	passwordPlaceholder := "输入密码或授权码"
	if webBuild {
		passwordPlaceholder = "输入邮箱密码"
	}
	if hasProvider {
		switch provider.ID {
		case "qq", "163", "126", "yeah", "188", "163vip", "126vip", "139", "189":
			passwordPlaceholder = "16 位客户端授权码"
		}
	}
	// Outlook.com and Microsoft 365 no longer accept passwords or app
	// passwords, so the sign-in page goes straight to OAuth, like Thunderbird.
	// The built-in Microsoft client (see oauth_config.go) means Outlook needs
	// no registration at all.
	isOutlook := hasProvider && provider.ID == "outlook"
	// Gmail also defaults to OAuth, but OAuth needs a client ID the user
	// registers themselves. Until one is saved, the shortcut is the app
	// password: zero extra setup beyond 2-Step Verification, which
	// Google requires anyway.
	isGmail := hasProvider && provider.ID == "gmail"
	// QQ Mail normally needs a 16-character authorization code that only the
	// web console hands out. The QR card below takes the scan, switches the
	// service on and fills the code in automatically.
	isQQFamily := hasProvider && provider.ID == "qq"
	oauthProvider := ""
	if !webBuild {
		oauthProvider = oauthProviderForEmail(strings.TrimSpace(s.email))
	}
	gmailAppPassword := isGmail && !s.appPassword && !a.oauthConfigured("gmail")
	ui.Column(c).Width(400).MaxWidth(400).AlignSelf(ui.Center).Gap(16).Children(func() {
		ui.Column(c).Gap(8).Children(func() {
			uiFieldLabel(c, "邮箱账号")
			uiField(c, &s.email).Placeholder("you@example.com")
		})
		if !isOutlook && (!isGmail || s.appPassword || gmailAppPassword) {
			ui.Column(c).Gap(8).Children(func() {
				uiFieldLabel(c, "密码 / 客户端授权码")
				uiField(c, &s.password).Placeholder(passwordPlaceholder).Password()
			})
		}

		if s.hint != nil {
			a.authHintCard(c, s.hint)
		} else if s.err != "" {
			ui.Text(c, s.err).FontSize(12).TextColor(t.Danger).Wrap()
		}
		if isQQFamily {
			a.qqLoginCard(c)
		}
		if hasProvider && provider.Note != "" {
			ui.Text(c, provider.Note).FontSize(12).TextColor(t.TextMuted).Wrap()
		}
		if oauthProvider != "" {
			switch {
			case s.oauthSetup:
				a.setupOAuthCard(c, oauthProvider)
			case oauthProvider == "gmail" && !s.appPassword && !gmailAppPassword:
				uiQuietButton(c, "改用应用专用密码", func() { s.appPassword = true })
			case oauthProvider == "gmail" && (s.appPassword || gmailAppPassword):
				uiQuietButton(c, "改用 Google 账号授权", func() {
					s.appPassword = false
					if a.oauthConfigured("gmail") {
						a.startOAuth("gmail")
					} else {
						s.oauthSetup = true
					}
				})
				if gmailAppPassword {
					a.appPasswordShortcutCard(c)
				}
			}
		}
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			if len(a.accounts) > 0 {
				uiQuietButton(c, "取消", func() { a.setup = nil })
			}
			if a.setup == nil {
				return
			}
			label := "登录"
			switch {
			case isOutlook:
				label = "使用 Microsoft 账号登录"
			case isGmail && !s.appPassword && !gmailAppPassword:
				label = "使用 Google 账号登录"
			}
			btn := ui.PrimaryButton(c, label).FontSize(14).Height(42).Radius(8).Grow(1)
			if a.setup.discovering || a.setup.testing {
				btn = ui.PrimaryButton(c, "正在登录…").FontSize(14).Height(42).Radius(8).Grow(1).Disabled(true)
			}
			if btn.Clicked() {
				switch {
				case isOutlook:
					a.startOAuth("outlook")
					return
				case isGmail && !s.appPassword && !gmailAppPassword:
					a.startOAuth("gmail")
					return
				}
				a.startDiscovery()
			}
		})
	})
	footer := "Outlook 直接使用 Microsoft 账号登录（已内置客户端，无需注册）；Gmail 在配置了 OAuth 客户端后直接用 Google 账号登录，否则走应用专用密码。"
	if webBuild {
		footer = "使用本邮局的邮箱账号和密码登录，网页版通过 JMAP 读取和发送邮件。"
	}
	if isQQFamily {
		footer = "QQ 邮箱可以点上面的「扫码登录」：扫码后自动开启 IMAP/SMTP 并生成授权码，不用自己去网页里找。也可以手动填写 16 位授权码。"
	}
	ui.Text(c, footer).FontSize(12).TextColor(t.TextMuted).Wrap().MaxWidth(400).TextAlign(ui.Center)
}

// authHintCard renders the provider's explanation and steps for a failed
// sign-in. It is used on the sign-in page, the settings re-login page and the
// main window's error banner, so a failure always reads the same way.
func (a *app) authHintCard(c *ui.Context, hint *mail.AuthHint) {
	t := c.Theme()
	ui.Box(c).FillWidth().Radius(12).Background(ui.RGBA(180, 35, 24, 0.07)).Padding(16).Children(func() {
		ui.Column(c).Gap(8).Children(func() {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Icon(c, icon("circle-alert")).FontSize(14).TextColor(t.Danger)
				ui.Text(c, hint.Summary).FontSize(14).FontWeight(600).TextColor(t.Danger).Grow(1).Wrap()
			})
			for i, step := range hint.Steps {
				ui.Text(c, fmt.Sprintf("%d. %s", i+1, step)).FontSize(12).TextColor(t.TextMuted).Wrap()
			}
			if hint.Link != "" {
				uiQuietButton(c, hint.LinkLabel, func() {
					_ = mygo.Shell.OpenExternal(hint.Link)
				})
			}
		})
	})
}

// appPasswordShortcutCard explains the zero-setup Gmail path: with 2-Step
// Verification on, an app password signs in immediately, no OAuth
// client needed.
func (a *app) appPasswordShortcutCard(c *ui.Context) {
	t := c.Theme()
	ui.Box(c).FillWidth().Radius(12).Background(uiAccentSoft(t)).Padding(16).Children(func() {
		ui.Column(c).Gap(8).Children(func() {
			ui.Text(c, "Gmail 捷径：应用专用密码").FontSize(14).FontWeight(600)
			ui.Text(c, "开启两步验证后生成 16 位应用专用密码，粘贴到密码框即可登录，无需注册 OAuth 客户端。").FontSize(12).TextColor(t.TextMuted).Wrap()
			uiQuietButton(c, "生成应用专用密码", func() {
				_ = mygo.Shell.OpenExternal("https://myaccount.google.com/apppasswords")
			})
		})
	})
}

func (a *app) setupOAuthCard(c *ui.Context, provider string) {
	s := a.setup
	t := c.Theme()
	google := provider == "gmail"
	title := "使用自己的 Microsoft 客户端（可选）"
	body := "Outlook 已内置 Microsoft 官方示例客户端，直接点「使用 Microsoft 账号登录」即可，无需注册。若想用自己的 Entra 应用，可在此填写。"
	placeholder := "00000000-0000-0000-0000-000000000000"
	link := "https://entra.microsoft.com/#view/Microsoft_AAD_RegisteredApps/ApplicationsListBlade"
	linkLabel := "打开 Microsoft Entra"
	if google {
		title = "配置 Google OAuth 客户端"
		body = "Gmail 授权需要一个 Google「桌面应用」OAuth 客户端：在 Google Cloud Console 启用 Gmail API，把邮箱加进测试用户。也可以把下载的 client_secret.json 直接放进数据目录，重启后自动使用。"
		placeholder = "xxxx.apps.googleusercontent.com"
		link = "https://console.cloud.google.com/apis/credentials"
		linkLabel = "打开 Google Cloud Console"
	}
	ui.Box(c).FillWidth().Radius(12).Background(uiAccentSoft(t)).Padding(16).Children(func() {
		ui.Column(c).Gap(12).Children(func() {
			ui.Text(c, title).FontSize(14).FontWeight(600)
			ui.Text(c, body).FontSize(12).TextColor(t.TextMuted).Wrap()
			ui.Column(c).Gap(8).Children(func() {
				uiFieldLabel(c, "客户端 ID")
				uiField(c, &s.oauthClientID).Placeholder(placeholder)
			})
			if google {
				ui.Column(c).Gap(8).Children(func() {
					uiFieldLabel(c, "客户端密钥")
					uiField(c, &s.oauthClientSecret).Placeholder("客户端密钥 GOCSPX-…").Password()
				})
			}
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				if ui.PrimaryButton(c, "保存并登录").FontSize(14).Height(36).Radius(8).Clicked() {
					a.saveSetupOAuth(provider)
				}
				uiQuietButton(c, linkLabel, func() {
					_ = mygo.Shell.OpenExternal(link)
				})
				if google {
					uiQuietButton(c, "打开数据目录", func() {
						if path := a.statePath(); path != "" {
							_ = mygo.Shell.OpenExternal(filepath.Dir(path))
						}
					})
				}
				ui.Spacer(c)
				uiQuietButton(c, "取消", func() {
					s.oauthSetup = false
					s.err = ""
					if a.win != nil {
						a.win.Invalidate()
					}
				})
			})
			ui.Text(c, "客户端 ID 只保存在这台电脑的 accounts.json 中，不会上传。").FontSize(12).TextColor(t.TextMuted)
		})
	})
}

func (a *app) saveSetupOAuth(provider string) {
	s := a.setup
	if s == nil {
		return
	}
	id := strings.TrimSpace(s.oauthClientID)
	secret := strings.TrimSpace(s.oauthClientSecret)
	if id == "" {
		s.err = "请填写 OAuth 客户端 ID"
		return
	}
	if provider == "gmail" {
		if secret == "" {
			s.err = "Google 桌面客户端还需要客户端密钥"
			return
		}
		a.oauthGoogleID = id
		a.oauthGoogleSecret = secret
	} else {
		a.oauthMicrosoftID = id
	}
	a.saveState()
	s.err = ""
	s.oauthSetup = false
	if a.win != nil {
		a.win.Invalidate()
	}
	a.startOAuth(provider)
}

func (a *app) startOAuth(provider string) {
	s := a.setup
	if s == nil {
		return
	}
	cfg, ok := a.oauthConfigFor(provider)
	if !ok {
		// Thunderbird ships its own registered client IDs. AE Mail cannot for
		// Google (there is no public Gmail client), so collect the user's own
		// desktop client ID inline instead of sending them to a settings page
		// and losing the sign-in flow. Microsoft has a built-in public client,
		// so only Gmail reaches this card.
		s.err = ""
		s.hint = nil
		s.oauthSetup = true
		s.oauthProvider = provider
		if provider == "gmail" {
			s.oauthClientID = a.oauthGoogleID
			s.oauthClientSecret = a.oauthGoogleSecret
		} else {
			s.oauthClientID = a.oauthMicrosoftID
			s.oauthClientSecret = ""
		}
		if a.win != nil {
			a.win.Invalidate()
		}
		return
	}
	s.oauthSetup = false
	email := strings.TrimSpace(s.email)
	if email == "" && s.mode != setupReauth {
		s.err = "请先填写邮箱地址"
		s.hint = nil
		if a.win != nil {
			a.win.Invalidate()
		}
		return
	}
	s.discovering = true
	s.err = ""
	s.hint = nil
	if a.win != nil {
		a.win.Invalidate()
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 6*time.Minute)
		defer cancel()
		tok, err := oauth.SignIn(ctx, cfg, func(u string) error {
			return mygo.Shell.OpenExternal(u)
		}, "select_account consent")
		if err != nil {
			a.win.Update(func() {
				s.discovering = false
				s.err = oauthFailureText(provider, err)
				if provider == "gmail" && oauthClientError(err) {
					// A rejected client cannot be fixed by retrying, so show
					// the inline client card again with the saved values for
					// correction.
					s.oauthSetup = true
					s.oauthProvider = provider
					s.oauthClientID = a.oauthGoogleID
					s.oauthClientSecret = a.oauthGoogleSecret
				}
			})
			return
		}
		if s.mode == setupReauth {
			acc := a.accountByID(s.reauthID)
			if acc == nil {
				a.win.Update(func() {
					s.discovering = false
					s.err = "账户已被移除，请重新添加。"
				})
				return
			}
			acc.Auth = "oauth2"
			acc.Provider = provider
			a.rememberOAuth(acc.ID, tok)
			a.win.Update(func() {
				s.discovering = false
				s.password = ""
				s.username = acc.Username
				a.finishSetup(*acc)
			})
			return
		}
		if tok.Email != "" {
			email = tok.Email
		}
		if email == "" {
			a.win.Update(func() {
				s.discovering = false
				s.err = "Google/Microsoft 没有返回邮箱地址，请改用密码登录。"
			})
			return
		}
		d, err := discoverAccount(ctx, email)
		if err != nil {
			a.win.Update(func() {
				s.discovering = false
				s.err = err.Error()
			})
			return
		}
		if d.Account.ID == "" {
			d.Account.ID = newAccountID(email)
		}
		d.Account.Auth = "oauth2"
		d.Account.Provider = provider
		d.Account.Name = displayNameFromEmail(email)
		a.rememberOAuth(d.Account.ID, tok)
		a.win.Update(func() {
			s.discovering = false
			s.email = email
			s.found = d
			s.step = 1
			s.manual = false
			s.imapHost = d.Account.IMAP.Host
			s.imapPort = fmt.Sprint(d.Account.IMAP.Port)
			s.smtpHost = d.Account.SMTP.Host
			s.smtpPort = fmt.Sprint(d.Account.SMTP.Port)
			s.imapTLS = tlsIndex(d.Account.IMAP.TLS)
			s.smtpTLS = tlsIndex(d.Account.SMTP.TLS)
			s.username = d.Account.Username
		})
	}()
}

// oauthClientError reports whether the failure is about the client
// registration rather than the user's account, so the UI can reopen the
// client-ID card.
func oauthClientError(err error) bool {
	if err == nil {
		return false
	}
	raw := strings.ToLower(err.Error())
	return strings.Contains(raw, "invalid_client") ||
		strings.Contains(raw, "unauthorized_client") ||
		strings.Contains(raw, "deleted_client") ||
		strings.Contains(raw, "redirect_uri_mismatch")
}

// oauthFailureText turns the provider's error code into an actionable Chinese
// sentence and keeps the raw code at the end. Gmail failures are usually a
// client-credential problem, not a wrong password, so the text says which one.
func oauthFailureText(provider string, err error) string {
	raw := strings.ToLower(err.Error())
	text := oauthErrorText(err)
	prefix := "OAuth 登录失败："
	switch {
	case strings.Contains(raw, "invalid_client"), strings.Contains(raw, "unauthorized_client"), strings.Contains(raw, "deleted_client"):
		if provider == "gmail" {
			return prefix + "Google 不认这个客户端（客户端 ID/密钥被删除或类型不是「桌面应用」）。请在设置里换成自己的客户端，或把 client_secret.json 放到数据目录。原始信息：" + text
		}
		return prefix + "Microsoft 不认这个客户端 ID。原始信息：" + text
	case strings.Contains(raw, "redirect_uri_mismatch"):
		return prefix + "重定向地址不匹配。客户端类型要选「桌面应用」，它允许 http://127.0.0.1 的任意端口回环地址。原始信息：" + text
	case strings.Contains(raw, "access_denied"):
		return prefix + "授权被拒绝。如果页面提示「未验证应用」，点「高级」→「继续」，并把邮箱加入 OAuth 客户端的测试用户。原始信息：" + text
	case strings.Contains(raw, "invalid_grant"):
		return prefix + "授权码已被使用或过期，请重新点一次登录。原始信息：" + text
	case strings.Contains(raw, "invalid_scope"), strings.Contains(raw, "restricted"):
		return prefix + "这个客户端没有 Gmail 的权限范围。启用 Gmail API，并在同意屏幕里加上 https://mail.google.com/ 权限。原始信息：" + text
	case strings.Contains(raw, "timeout"), strings.Contains(raw, "timed out"):
		return prefix + "等待浏览器回调超时，请重新登录，并在浏览器里完成到最后一步。"
	}
	return prefix + text
}

// oauthErrorText keeps the provider's own code visible without a wall of JSON.
func oauthErrorText(err error) string {
	if err == nil {
		return ""
	}
	text := err.Error()
	if len(text) > 240 {
		text = text[:240] + "…"
	}
	return text
}

func (a *app) oauthConfigured(provider string) bool {
	_, ok := a.oauthConfigFor(provider)
	return ok
}

func (a *app) startDiscovery() {
	s := a.setup
	email := strings.TrimSpace(s.email)
	if email == "" {
		s.err = "请先填写邮箱地址"
		a.win.Invalidate()
		return
	}
	if s.password == "" {
		s.err = "请填写密码或客户端授权码"
		a.win.Invalidate()
		return
	}
	s.discovering = true
	s.err = ""
	s.hint = nil
	a.win.Invalidate()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
		defer cancel()
		found, err := discoverAccount(ctx, email)
		a.win.Update(func() {
			s.discovering = false
			if err != nil {
				s.err = "自动配置没有找到可用的服务器，请手动填写下面的地址。"
				s.manual = true
				s.step = 1
				s.found = nil
				s.imapHost = ""
				s.imapPort = "993"
				s.imapTLS = tlsIndex(string(mail.TLSSSL))
				s.smtpHost = ""
				s.smtpPort = "465"
				s.smtpTLS = tlsIndex(string(mail.TLSSSL))
				s.username = email
				return
			}
			s.found = found
			s.manual = false
			s.imapHost = found.Account.IMAP.Host
			s.imapPort = fmt.Sprint(found.Account.IMAP.Port)
			s.smtpHost = found.Account.SMTP.Host
			s.smtpPort = fmt.Sprint(found.Account.SMTP.Port)
			s.imapTLS = tlsIndex(found.Account.IMAP.TLS)
			s.smtpTLS = tlsIndex(found.Account.SMTP.TLS)
			s.username = found.Account.Username
			// A discovered account signs in directly: no second confirmation
			// screen, no server addresses to fill in.
			a.finishSetup(found.Account)
		})
	}()
}

func (a *app) setupResultStep(c *ui.Context) {
	s := a.setup
	t := c.Theme()
	acc := Account{}
	if s.found != nil {
		acc = s.found.Account
	} else {
		acc = Account{
			Email: s.email, Username: s.username, Provider: "custom",
			IMAP: Server{Host: s.imapHost, Port: atoiDefault(s.imapPort, 993), TLS: tlsFromIndex(s.imapTLS)},
			SMTP: Server{Host: s.smtpHost, Port: atoiDefault(s.smtpPort, 465), TLS: tlsFromIndex(s.smtpTLS)},
		}
	}

	if s.hint != nil {
		a.authHintCard(c, s.hint)
	} else if s.err != "" {
		ui.Box(c).FillWidth().Radius(12).Background(ui.RGBA(180, 35, 24, 0.07)).Padding(16).Children(func() {
			ui.Text(c, s.err).FontSize(12).TextColor(t.Danger).Wrap()
		})
	}

	panel := uiPanel(c, 24)
	panel.Children(func() {
		ui.Column(c).Gap(20).Children(func() {
			if s.found != nil {
				ui.Row(c).Gap(12).AlignItems(ui.Center).Children(func() {
					ui.Icon(c, icon("check")).FontSize(16).TextColor(t.Success)
					ui.Column(c).Gap(4).Grow(1).Children(func() {
						ui.Text(c, "已自动找到账户设置").FontSize(14).FontWeight(600)
						ui.Text(c, fmt.Sprintf("来源：%s", s.found.Source)).FontSize(12).TextColor(t.TextMuted)
					})
					label := "展开"
					if s.showDetail {
						label = "收起"
					}
					uiQuietButton(c, label, func() { s.showDetail = !s.showDetail })
				})
				if s.showDetail && s.found.Note != "" {
					ui.Text(c, s.found.Note).FontSize(12).TextColor(t.TextMuted).Wrap()
				}
				ui.Divider(c)
			}

			ui.Row(c).Gap(32).AlignItems(ui.Start).Children(func() {
				ui.Column(c).Grow(1).Gap(4).Children(func() {
					ui.Text(c, "收件 · IMAP").FontSize(12).FontWeight(500).TextColor(t.TextMuted)
					ui.Text(c, fmt.Sprintf("%s:%d", acc.IMAP.Host, acc.IMAP.Port)).FontSize(14).SingleLine()
				})
				ui.Column(c).Grow(1).Gap(4).Children(func() {
					ui.Text(c, "发件 · SMTP").FontSize(12).FontWeight(500).TextColor(t.TextMuted)
					ui.Text(c, fmt.Sprintf("%s:%d", acc.SMTP.Host, acc.SMTP.Port)).FontSize(14).SingleLine()
				})
			})

			ui.Divider(c)
			ui.Column(c).Gap(12).Children(func() {
				ui.Text(c, "账户").FontSize(12).FontWeight(500).TextColor(t.TextMuted)
				a.detailRow(c, "用户", "user", acc.Username)
				sec := "SSL/TLS"
				if acc.IMAP.TLS == "starttls" {
					sec = "STARTTLS"
				}
				a.detailRow(c, "安全性", "shield-check", sec)
				authLabel := "密码 / 授权码"
				if acc.Auth == "oauth2" {
					authLabel = "OAuth 2.0"
				}
				a.detailRow(c, "身份验证", "key-round", authLabel)
			})

			if s.manual {
				ui.Divider(c)
				ui.Column(c).Gap(12).Children(func() {
					ui.Text(c, "手动配置").FontSize(12).FontWeight(500).TextColor(t.TextMuted)
					ui.Row(c).Gap(12).AlignItems(ui.End).Children(func() {
						ui.Column(c).Gap(8).Grow(1).Children(func() {
							uiFieldLabel(c, "IMAP 服务器")
							uiField(c, &s.imapHost).Placeholder("imap.example.com")
						})
						ui.Column(c).Gap(8).Width(112).Children(func() {
							uiFieldLabel(c, "端口")
							uiField(c, &s.imapPort).Placeholder("993")
						})
					})
					ui.Row(c).Gap(12).AlignItems(ui.Center).Children(func() {
						ui.Text(c, "IMAP 加密").FontSize(12).TextColor(t.TextMuted).Width(96)
						ui.Segmented(c, &s.imapTLS, "SSL/TLS", "STARTTLS")
					})
					ui.Row(c).Gap(12).AlignItems(ui.End).Children(func() {
						ui.Column(c).Gap(8).Grow(1).Children(func() {
							uiFieldLabel(c, "SMTP 服务器")
							uiField(c, &s.smtpHost).Placeholder("smtp.example.com")
						})
						ui.Column(c).Gap(8).Width(112).Children(func() {
							uiFieldLabel(c, "端口")
							uiField(c, &s.smtpPort).Placeholder("465")
						})
					})
					ui.Row(c).Gap(12).AlignItems(ui.Center).Children(func() {
						ui.Text(c, "SMTP 加密").FontSize(12).TextColor(t.TextMuted).Width(96)
						ui.Segmented(c, &s.smtpTLS, "SSL/TLS", "STARTTLS")
					})
				})
			}

			ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
				label := "编辑配置"
				if s.manual {
					label = "收起配置"
				}
				uiQuietButton(c, label, func() { s.manual = !s.manual })
				ui.Spacer(c)
				uiQuietButton(c, "后退", func() { s.step = 0 })
				btn := ui.PrimaryButton(c, "继续").FontSize(14).Height(38).Radius(8)
				if s.testing {
					btn = ui.PrimaryButton(c, "正在测试连接…").FontSize(14).Height(38).Radius(8).Disabled(true)
				}
				if btn.Clicked() {
					a.finishSetup(acc)
				}
			})
		})
	})
}

func (a *app) detailRow(c *ui.Context, label, ic, value string) {
	t := c.Theme()
	ui.Row(c).Gap(12).AlignItems(ui.Center).Children(func() {
		ui.Icon(c, icon(ic)).FontSize(14).TextColor(t.TextMuted)
		ui.Text(c, label).FontSize(12).TextColor(t.TextMuted).Width(72)
		ui.Text(c, value).FontSize(14).Grow(1).SingleLine()
	})
}

func (a *app) inlineField(c *ui.Context, label string, value *string, placeholder string) {
	t := c.Theme()
	ui.Row(c).Gap(12).AlignItems(ui.Center).Children(func() {
		ui.Text(c, label).FontSize(12).TextColor(t.TextMuted).Width(112)
		uiField(c, value).Grow(1).Placeholder(placeholder)
	})
}

func (a *app) beginReauth(accountID string) {
	acc := a.accountByID(accountID)
	if acc == nil {
		return
	}
	s := newSetupState()
	s.mode = setupReauth
	s.reauthID = acc.ID
	s.email = acc.Email
	s.step = 1
	s.username = acc.Username
	s.imapHost = acc.IMAP.Host
	s.imapPort = fmt.Sprint(acc.IMAP.Port)
	s.imapTLS = tlsIndex(acc.IMAP.TLS)
	s.smtpHost = acc.SMTP.Host
	s.smtpPort = fmt.Sprint(acc.SMTP.Port)
	s.smtpTLS = tlsIndex(acc.SMTP.TLS)
	s.found = &discoveredAccount{Account: *acc, Source: "这台设备上已保存的账户设置"}
	a.setup = s
	a.err = ""
	a.authHint = nil
	a.authHintAccount = ""
	if a.win != nil {
		a.win.Invalidate()
	}
}

func (a *app) reauthView(c *ui.Context) {
	s := a.setup
	if s == nil {
		return
	}
	t := c.Theme()
	acc := a.accountByID(s.reauthID)
	if acc == nil {
		ui.Text(c, "账户已被移除。").FontSize(13)
		return
	}
	oauthProvider := oauthProviderForAccount(*acc)
	ui.Column(c).Width(560).Gap(16).Children(func() {
		ui.Text(c, "重新登录").FontSize(28).FontWeight(600).LetterSpacing(-0.28)
		ui.Text(c, fmt.Sprintf("%s · %s", acc.Email, providerLabel(*acc))).FontSize(12).TextColor(t.TextMuted)
		panel := uiPanel(c, 24)
		panel.Children(func() {
			ui.Column(c).Gap(16).Children(func() {
				if acc.Auth == "oauth2" || oauthProvider == "outlook" {
					ui.Text(c, "这个账户使用 OAuth2 授权。请点击下面的账号登录按钮重新授权，账户和本地邮件不会被删除。").FontSize(12).TextColor(t.TextMuted).Wrap()
				} else {
					ui.Text(c, "为了继续收发邮件，请重新输入密码或客户端授权码。账户和本地邮件不会被删除。").FontSize(12).TextColor(t.TextMuted).Wrap()
					ui.Column(c).Gap(8).Children(func() {
						uiFieldLabel(c, "密码 / 客户端授权码")
						uiField(c, &s.password).Placeholder("密码或授权码").Password()
					})
				}
				if s.hint != nil {
					a.authHintCard(c, s.hint)
				} else if s.err != "" {
					ui.Text(c, s.err).FontSize(12).TextColor(t.Danger).Wrap()
				}
				if acc.Provider == "qq" || hasSuffixEmail(acc.Email, "@qq.com") {
					a.qqLoginCard(c)
				}
				if s.oauthSetup {
					a.setupOAuthCard(c, oauthProvider)
				}
				if oauthProvider != "" && !s.oauthSetup {
					label := "使用 Google 账号登录"
					if oauthProvider == "outlook" {
						label = "使用 Microsoft 账号登录"
					}
					uiQuietButton(c, label, func() { a.startOAuth(oauthProvider) })
					if oauthProvider == "gmail" && !a.oauthConfigured("gmail") {
						ui.Text(c, "首次使用 Google 账号授权需要填写一次自己的 OAuth 客户端 ID，也可以直接用应用专用密码登录。").FontSize(12).TextColor(t.TextMuted).Wrap()
					}
				}
				ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
					ui.Spacer(c)
					uiQuietButton(c, "取消", func() { a.setup = nil })
					label := "重新登录"
					if oauthProvider == "outlook" {
						label = "使用 Microsoft 账号登录"
					}
					btn := ui.PrimaryButton(c, label).FontSize(14).Height(38).Radius(8)
					if s.testing || s.discovering {
						btn = ui.PrimaryButton(c, "正在登录…").FontSize(14).Height(38).Radius(8).Disabled(true)
					}
					if btn.Clicked() {
						if oauthProvider == "outlook" {
							a.startOAuth("outlook")
							return
						}
						if s.password == "" && acc.Auth != "oauth2" {
							s.err = "请填写密码或客户端授权码"
							return
						}
						s.username = acc.Username
						a.finishSetup(*acc)
					}
				})
			})
		})
	})
}

// hasSuffixEmail is a small helper for the re-login page, where the account
// may have no provider recorded.
func hasSuffixEmail(email, suffix string) bool {
	return strings.HasSuffix(strings.ToLower(strings.TrimSpace(email)), suffix)
}

func providerLabel(acc Account) string {
	if webBuild {
		return "JMAP 网页邮箱"
	}
	if acc.Provider != "" && acc.Provider != "custom" {
		if provider, ok := mail.ProviderForEmail(acc.Email); ok && provider.Name != "" {
			return provider.Name
		}
		switch acc.Provider {
		case "gmail":
			return "Gmail"
		case "outlook":
			return "Outlook / Microsoft 365"
		}
		return acc.Provider
	}
	return "IMAP / SMTP"
}

func oauthProviderForEmail(email string) string {
	provider, ok := mail.ProviderForEmail(email)
	if !ok {
		return ""
	}
	switch provider.ID {
	case "gmail", "outlook":
		return provider.ID
	}
	return ""
}

// oauthProviderForAccount also recognises custom domains hosted by Gmail or
// Microsoft 365, whose address domain has no provider preset of its own.
func oauthProviderForAccount(acc Account) string {
	switch strings.ToLower(strings.TrimSpace(acc.Provider)) {
	case "gmail", "google":
		return "gmail"
	case "outlook", "microsoft":
		return "outlook"
	}
	return oauthProviderForEmail(acc.Email)
}

func (a *app) finishSetup(acc Account) {
	s := a.setup
	if acc.ID == "" {
		acc.ID = newAccountID(acc.Email)
	}
	if acc.Name == "" {
		acc.Name = displayNameFromEmail(acc.Email)
	}
	if s.manual {
		acc.IMAP = Server{Host: strings.TrimSpace(s.imapHost), Port: atoiDefault(s.imapPort, 993), TLS: tlsFromIndex(s.imapTLS)}
		acc.SMTP = Server{Host: strings.TrimSpace(s.smtpHost), Port: atoiDefault(s.smtpPort, 465), TLS: tlsFromIndex(s.smtpTLS)}
		acc.Username = s.username
		if strings.TrimSpace(acc.IMAP.Host) == "" {
			s.testing = false
			s.err = "请填写 IMAP 服务器地址"
			a.win.Invalidate()
			return
		}
	}
	acc.Username = strings.TrimSpace(s.username)
	if acc.Username == "" {
		acc.Username = acc.Email
	}
	secret := s.password
	if acc.Auth == "oauth2" {
		secret = a.secretForAccount(&acc)
	}
	s.testing = true
	s.err = ""
	s.hint = nil
	a.win.Invalidate()

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 35*time.Second)
		defer cancel()
		result, err := mailLogin(ctx, toMailAccount(acc), secret)
		if err != nil {
			mailAccount := toMailAccount(acc)
			hint, _ := mail.DiagnoseError(mailAccount, err)
			if hint.Kind == "oauth-required" && !a.oauthConfigured("outlook") {
				suffix := "（本机还没有配置 Microsoft OAuth 客户端 ID）"
				hint.Summary += suffix
				hint.Steps = append([]string{"先到 设置 → OAuth 登录 填写 Microsoft 客户端 ID"}, hint.Steps...)
			}
			a.win.Update(func() {
				s.testing = false
				s.err = hint.Summary
				s.hint = &hint
			})
			return
		}
		acc = fromMailAccount(result.Account)
		client := result.Client
		folders, err := client.ListFolders(ctx)
		if err != nil {
			_ = client.Close()
			a.win.Update(func() { a.setSetupError(s, acc, err) })
			return
		}
		inboxName := "INBOX"
		for _, f := range folders {
			if f.SpecialUse == mail.SpecialUseInbox {
				inboxName = f.Name
				break
			}
		}
		summaries, syncErr := client.SyncFolder(ctx, inboxName, 80)
		_ = client.Close()
		if syncErr != nil {
			a.win.Update(func() { a.setSetupError(s, acc, syncErr) })
			return
		}
		outFolders := make([]Folder, 0, len(folders))
		for _, f := range folders {
			outFolders = append(outFolders, fromMailFolder(f))
		}
		outMessages := make([]Message, 0, len(summaries))
		for _, m := range summaries {
			outMessages = append(outMessages, fromMailSummary(acc.ID, m))
		}
		// Persist the first sync so a cold start can show the mailbox offline.
		a.cacheFolders(acc.ID, outFolders)
		a.cacheSummaries(acc.ID, "inbox", summaries)
		wasReauth := s.mode == setupReauth
		a.win.Update(func() {
			s.testing = false
			s.username = acc.Username
			replaced := false
			for i := range a.accounts {
				if strings.EqualFold(a.accounts[i].Email, acc.Email) {
					a.accounts[i] = acc
					replaced = true
					break
				}
			}
			if !replaced {
				a.accounts = append(a.accounts, acc)
			}
			a.activeAccount = acc.ID
			if acc.Auth != "oauth2" {
				a.rememberSecret(acc.ID, secret)
			} else {
				a.secrets[acc.ID] = ""
				platformSecretDelete("account:" + acc.ID)
			}
			a.saveState()
			a.authHint = nil
			a.authHintAccount = ""
			a.err = ""
			if wasReauth {
				// Keep the reading position; the mailboxes did not change.
				a.setup = nil
				a.status = "已重新登录"
				a.sync()
				return
			}
			a.folders = a.withUnified(withStandardFolders(outFolders))
			a.messages = outMessages
			a.selected = 0
			if len(outMessages) == 0 {
				a.selected = -1
			}
			a.folder = "inbox"
			a.setup = nil
			a.status = "账户已添加"
		})
	}()
}

func (a *app) setSetupError(s *setupState, acc Account, err error) {
	if s == nil {
		return
	}
	s.testing = false
	hint, ok := mail.DiagnoseError(toMailAccount(acc), err)
	if ok {
		s.err = hint.Summary
		s.hint = &hint
		return
	}
	s.err = connectionError(err)
	s.hint = nil
}

func (a *app) setSyncError(acc Account, err error) {
	a.authHint = nil
	a.authHintAccount = ""
	if hint, ok := mail.DiagnoseError(toMailAccount(acc), err); ok && hint.Kind != "unknown" {
		a.err = hint.Summary
		a.authHint = &hint
		a.authHintAccount = acc.ID
		return
	}
	a.err = connectionError(err)
}

// setReauthNeeded is used when the stored credential is gone entirely: the
// account still exists, but there is nothing to try.
func (a *app) setReauthNeeded(acc Account) {
	a.status = "需要重新登录"
	hint, _ := mail.DiagnoseError(toMailAccount(acc), fmt.Errorf("%w: stored credential is empty", mail.ErrAuth))
	a.err = hint.Summary
	a.authHint = &hint
	a.authHintAccount = acc.ID
}

func connectionError(err error) string {
	if err == nil {
		return ""
	}
	msg := err.Error()
	lower := strings.ToLower(msg)
	switch {
	case strings.Contains(lower, "authentication") || strings.Contains(lower, "invalid credentials") || strings.Contains(lower, "login"):
		return "登录失败：请确认邮箱地址和密码或客户端授权码是否正确。"
	case strings.Contains(lower, "timeout") || strings.Contains(lower, "deadline"):
		return "连接超时：请检查网络或代理设置。"
	case strings.Contains(lower, "certificate") || strings.Contains(lower, "tls"):
		return "安全连接失败：请检查服务器地址和 SSL/STARTTLS 设置。"
	}
	return "连接失败：" + msg
}

func (a *app) settingsView(c *ui.Context) {
	s := a.setup
	if s == nil {
		return
	}
	t := c.Theme()
	ui.Column(c).Width(760).AlignSelf(ui.Center).Gap(24).Children(func() {
		ui.Column(c).Gap(4).Children(func() {
			ui.Text(c, "设置").FontSize(28).FontWeight(600).LetterSpacing(-0.28)
			ui.Text(c, "账户、外观和本地数据").FontSize(12).TextColor(t.TextMuted)
		})

		accounts := uiPanel(c, 24)
		accounts.Children(func() {
			ui.Column(c).Gap(16).Children(func() {
				ui.Text(c, "账户").FontSize(14).FontWeight(600)
				for _, acc := range a.accounts {
					acc := acc
					ui.Row(c).Gap(12).AlignItems(ui.Center).Children(func() {
						uiAvatar(c, acc.Name, 32, false)
						ui.Column(c).Gap(4).Grow(1).Children(func() {
							ui.Text(c, acc.Name).FontSize(14).FontWeight(500)
							ui.Text(c, acc.Email).FontSize(12).TextColor(t.TextMuted)
						})
						ui.Text(c, providerLabel(acc)).FontSize(12).TextColor(t.TextMuted)
						if acc.ID != "demo" {
							uiQuietButton(c, "重新登录", func() { a.beginReauth(acc.ID) })
							if s.confirmRemove == acc.ID {
								uiQuietButton(c, "确认移除", func() {
									a.setup.confirmRemove = ""
									a.removeAccount(acc.ID)
								})
								uiQuietButton(c, "取消", func() { a.setup.confirmRemove = "" })
							} else {
								uiQuietButton(c, "移除", func() { a.setup.confirmRemove = acc.ID })
							}
						}
					})
				}
				ui.Row(c).Children(func() {
					uiQuietButton(c, "添加账户", func() { a.setup = newSetupState() })
				})
			})
		})

		a.settingsOAuthCard(c)
		a.settingsSignaturesCard(c)

		appearance := uiPanel(c, 24)
		appearance.Children(func() {
			ui.Column(c).Gap(16).Children(func() {
				ui.Text(c, "外观").FontSize(14).FontWeight(600)
				if ui.Segmented(c, &a.themeMode, "跟随系统", "浅色", "深色").Changed() {
					a.applyTheme()
					a.saveState()
					a.refresh()
				}
				ui.Divider(c)
				ui.Row(c).Gap(16).AlignItems(ui.Center).Children(func() {
					ui.Column(c).Gap(4).Grow(1).Children(func() {
						ui.Text(c, "会话视图").FontSize(14).FontWeight(500)
						ui.Text(c, "把同一主题的往来邮件合并成一行").FontSize(12).TextColor(t.TextMuted)
					})
					if ui.Switch(c, &a.threadView).Changed() {
						a.selected = 0
						a.selectedIDs.Clear()
						a.refresh()
					}
				})
				ui.Row(c).Gap(16).AlignItems(ui.Center).Children(func() {
					ui.Column(c).Gap(4).Grow(1).Children(func() {
						ui.Text(c, "自动显示图片").FontSize(14).FontWeight(500)
						ui.Text(c, "加载邮件中的远程图片；关闭后只在你点击时加载").FontSize(12).TextColor(t.TextMuted)
					})
					if ui.Switch(c, &a.autoLoadImages).Changed() {
						a.saveState()
						a.refresh()
					}
				})
			})
		})

		a.settingsTrustedSendersCard(c)
		a.settingsShortcutsCard(c)

		about := uiPanel(c, 24)
		about.Children(func() {
			ui.Column(c).Gap(12).Children(func() {
				ui.Text(c, "关于").FontSize(14).FontWeight(600)
				ui.Text(c, fmt.Sprintf("AE Mail %s · 本地优先 · 无遥测 · 邮件只与你的邮件服务器通信", mygo.App.Version())).FontSize(12).TextColor(t.TextMuted)
				ui.Text(c, "隐私：不收集、不上传任何邮件或使用数据；账户密码保存在 Windows 凭据管理器；邮件缓存只保存在本机。").FontSize(12).TextColor(t.TextMuted).Wrap()
				if dir := a.cacheDir; dir != "" && a.cacheErr == "" {
					ui.Text(c, "本地缓存："+dir).FontSize(12).TextColor(t.TextMuted).Wrap()
				}
				ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
					uiQuietButton(c, "检查更新", func() { a.checkUpdates() })
					if a.pendingUpdate != nil && !a.installingUpdate {
						uiQuietButton(c, "下载并安装", func() { a.installUpdate() })
					}
					ui.Text(c, a.updateStatus).FontSize(12).TextColor(t.TextMuted)
				})
			})
		})
	})
}

func (a *app) settingsOAuthCard(c *ui.Context) {
	t := c.Theme()
	p := uiPanel(c, 24)
	p.Children(func() {
		ui.Column(c).Gap(16).Children(func() {
			ui.Column(c).Gap(4).Children(func() {
				ui.Text(c, "OAuth 登录（可选）").FontSize(14).FontWeight(600)
				ui.Text(c, "Gmail 可以使用应用专用密码；Outlook 已停用基本认证，必须使用 Microsoft 账号授权。客户端 ID 只保存在这台电脑的配置文件中。").FontSize(12).TextColor(t.TextMuted).Wrap()
			})
			a.inlineField(c, "Google 客户端 ID", &a.oauthGoogleID, "xxxx.apps.googleusercontent.com")
			ui.Row(c).Gap(12).AlignItems(ui.Center).Children(func() {
				ui.Text(c, "Google 客户端密钥").FontSize(12).TextColor(t.TextMuted).Width(112)
				uiField(c, &a.oauthGoogleSecret).Grow(1).Placeholder("GOCSPX-…").Password()
			})
			a.inlineField(c, "Microsoft 客户端 ID", &a.oauthMicrosoftID, "00000000-0000-0000-0000-000000000000")
			ui.Text(c, "Google：在 Cloud Console 创建「桌面应用」OAuth 客户端。Microsoft：在 Entra 创建「移动和桌面应用程序」，启用 IMAP.AccessAsUser.All 并允许公共客户端流。").FontSize(12).TextColor(t.TextMuted).Wrap()
			ui.Row(c).Gap(12).AlignItems(ui.Center).Children(func() {
				uiQuietButton(c, "保存 OAuth 设置", func() {
					a.saveState()
					a.status = "OAuth 设置已保存"
				})
				ui.Text(c, "保存后重新打开登录页即可使用账号登录。").FontSize(12).TextColor(t.TextMuted)
			})
		})
	})
}

func (a *app) settingsSignaturesCard(c *ui.Context) {
	t := c.Theme()
	p := uiPanel(c, 24)
	p.Children(func() {
		ui.Column(c).Gap(16).Children(func() {
			ui.Column(c).Gap(4).Children(func() {
				ui.Text(c, "邮件签名").FontSize(14).FontWeight(600)
				ui.Text(c, "写信、回复和转发时自动附在正文末尾（RFC 3676 格式）。").FontSize(12).TextColor(t.TextMuted)
			})
			if len(a.accounts) == 0 {
				ui.Text(c, "尚未添加账户，添加后可为每个邮箱分别设置签名。").FontSize(12).TextColor(t.TextMuted).Wrap()
				return
			}
			for i := range a.accounts {
				if i > 0 {
					ui.Divider(c)
				}
				acc := a.accounts[i]
				accKey := acc.ID
				if accKey == "" {
					accKey = fmt.Sprintf("idx-%d", i)
				}
				ui.Column(c).FillWidth().Gap(12).Children(func() {
					ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
						ui.Text(c, acc.Name).FontSize(14).FontWeight(500)
						ui.Text(c, acc.Email).FontSize(12).TextColor(t.TextMuted)
					})
					uiTextArea(c, &a.accounts[i].Signature).
						FillWidth().MinHeight(88).Placeholder("例如：此致，\n你的名字")
					ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
						if acc.ID != "" && a.sigSavedAccount == acc.ID {
							ui.Row(c).Gap(4).AlignItems(ui.Center).Children(func() {
								ui.Icon(c, icon("check")).FontSize(14).TextColor(t.Success)
								ui.Text(c, "已保存").FontSize(12).TextColor(t.Success)
							})
						}
						ui.Spacer(c)
						uiQuietButtonDisabled(c.Key("sig-clear-"+accKey), "清空", acc.Signature == "", func() {
							a.clearAccountSignature(i)
						})
						uiQuietButton(c.Key("sig-save-"+accKey), "保存签名", func() {
							a.saveAccountSignature(acc.ID)
						})
					})
				})
			}
		})
	})
}

func (a *app) settingsTrustedSendersCard(c *ui.Context) {
	t := c.Theme()
	s := a.setup
	senders := sortedTrustedSenders(a.trustedSenders)
	p := uiPanel(c, 24)
	p.Children(func() {
		ui.Column(c).Gap(16).Children(func() {
			ui.Row(c).Gap(16).AlignItems(ui.Start).Children(func() {
				ui.Column(c).Gap(4).Grow(1).Children(func() {
					ui.Text(c, "远程图片信任发件人").FontSize(14).FontWeight(600)
					ui.Text(c, "即使关闭「自动显示图片」，仍自动加载这些发件人邮件中的远程图片。").FontSize(12).TextColor(t.TextMuted).Wrap()
				})
				if len(senders) > 1 {
					uiQuietButton(c, "清空全部", func() {
						a.clearTrustedSenders()
						if s != nil {
							s.trustedErr = ""
						}
					})
				}
			})
			if len(senders) == 0 {
				ui.Text(c, "尚未添加受信任的发件人；在邮件阅读页点击「始终信任此发件人」或下方手动添加").FontSize(12).TextColor(t.TextMuted).Wrap()
			} else {
				ui.Column(c).FillWidth().Gap(4).Children(func() {
					for _, sender := range senders {
						sender := sender
						ui.Row(c.Key("trusted-row-"+sender)).Gap(12).AlignItems(ui.Center).Padding(8, 12).Radius(8).Background(uiMutedSurface(t)).Children(func() {
							ui.Icon(c, icon("shield-check")).FontSize(14).TextColor(t.Success)
							ui.Text(c, sender).FontSize(14).Grow(1).SingleLine()
							uiQuietButton(c.Key("trusted-remove-"+sender), "移除", func() {
								a.removeTrustedSender(sender)
								if s != nil {
									s.trustedErr = ""
								}
							})
						})
					}
				})
			}
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				input := uiField(c, &a.newTrustedSender).Grow(1).Placeholder("sender@example.com")
				if input.Submitted() {
					a.submitTrustedSender()
				}
				uiQuietButton(c, "添加", a.submitTrustedSender)
			})
			if s != nil && s.trustedErr != "" {
				ui.Text(c, s.trustedErr).FontSize(12).TextColor(t.Danger).Wrap()
			}
		})
	})
}

func (a *app) settingsShortcutsCard(c *ui.Context) {
	t := c.Theme()
	p := uiPanel(c, 24)
	p.Children(func() {
		ui.Column(c).Gap(12).Children(func() {
			ui.Column(c).Gap(4).Children(func() {
				ui.Text(c, "快捷键").FontSize(14).FontWeight(600)
				ui.Text(c, "在邮件列表或阅读窗格中使用。").FontSize(12).TextColor(t.TextMuted)
			})
			for _, row := range [][2]string{
				{"J / K", "下一封 / 上一封"},
				{"C", "写邮件"},
				{"R / A", "回复 / 全部回复"},
				{"F", "转发"},
				{"U / Ctrl + Shift + U", "切换已读/未读"},
				{"E", "归档"},
				{"Shift + 3", "删除"},
				{"S", "星标"},
				{"/", "聚焦搜索"},
				{"Ctrl + F", "聚焦搜索"},
				{"Ctrl + N", "写邮件"},
				{"Ctrl + R", "同步"},
				{"Ctrl + Enter", "写信窗口发送"},
			} {
				row := row
				ui.Row(c).Gap(16).AlignItems(ui.Center).Children(func() {
					ui.Text(c, row[0]).FontSize(12).FontWeight(500).Width(176).SingleLine()
					ui.Text(c, row[1]).FontSize(12).TextColor(t.TextMuted)
				})
			}
		})
	})
}

// sortedTrustedSenders returns normalized, deduplicated, alphabetically sorted
// sender addresses from m.
func sortedTrustedSenders(m map[string]bool) []string {
	if len(m) == 0 {
		return nil
	}
	seen := make(map[string]bool, len(m))
	out := make([]string, 0, len(m))
	for sender, ok := range m {
		if !ok {
			continue
		}
		key := normalizeSenderEmail(sender)
		if key == "" || seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, key)
	}
	sort.Strings(out)
	return out
}

// normalizeTrustedSenderInput normalizes and validates a user-entered sender email.
func normalizeTrustedSenderInput(raw string) (string, bool) {
	key := normalizeSenderEmail(raw)
	if key == "" || strings.ContainsAny(key, " \t\r\n") {
		return "", false
	}
	at := strings.IndexByte(key, '@')
	if at <= 0 || at == len(key)-1 || strings.Count(key, "@") != 1 {
		return "", false
	}
	return key, true
}

func (a *app) saveAccountSignature(accountID string) {
	a.sigSavedAccount = accountID
	a.saveState()
}

func (a *app) clearAccountSignature(idx int) {
	if idx < 0 || idx >= len(a.accounts) {
		return
	}
	accID := a.accounts[idx].ID
	a.accounts[idx].Signature = ""
	if a.sigSavedAccount == accID {
		a.sigSavedAccount = ""
	}
	a.saveState()
}

func (a *app) submitTrustedSender() {
	if a.addTrustedSender(a.newTrustedSender) {
		if a.setup != nil {
			a.setup.trustedErr = ""
		}
		return
	}
	if a.setup != nil {
		a.setup.trustedErr = "请输入有效的发件人邮箱地址（例如 sender@example.com）"
	}
}

func (a *app) addTrustedSender(raw string) bool {
	key, ok := normalizeTrustedSenderInput(raw)
	if !ok {
		return false
	}
	if a.trustedSenders == nil {
		a.trustedSenders = map[string]bool{}
	}
	a.trustedSenders[key] = true
	a.newTrustedSender = ""
	a.saveState()
	return true
}

func (a *app) removeTrustedSender(sender string) {
	key := normalizeSenderEmail(sender)
	if key == "" || a.trustedSenders == nil {
		return
	}
	delete(a.trustedSenders, key)
	for k := range a.trustedSenders {
		if normalizeSenderEmail(k) == key {
			delete(a.trustedSenders, k)
		}
	}
	a.saveState()
}

func (a *app) clearTrustedSenders() {
	if len(a.trustedSenders) == 0 {
		return
	}
	a.trustedSenders = map[string]bool{}
	a.saveState()
}

func atoiDefault(s string, def int) int {
	var n int
	_, err := fmt.Sscanf(strings.TrimSpace(s), "%d", &n)
	if err != nil || n <= 0 {
		return def
	}
	return n
}

func tlsFromIndex(i int) string {
	if i == 1 {
		return "starttls"
	}
	return "ssl"
}

func tlsIndex(mode string) int {
	if strings.EqualFold(strings.TrimSpace(mode), "starttls") {
		return 1
	}
	return 0
}
