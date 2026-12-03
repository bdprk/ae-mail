package main

import (
	"context"
	"fmt"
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
	if s.mode == setupAdd && s.step == 0 {
		// The sign-in page is always white, whatever theme the app uses
		// afterwards; it is the first thing a new user sees.
		c.SetTheme(ui.LightTheme())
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
	bg := ui.Hex("#f7f9fc")
	if s.mode == setupAdd && s.step == 0 {
		bg = ui.Hex("#ffffff")
	}
	if t.Dark {
		bg = ui.Hex("#161719")
	}
	ui.Column(c).Fill().Background(bg).Children(func() {
		if a.win != nil {
			a.windowControls(c, a.win)
		} else {
			a.windowControlStrip(c, a.chrome)
		}
		if s.mode == setupAdd && s.step == 0 {
			ui.Column(c).Fill().Justify(ui.Center).AlignItems(ui.Center).Padding(24, 20).Gap(20).DragWindow().Children(func() {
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
			stepCol := ui.Column(c).Width(940).Margin(0, ui.Auto).AlignItems(ui.Center).Padding(28, 20, 48, 20).Gap(18)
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
	brand := ui.Column(c).AlignItems(ui.Center).Gap(8)
	brand.Children(func() {
		ui.Image(c, logoBitmap).Size(58, 58).Radius(15)
		ui.Text(c, "AE Mail").FontSize(24).Bold()
	})
	enterPose(c, brand, "setup-brand", 8)
}

func (a *app) setupTopBar(c *ui.Context) {
	ui.Row(c).Height(40).Padding(0, 16).DragWindow().AlignItems(ui.Center).Gap(10).Children(func() {
		if ui.Button(c, "").Label("返回").Tooltip("返回").Children(func() {
			ui.Icon(c, icon("arrow-left")).FontSize(17)
		}).Clicked() {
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
	ui.Text(c, "登录你的邮箱").FontSize(28).Bold()
}

func (a *app) setupAddressStep(c *ui.Context) {
	t := c.Theme()
	s := a.setup
	provider, hasProvider := mail.ProviderForEmail(s.email)
	passwordPlaceholder := "密码 / 客户端授权码"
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
	oauthProvider := oauthProviderForEmail(strings.TrimSpace(s.email))
	gmailAppPassword := isGmail && !s.appPassword && !a.oauthConfigured("gmail")
	ui.Column(c).Width(430).MaxWidth(430).AlignSelf(ui.Center).Gap(12).Children(func() {
		ui.TextInput(c, &s.email).Placeholder("邮箱账号").FontSize(13)
		if !isOutlook && (!isGmail || s.appPassword || gmailAppPassword) {
			ui.TextInput(c, &s.password).Placeholder(passwordPlaceholder).FontSize(13).Password()
		}

		if s.hint != nil {
			a.authHintCard(c, s.hint)
		} else if s.err != "" {
			ui.Text(c, s.err).FontSize(12).TextColor(t.Danger).Wrap()
		}
		if hasProvider && provider.Note != "" {
			ui.Text(c, provider.Note).FontSize(11).TextColor(t.TextMuted).Wrap()
		}
		if oauthProvider != "" {
			switch {
			case s.oauthSetup:
				a.setupOAuthCard(c, oauthProvider)
			case oauthProvider == "gmail" && !s.appPassword && !gmailAppPassword:
				if ui.Button(c, "改用应用专用密码").FontSize(11).Clicked() {
					s.appPassword = true
				}
			case oauthProvider == "gmail" && (s.appPassword || gmailAppPassword):
				if ui.Button(c, "改用 Google 账号授权").FontSize(11).Clicked() {
					s.appPassword = false
					s.oauthSetup = true
				}
				if gmailAppPassword {
					a.appPasswordShortcutCard(c)
				}
			}
		}
		ui.Row(c).Gap(10).Justify(ui.End).Children(func() {
			if len(a.accounts) > 0 {
				if ui.Button(c, "取消").Clicked() {
					a.setup = nil
					// The rest of this pass has no setup state to read.
					return
				}
			}
			label := "登录"
			switch {
			case isOutlook:
				label = "使用 Microsoft 账号登录"
			case isGmail && !s.appPassword && !gmailAppPassword:
				label = "使用 Google 账号登录"
			}
			btn := ui.PrimaryButton(c, label)
			if a.setup.discovering || a.setup.testing {
				btn = ui.PrimaryButton(c, "正在登录…").Disabled(true)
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
	ui.Text(c, "Outlook 直接使用 Microsoft 账号登录（已内置客户端，无需注册）；Gmail 未配置 OAuth 时推荐应用专用密码。QQ / 163 请先在网页版开启 IMAP/SMTP，再填写客户端授权码。").FontSize(11.5).TextColor(t.TextMuted)
}

// authHintCard renders the provider's explanation and steps for a failed
// sign-in. It is used on the sign-in page, the settings re-login page and the
// main window's error banner, so a failure always reads the same way.
func (a *app) authHintCard(c *ui.Context, hint *mail.AuthHint) {
	t := c.Theme()
	ui.Box(c).FillWidth().Radius(12).Background(ui.RGBA(214, 69, 69, 0.08)).Border(1, ui.RGBA(214, 69, 69, 0.25)).Padding(12, 12).Children(func() {
		ui.Column(c).Gap(6).Children(func() {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Icon(c, icon("circle-alert")).FontSize(13).TextColor(t.Danger)
				ui.Text(c, hint.Summary).FontSize(12).Bold().TextColor(t.Danger).Grow(1).Wrap()
			})
			for i, step := range hint.Steps {
				ui.Text(c, fmt.Sprintf("%d. %s", i+1, step)).FontSize(11.5).TextColor(t.TextMuted).Wrap()
			}
			if hint.Link != "" {
				if ui.Button(c, hint.LinkLabel).FontSize(11.5).Clicked() {
					_ = mygo.Shell.OpenExternal(hint.Link)
				}
			}
		})
	})
}

// appPasswordShortcutCard explains the zero-setup Gmail path: with 2-Step
// Verification on, an app password signs in immediately, no OAuth
// client needed.
func (a *app) appPasswordShortcutCard(c *ui.Context) {
	t := c.Theme()
	ui.Box(c).FillWidth().Radius(12).Background(ui.RGBA(47, 111, 237, 0.06)).Border(1, ui.RGBA(47, 111, 237, 0.2)).Padding(12).Children(func() {
		ui.Column(c).Gap(6).Children(func() {
			ui.Text(c, "Gmail 捷径：应用专用密码").FontSize(12).Bold()
			ui.Text(c, "开启两步验证后生成 16 位应用专用密码，粘贴到密码框即可登录，无需注册 OAuth 客户端。").FontSize(11).TextColor(t.TextMuted).Wrap()
			if ui.Button(c, "生成应用专用密码").FontSize(11.5).Clicked() {
				_ = mygo.Shell.OpenExternal("https://myaccount.google.com/apppasswords")
			}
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
		body = "Gmail 授权需要一个 Google「桌面应用」OAuth 客户端，并在 Google Cloud Console 启用 Gmail API、把邮箱加入测试用户。"
		placeholder = "xxxx.apps.googleusercontent.com"
		link = "https://console.cloud.google.com/apis/credentials"
		linkLabel = "打开 Google Cloud Console"
	}
	ui.Box(c).FillWidth().Radius(12).Background(ui.RGBA(47, 111, 237, 0.08)).Border(1, ui.RGBA(47, 111, 237, 0.25)).Padding(12).Children(func() {
		ui.Column(c).Gap(8).Children(func() {
			ui.Text(c, title).FontSize(12.5).Bold()
			ui.Text(c, body).FontSize(11).TextColor(t.TextMuted).Wrap()
			ui.TextInput(c, &s.oauthClientID).Placeholder(placeholder).FontSize(12)
			if google {
				ui.TextInput(c, &s.oauthClientSecret).Placeholder("客户端密钥 GOCSPX-…").FontSize(12).Password()
			}
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				if ui.PrimaryButton(c, "保存并登录").FontSize(11.5).Clicked() {
					a.saveSetupOAuth(provider)
				}
				if ui.Button(c, linkLabel).FontSize(11).Clicked() {
					_ = mygo.Shell.OpenExternal(link)
				}
				ui.Spacer(c)
				if ui.Button(c, "取消").FontSize(11).Clicked() {
					s.oauthSetup = false
					s.err = ""
					if a.win != nil {
						a.win.Invalidate()
					}
				}
			})
			ui.Text(c, "客户端 ID 只保存在这台电脑的 accounts.json 中，不会上传。").FontSize(10).TextColor(t.TextMuted)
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
				s.err = "OAuth 登录失败：" + oauthErrorText(err)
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

	if s.found != nil {
		ui.Box(c).FillWidth().Radius(12).Background(ui.RGBA(47, 158, 91, 0.10)).Border(1, ui.RGBA(47, 158, 91, 0.35)).Padding(12, 14).Children(func() {
			ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
				ui.Icon(c, icon("check")).FontSize(16).TextColor(t.Success)
				ui.Column(c).Gap(1).Children(func() {
					ui.Text(c, "已自动找到账户设置").FontSize(13).Bold()
					ui.Text(c, fmt.Sprintf("来源：%s", s.found.Source)).FontSize(11).TextColor(t.TextMuted)
				})
				ui.Spacer(c)
				label := "展开"
				if s.showDetail {
					label = "收起"
				}
				if ui.Button(c, label).FontSize(12).Clicked() {
					s.showDetail = !s.showDetail
				}
			})
			if s.showDetail && s.found.Note != "" {
				ui.Text(c, s.found.Note).FontSize(11.5).TextColor(t.TextMuted).Padding(8, 0, 0, 0).Wrap()
			}
		})
	}
	if s.hint != nil {
		a.authHintCard(c, s.hint)
	} else if s.err != "" {
		ui.Box(c).FillWidth().Radius(12).Background(ui.RGBA(214, 69, 69, 0.08)).Border(1, ui.RGBA(214, 69, 69, 0.25)).Padding(12, 14).Children(func() {
			ui.Text(c, s.err).FontSize(12).TextColor(t.Danger).Wrap()
		})
	}

	ui.Row(c).FillWidth().Gap(18).AlignItems(ui.Start).Children(func() {
		// Left: protocol choice, as Thunderbird's IMAP/POP3 cards.
		ui.Column(c).Width(290).Gap(10).Children(func() {
			ui.Box(c).FillWidth().Radius(12).Background(ui.RGBA(47, 111, 237, 0.10)).Border(2, t.Accent).Padding(14).Children(func() {
				ui.Column(c).Gap(5).Children(func() {
					ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
						ui.Icon(c, icon("inbox")).FontSize(18).TextColor(t.Accent)
						ui.Text(c, "IMAP").FontSize(15).Bold()
						ui.Spacer(c)
						ui.Badge(c, "推荐")
					})
					ui.Text(c, "保持文件夹和邮件在服务器上同步").FontSize(11.5).TextColor(t.TextMuted).Wrap()
				})
			})
			ui.Box(c).FillWidth().Radius(12).Background(t.Surface).Border(1, t.Border).Padding(14).Opacity(0.55).Children(func() {
				ui.Column(c).Gap(5).Children(func() {
					ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
						ui.Icon(c, icon("archive")).FontSize(18).TextColor(t.TextMuted)
						ui.Text(c, "POP3").FontSize(15).Bold().TextColor(t.TextMuted)
					})
					ui.Text(c, "将邮件保存到本机（第一版暂不支持）").FontSize(11.5).TextColor(t.TextMuted).Wrap()
				})
			})
		})

		// Right: server summary.
		ui.Box(c).Grow(1).Radius(14).Background(t.Surface).Border(1, t.Border).Padding(18).Children(func() {
			ui.Column(c).Gap(14).Children(func() {
				ui.Row(c).Gap(10).Children(func() {
					a.serverCard(c, "收件", "IMAP", "inbox", acc.IMAP)
					a.serverCard(c, "发件", "SMTP", "send", acc.SMTP)
				})
				ui.Divider(c)
				ui.Column(c).Gap(8).Children(func() {
					ui.Text(c, "所有服务器").FontSize(12).Bold().TextColor(t.TextMuted)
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
					ui.Column(c).Gap(8).Children(func() {
						ui.Text(c, "手动配置").FontSize(12).Bold().TextColor(t.TextMuted)
						a.inlineField(c, "IMAP 服务器", &s.imapHost, "imap.example.com")
						a.inlineField(c, "IMAP 端口", &s.imapPort, "993")
						ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
							ui.Text(c, "IMAP 加密").FontSize(11).TextColor(t.TextMuted).Width(88)
							ui.Segmented(c, &s.imapTLS, "SSL/TLS", "STARTTLS")
						})
						a.inlineField(c, "SMTP 服务器", &s.smtpHost, "smtp.example.com")
						a.inlineField(c, "SMTP 端口", &s.smtpPort, "465")
						ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
							ui.Text(c, "SMTP 加密").FontSize(11).TextColor(t.TextMuted).Width(88)
							ui.Segmented(c, &s.smtpTLS, "SSL/TLS", "STARTTLS")
						})
					})
				}
				ui.Row(c).Justify(ui.End).Children(func() {
					label := "编辑配置"
					if s.manual {
						label = "收起配置"
					}
					if ui.Button(c, label).FontSize(12).Clicked() {
						s.manual = !s.manual
					}
				})
			})
		})
	})

	ui.Row(c).FillWidth().Gap(10).Justify(ui.End).Children(func() {
		if ui.Button(c, "后退").Clicked() {
			s.step = 0
		}
		btn := ui.PrimaryButton(c, "继续")
		if s.testing {
			btn = ui.PrimaryButton(c, "正在测试连接…").Disabled(true)
		}
		if btn.Clicked() {
			a.finishSetup(acc)
		}
	})
}

func (a *app) serverCard(c *ui.Context, title, kind, iconName string, srv Server) {
	t := c.Theme()
	ui.Box(c).Grow(1).Radius(10).Background(t.SurfaceHover).Padding(12).Children(func() {
		ui.Column(c).Gap(7).Children(func() {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Box(c).Size(28, 28).Radius(8).Background(t.Accent).Center().Children(func() {
					ui.Icon(c, icon(iconName)).FontSize(14).TextColor(t.AccentText)
				})
				ui.Column(c).Gap(1).Children(func() {
					ui.Text(c, title).FontSize(12).Bold()
					ui.Text(c, kind).FontSize(10.5).TextColor(t.TextMuted)
				})
			})
			ui.Row(c).Gap(6).Children(func() {
				ui.Icon(c, icon("server")).FontSize(12).TextColor(t.TextMuted)
				ui.Text(c, "服务器").FontSize(11).TextColor(t.TextMuted)
				ui.Text(c, srv.Host).FontSize(11.5).SingleLine().Grow(1)
			})
			ui.Row(c).Gap(6).Children(func() {
				ui.Icon(c, icon("globe")).FontSize(12).TextColor(t.TextMuted)
				ui.Text(c, "端口").FontSize(11).TextColor(t.TextMuted)
				ui.Text(c, fmt.Sprint(srv.Port)).FontSize(11.5)
			})
		})
	})
}

func (a *app) detailRow(c *ui.Context, label, ic, value string) {
	t := c.Theme()
	ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
		ui.Icon(c, icon(ic)).FontSize(13).TextColor(t.TextMuted)
		ui.Text(c, label).FontSize(11.5).TextColor(t.TextMuted).Width(64)
		ui.Text(c, value).FontSize(12)
	})
}

func (a *app) inlineField(c *ui.Context, label string, value *string, placeholder string) {
	t := c.Theme()
	ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
		ui.Text(c, label).FontSize(11).TextColor(t.TextMuted).Width(88)
		ui.TextInput(c, value).Grow(1).Placeholder(placeholder).FontSize(12)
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
	ui.Column(c).Width(560).Gap(14).Children(func() {
		ui.Text(c, "重新登录").FontSize(26).Bold()
		ui.Text(c, fmt.Sprintf("%s · %s", acc.Email, providerLabel(*acc))).FontSize(12).TextColor(t.TextMuted)
		ui.Box(c).FillWidth().Radius(14).Background(t.Surface).Border(1, t.Border).Padding(18).Children(func() {
			ui.Column(c).Gap(12).Children(func() {
				if acc.Auth == "oauth2" || oauthProvider == "outlook" {
					ui.Text(c, "这个账户使用 OAuth2 授权。请点击下面的账号登录按钮重新授权，账户和本地邮件不会被删除。").FontSize(12).TextColor(t.TextMuted).Wrap()
				} else {
					ui.Text(c, "为了继续收发邮件，请重新输入密码或客户端授权码。账户和本地邮件不会被删除。").FontSize(12).TextColor(t.TextMuted).Wrap()
					ui.TextInput(c, &s.password).Placeholder("密码 / 客户端授权码").FontSize(13).Password()
				}
				if s.hint != nil {
					a.authHintCard(c, s.hint)
				} else if s.err != "" {
					ui.Text(c, s.err).FontSize(12).TextColor(t.Danger).Wrap()
				}
				if s.oauthSetup {
					a.setupOAuthCard(c, oauthProvider)
				}
				if oauthProvider != "" && !s.oauthSetup {
					label := "使用 Google 账号登录"
					if oauthProvider == "outlook" {
						label = "使用 Microsoft 账号登录"
					}
					if ui.Button(c, label).FontSize(12).Clicked() {
						a.startOAuth(oauthProvider)
					}
					if oauthProvider == "gmail" && !a.oauthConfigured("gmail") {
						ui.Text(c, "首次使用 Google 账号授权需要填写一次自己的 OAuth 客户端 ID，也可以直接用应用专用密码登录。").FontSize(10.5).TextColor(t.TextMuted).Wrap()
					}
				}
				ui.Row(c).Gap(10).Justify(ui.End).Children(func() {
					if ui.Button(c, "取消").Clicked() {
						a.setup = nil
						return
					}
					label := "重新登录"
					if oauthProvider == "outlook" {
						label = "使用 Microsoft 账号登录"
					}
					btn := ui.PrimaryButton(c, label)
					if s.testing || s.discovering {
						btn = ui.PrimaryButton(c, "正在登录…").Disabled(true)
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

func providerLabel(acc Account) string {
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
		result, err := mail.Login(ctx, toMailAccount(acc), secret, mail.DefaultLoginOptions())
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
				_ = mygo.Secrets.Delete("account:" + acc.ID)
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
	ui.Column(c).Width(760).AlignSelf(ui.Center).Gap(16).Children(func() {
		ui.Text(c, "设置").FontSize(28).Bold()
		ui.Text(c, "账户、外观和本地数据").FontSize(13).TextColor(t.TextMuted)
		ui.Box(c).FillWidth().Radius(14).Background(t.Surface).Border(1, t.Border).Padding(18).Children(func() {
			ui.Column(c).Gap(12).Children(func() {
				ui.Text(c, "账户").FontSize(14).Bold()
				for _, acc := range a.accounts {
					acc := acc
					ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
						ui.Avatar(c, acc.Name, nil).Size(30, 30)
						ui.Column(c).Gap(1).Grow(1).Children(func() {
							ui.Text(c, acc.Name).FontSize(12.5).Bold()
							ui.Text(c, acc.Email).FontSize(11).TextColor(t.TextMuted)
						})
						ui.Text(c, acc.Provider).FontSize(11).TextColor(t.TextMuted)
						if acc.ID != "demo" {
							if ui.Button(c, "重新登录").FontSize(11.5).Clicked() {
								a.beginReauth(acc.ID)
							}
							if s.confirmRemove == acc.ID {
								if ui.Button(c, "确认移除").FontSize(11.5).TextColor(t.Danger).Clicked() {
									a.setup.confirmRemove = ""
									a.removeAccount(acc.ID)
								}
								if ui.Button(c, "取消").FontSize(11.5).Clicked() {
									a.setup.confirmRemove = ""
								}
							} else if ui.Button(c, "移除").FontSize(11.5).Clicked() {
								a.setup.confirmRemove = acc.ID
							}
						}
					})
				}
				if ui.Button(c, "添加账户").Clicked() {
					a.setup = newSetupState()
				}
			})
		})
		a.settingsOAuthCard(c)
		a.settingsSignaturesCard(c)
		ui.Box(c).FillWidth().Radius(14).Background(t.Surface).Border(1, t.Border).Padding(18).Children(func() {
			ui.Column(c).Gap(10).Children(func() {
				ui.Text(c, "外观").FontSize(14).Bold()
				ui.Text(c, "选择浅色、深色，或跟随 Windows。").FontSize(11.5).TextColor(t.TextMuted)
				if ui.Segmented(c, &a.themeMode, "跟随系统", "浅色", "深色").Changed() {
					a.applyTheme()
					a.saveState()
					a.refresh()
				}
				ui.Row(c).Gap(12).AlignItems(ui.Center).Children(func() {
					ui.Text(c, "会话视图").FontSize(12)
					ui.Text(c, "把同一主题的往来邮件合并成一行").FontSize(11.5).TextColor(t.TextMuted).Grow(1)
					if ui.Switch(c, &a.threadView).Changed() {
						a.selected = 0
						a.selectedIDs.Clear()
						a.refresh()
					}
				})
				ui.Row(c).Gap(12).AlignItems(ui.Center).Children(func() {
					ui.Text(c, "自动显示图片").FontSize(12)
					ui.Text(c, "加载邮件中的远程图片；关闭后只在你点击时加载").FontSize(11.5).TextColor(t.TextMuted).Grow(1)
					if ui.Switch(c, &a.autoLoadImages).Changed() {
						a.saveState()
						a.refresh()
					}
				})
			})
		})
		a.settingsTrustedSendersCard(c)
		a.settingsShortcutsCard(c)
		ui.Box(c).FillWidth().Radius(14).Background(t.Surface).Border(1, t.Border).Padding(18).Children(func() {
			ui.Column(c).Gap(8).Children(func() {
				ui.Text(c, "关于").FontSize(14).Bold()
				ui.Text(c, fmt.Sprintf("AE Mail %s · 本地优先 · 无遥测 · 邮件只与你的邮件服务器通信", mygo.App.Version())).FontSize(11.5).TextColor(t.TextMuted)
				ui.Text(c, "隐私：不收集、不上传任何邮件或使用数据；账户密码保存在 Windows 凭据管理器；邮件缓存只保存在本机。").FontSize(11.5).TextColor(t.TextMuted).Wrap()
				if dir := a.cacheDir; dir != "" && a.cacheErr == "" {
					ui.Text(c, "本地缓存："+dir).FontSize(11).TextColor(t.TextMuted).Wrap()
				}
				ui.Row(c).Gap(10).Children(func() {
					if ui.Button(c, "检查更新").FontSize(12).Clicked() {
						a.checkUpdates()
					}
					if a.pendingUpdate != nil && !a.installingUpdate {
						if ui.Button(c, "下载并安装").FontSize(12).Clicked() {
							a.installUpdate()
						}
					}
					ui.Text(c, a.updateStatus).FontSize(11).TextColor(t.TextMuted)
				})
			})
		})
	})
}

func (a *app) settingsOAuthCard(c *ui.Context) {
	t := c.Theme()
	ui.Box(c).FillWidth().Radius(14).Background(t.Surface).Border(1, t.Border).Padding(18).Children(func() {
		ui.Column(c).Gap(10).Children(func() {
			ui.Text(c, "OAuth 登录（可选）").FontSize(14).Bold()
			ui.Text(c, "Gmail 可以使用应用专用密码；Outlook 已停用基本认证，必须使用 Microsoft 账号授权。客户端 ID 只保存在这台电脑的配置文件中。").FontSize(11.5).TextColor(t.TextMuted).Wrap()
			a.inlineField(c, "Google 客户端 ID", &a.oauthGoogleID, "xxxx.apps.googleusercontent.com")
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Text(c, "Google 客户端密钥").FontSize(11).TextColor(t.TextMuted).Width(88)
				ui.TextInput(c, &a.oauthGoogleSecret).Grow(1).Placeholder("GOCSPX-…").FontSize(12).Password()
			})
			a.inlineField(c, "Microsoft 客户端 ID", &a.oauthMicrosoftID, "00000000-0000-0000-0000-000000000000")
			ui.Text(c, "Google：在 Cloud Console 创建「桌面应用」OAuth 客户端。Microsoft：在 Entra 创建「移动和桌面应用程序」，启用 IMAP.AccessAsUser.All 并允许公共客户端流。").FontSize(10.5).TextColor(t.TextMuted).Wrap()
			ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
				if ui.Button(c, "保存 OAuth 设置").Clicked() {
					a.saveState()
					a.status = "OAuth 设置已保存"
				}
				ui.Text(c, "保存后重新打开登录页即可使用账号登录。").FontSize(10.5).TextColor(t.TextMuted)
			})
		})
	})
}

func (a *app) settingsSignaturesCard(c *ui.Context) {
	t := c.Theme()
	ui.Box(c).FillWidth().Radius(14).Background(t.Surface).Border(1, t.Border).Padding(18).Children(func() {
		ui.Column(c).Gap(12).Children(func() {
			ui.Column(c).Gap(2).Children(func() {
				ui.Text(c, "邮件签名").FontSize(14).Bold()
				ui.Text(c, "写信、回复和转发时自动附在正文末尾（RFC 3676 格式）。").FontSize(11.5).TextColor(t.TextMuted)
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
				ui.Column(c).FillWidth().Gap(8).Children(func() {
					ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
						ui.Text(c, acc.Name).FontSize(12.5).Bold()
						ui.Text(c, acc.Email).FontSize(11.5).TextColor(t.TextMuted)
					})
					ui.TextArea(c.Key("sig-input-"+accKey), &a.accounts[i].Signature).
						FillWidth().MinHeight(72).FontSize(12.5).LineHeight(1.45).
						Placeholder("例如：此致，\n你的名字")
					ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
						if acc.ID != "" && a.sigSavedAccount == acc.ID {
							ui.Row(c).Gap(4).AlignItems(ui.Center).Children(func() {
								ui.Icon(c, icon("check")).FontSize(12).TextColor(t.Success)
								ui.Text(c, "已保存").FontSize(11.5).TextColor(t.Success)
							})
						}
						ui.Spacer(c)
						if ui.Button(c.Key("sig-clear-"+accKey), "清空").FontSize(12).Disabled(acc.Signature == "").Clicked() {
							a.clearAccountSignature(i)
						}
						if ui.Button(c.Key("sig-save-"+accKey), "保存签名").FontSize(12).Clicked() {
							a.saveAccountSignature(acc.ID)
						}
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
	ui.Box(c).FillWidth().Radius(14).Background(t.Surface).Border(1, t.Border).Padding(18).Children(func() {
		ui.Column(c).Gap(12).Children(func() {
			ui.Row(c).Gap(12).AlignItems(ui.Start).Children(func() {
				ui.Column(c).Gap(2).Grow(1).Children(func() {
					ui.Text(c, "远程图片信任发件人").FontSize(14).Bold()
					ui.Text(c, "即使关闭「自动显示图片」，仍自动加载这些发件人邮件中的远程图片。").FontSize(11.5).TextColor(t.TextMuted).Wrap()
				})
				if len(senders) > 1 {
					if ui.Button(c, "清空全部").FontSize(11.5).TextColor(t.Danger).Clicked() {
						a.clearTrustedSenders()
						if s != nil {
							s.trustedErr = ""
						}
					}
				}
			})
			if len(senders) == 0 {
				ui.Text(c, "尚未添加受信任的发件人；在邮件阅读页点击「始终信任此发件人」或下方手动添加").FontSize(12).TextColor(t.TextMuted).Wrap()
			} else {
				ui.Column(c).FillWidth().Gap(6).Children(func() {
					for _, sender := range senders {
						sender := sender
						ui.Row(c.Key("trusted-row-"+sender)).Gap(10).AlignItems(ui.Center).Padding(8, 12).Radius(8).Background(t.SurfaceHover).Children(func() {
							ui.Icon(c, icon("shield-check")).FontSize(13).TextColor(t.Success)
							ui.Text(c, sender).FontSize(12).Grow(1).SingleLine()
							if ui.Button(c.Key("trusted-remove-"+sender), "移除").FontSize(11.5).Clicked() {
								a.removeTrustedSender(sender)
								if s != nil {
									s.trustedErr = ""
								}
							}
						})
					}
				})
			}
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				input := ui.TextInput(c, &a.newTrustedSender).Grow(1).Placeholder("sender@example.com").FontSize(12.5)
				if input.Submitted() {
					a.submitTrustedSender()
				}
				if ui.Button(c, "添加").FontSize(12).Clicked() {
					a.submitTrustedSender()
				}
			})
			if s != nil && s.trustedErr != "" {
				ui.Text(c, s.trustedErr).FontSize(11.5).TextColor(t.Danger).Wrap()
			}
		})
	})
}

func (a *app) settingsShortcutsCard(c *ui.Context) {
	t := c.Theme()
	ui.Box(c).FillWidth().Radius(14).Background(t.Surface).Border(1, t.Border).Padding(18).Children(func() {
		ui.Column(c).Gap(8).Children(func() {
			ui.Text(c, "快捷键").FontSize(14).Bold()
			ui.Text(c, "在邮件列表或阅读窗格中使用。").FontSize(11.5).TextColor(t.TextMuted)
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
				ui.Row(c).Gap(12).AlignItems(ui.Center).Children(func() {
					ui.Text(c, row[0]).FontSize(11.5).Bold().Width(156).SingleLine()
					ui.Text(c, row[1]).FontSize(11.5).TextColor(t.TextMuted)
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
