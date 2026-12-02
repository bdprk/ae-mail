package main

import (
	"context"
	"fmt"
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
)

type setupState struct {
	mode setupMode

	step int // 0: address, 1: discovered settings

	email    string
	password string

	discovering bool
	testing     bool
	found       *discoveredAccount
	showDetail  bool
	manual      bool
	err         string

	confirmRemove string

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
			ui.Column(c).Width(940).Margin(0, ui.Auto).AlignItems(ui.Center).Padding(28, 20, 48, 20).Gap(18).Children(func() {
				if s.mode == setupSettings {
					a.settingsView(c)
					return
				}
				a.setupResultStep(c)
			})
		})
	})
}

func (a *app) setupBrand(c *ui.Context) {
	brand := ui.Column(c).AlignItems(ui.Center).Gap(8)
	brand.Opacity(brand.AnimateTo("setup-brand-in", 1, ui.Animation{Duration: 240 * time.Millisecond, NonMotion: true})).Children(func() {
		ui.Image(c, logoBitmap).Size(58, 58).Radius(15)
		ui.Text(c, "AE Mail").FontSize(24).Bold()
	})
}

func (a *app) setupTopBar(c *ui.Context) {
	ui.Row(c).Height(40).Padding(0, 16).DragWindow().AlignItems(ui.Center).Gap(10).Children(func() {
		if ui.Button(c, "").Label("返回").Tooltip("返回").Children(func() {
			ui.Icon(c, icon("arrow-left")).FontSize(17)
		}).Clicked() {
			if a.setup.mode == setupSettings || a.setup.step > 0 {
				if a.setup.mode == setupSettings {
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
	ui.Column(c).Width(430).MaxWidth(430).AlignSelf(ui.Center).Gap(12).Children(func() {
		ui.TextInput(c, &a.setup.email).Placeholder("邮箱账号").FontSize(13)
		ui.TextInput(c, &a.setup.password).Placeholder("密码").FontSize(13).Password()

		if a.setup.err != "" {
			ui.Text(c, a.setup.err).FontSize(12).TextColor(t.Danger).Wrap()
		}
		ui.Row(c).Gap(10).Justify(ui.End).Children(func() {
			if len(a.accounts) > 0 {
				if ui.Button(c, "取消").Clicked() {
					a.setup = nil
					// The rest of this pass has no setup state to read.
					return
				}
			}
			btn := ui.PrimaryButton(c, "登录")
			if a.setup.discovering || a.setup.testing {
				btn = ui.PrimaryButton(c, "正在登录…").Disabled(true)
			}
			if btn.Clicked() {
				a.startDiscovery()
			}
		})
	})
	ui.Text(c, "QQ / 163 请先在网页版开启 IMAP/SMTP，再填写客户端授权码；不需要扫码，也不会读取浏览器 Cookie。").FontSize(11.5).TextColor(t.TextMuted)
}

func (a *app) startOAuth(provider string) {
	cfg, ok := oauthConfigFor(provider)
	if !ok {
		a.setup.err = "OAuth 尚未配置：请设置 AE_GOOGLE_CLIENT_ID / AE_GOOGLE_CLIENT_SECRET 或 AE_MICROSOFT_CLIENT_ID。"
		a.win.Invalidate()
		return
	}
	s := a.setup
	if strings.TrimSpace(s.email) == "" {
		s.err = "请先填写邮箱地址"
		a.win.Invalidate()
		return
	}
	s.discovering = true
	s.err = ""
	a.win.Invalidate()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 6*time.Minute)
		defer cancel()
		tok, err := oauth.SignIn(ctx, cfg, func(u string) error {
			return mygo.Shell.OpenExternal(u)
		}, "select_account consent")
		if err != nil {
			a.win.Update(func() {
				s.discovering = false
				s.err = "OAuth 登录失败：" + err.Error()
			})
			return
		}
		email := tok.Email
		if email == "" {
			email = s.email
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
	a.win.Invalidate()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
		defer cancel()
		found, err := discoverAccount(ctx, email)
		a.win.Update(func() {
			s.discovering = false
			if err != nil {
				s.err = err.Error()
				s.manual = true
				s.step = 1
				s.found = nil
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
	if s.err != "" {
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
					a.detailRow(c, "身份验证", "key-round", "密码 / 授权码")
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

func (a *app) finishSetup(acc Account) {
	s := a.setup
	if acc.ID == "" {
		acc.ID = newAccountID(acc.Email)
	}
	if acc.Name == "" {
		acc.Name = displayNameFromEmail(acc.Email)
	}
	acc.Username = s.username
	if acc.Username == "" {
		acc.Username = acc.Email
	}
	secret := s.password
	if acc.Auth == "oauth2" {
		secret = a.secretForAccount(&acc)
	}
	s.testing = true
	s.err = ""
	a.win.Invalidate()

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		client, err := mail.Connect(ctx, toMailAccount(acc), secret)
		if err != nil {
			a.win.Update(func() {
				s.testing = false
				s.err = connectionError(err)
			})
			return
		}
		folders, err := client.ListFolders(ctx)
		if err != nil {
			_ = client.Close()
			a.win.Update(func() {
				s.testing = false
				s.err = connectionError(err)
			})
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
			a.win.Update(func() {
				s.testing = false
				s.err = connectionError(syncErr)
			})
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
		a.win.Update(func() {
			s.testing = false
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
			}
			a.saveState()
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
		ui.Box(c).FillWidth().Radius(14).Background(t.Surface).Border(1, t.Border).Padding(18).Children(func() {
			ui.Column(c).Gap(8).Children(func() {
				ui.Text(c, "快捷键").FontSize(14).Bold()
				ui.Text(c, "在邮件列表或阅读窗格中使用。").FontSize(11.5).TextColor(t.TextMuted)
				for _, row := range [][2]string{
					{"J / K", "下一封 / 上一封"},
					{"C", "写邮件"},
					{"R / A", "回复 / 全部回复"},
					{"F", "转发"},
					{"E", "归档"},
					{"Shift + 3", "删除"},
					{"S", "星标"},
					{"/", "聚焦搜索"},
					{"Ctrl + N", "写邮件"},
					{"Ctrl + R", "同步"},
				} {
					row := row
					ui.Row(c).Gap(12).AlignItems(ui.Center).Children(func() {
						ui.Text(c, row[0]).FontSize(11.5).Bold().Width(90)
						ui.Text(c, row[1]).FontSize(11.5).TextColor(t.TextMuted)
					})
				}
			})
		})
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
