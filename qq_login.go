package main

import (
	"context"
	"errors"
	"time"

	"ae-mail/internal/qqmail"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// qqLoginState is the in-flight QQ Mail QR sign-in. It lives on the setup
// state so a repaint keeps showing the same code and status. Fields are only
// written from the UI thread: the background poll loop goes through qqUpdate.
type qqLoginState struct {
	client *qqmail.Client
	bitmap *ui.Bitmap
	status string
	err    string
	cancel context.CancelFunc
}

// beginQQLogin opens the QR card and starts the background sign-in.
func (a *app) beginQQLogin() {
	s := a.setup
	if s == nil || s.qq != nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Minute)
	st := &qqLoginState{
		client: qqmail.New(),
		status: "正在向 QQ 申请二维码…",
		cancel: cancel,
	}
	s.qq = st
	s.err = ""
	s.hint = nil
	if a.win != nil {
		a.win.Invalidate()
	}
	go a.runQQLogin(ctx, s, st)
}

// refreshQQLogin throws the old code away and starts over.
func (a *app) refreshQQLogin() {
	a.cancelQQLogin()
	a.beginQQLogin()
}

// cancelQQLogin stops the poll loop, for example when the page is left.
func (a *app) cancelQQLogin() {
	s := a.setup
	if s == nil || s.qq == nil {
		return
	}
	if s.qq.cancel != nil {
		s.qq.cancel()
	}
	s.qq = nil
}

// qqUpdate applies a change to the QR card on the UI thread, and only while
// that card is still on screen.
func (a *app) qqUpdate(st *qqLoginState, apply func()) {
	if a.win == nil {
		return
	}
	a.win.Update(func() {
		if a.setup == nil || a.setup.qq != st {
			return
		}
		apply()
		a.win.Invalidate()
	})
}

// runQQLogin owns the whole QR handshake: fetch the image, poll until the
// phone confirms, then trade the web session for an IMAP authorization code
// and hand it to the ordinary sign-in path.
func (a *app) runQQLogin(ctx context.Context, s *setupState, st *qqLoginState) {
	defer st.cancel()

	png, err := st.client.FetchQRCode(ctx)
	if err != nil {
		a.qqUpdate(st, func() {
			st.status = ""
			st.err = "获取二维码失败：" + err.Error()
		})
		return
	}
	bitmap, _ := ui.DecodeBitmapScaled(png, 190)
	a.qqUpdate(st, func() {
		st.bitmap = bitmap
		st.status = "请用手机 QQ 扫描二维码"
		st.err = ""
	})

	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	refreshes := 0

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}

		if a.setup == nil || a.setup.qq != st {
			return
		}

		result, err := st.client.Poll(ctx)
		switch {
		case errors.Is(err, qqmail.ErrExpired):
			if refreshes >= 2 {
				a.qqUpdate(st, func() {
					st.status = ""
					st.err = "二维码多次过期，请点「刷新二维码」重试。"
				})
				return
			}
			refreshes++
			png, ferr := st.client.FetchQRCode(ctx)
			if ferr != nil {
				a.qqUpdate(st, func() {
					st.err = "刷新二维码失败：" + ferr.Error()
				})
				return
			}
			bitmap, _ := ui.DecodeBitmapScaled(png, 190)
			a.qqUpdate(st, func() {
				st.bitmap = bitmap
				st.status = "二维码已过期，已自动刷新"
				st.err = ""
			})
			continue
		case err != nil:
			if ctx.Err() != nil {
				return
			}
			a.qqUpdate(st, func() {
				st.err = "查询扫码状态失败：" + err.Error()
			})
			continue
		}

		switch result.State {
		case qqmail.StateWaiting:
			a.qqUpdate(st, func() {
				st.status = "请用手机 QQ 扫描二维码"
				st.err = ""
			})
		case qqmail.StateScanned:
			status := "已扫描，请在手机上点「允许登录」"
			if result.Nickname != "" {
				status = "已扫描：" + result.Nickname + "，请在手机上点「允许登录」"
			}
			a.qqUpdate(st, func() {
				st.status = status
				st.err = ""
			})
		case qqmail.StateFailed:
			a.qqUpdate(st, func() {
				st.status = ""
				st.err = "扫码登录被拒绝：" + result.Message
			})
		case qqmail.StateConfirmed:
			a.finishQQLogin(ctx, s, st)
			return
		}
	}
}

// finishQQLogin provisions the authorization code once the scan is confirmed.
func (a *app) finishQQLogin(ctx context.Context, s *setupState, st *qqLoginState) {
	a.qqUpdate(st, func() {
		st.status = "扫码成功，正在开启 IMAP/SMTP 服务并生成授权码…"
		st.err = ""
	})

	email := st.client.Session().Email
	code, err := st.client.ProvisionAuthCode(ctx)
	if err != nil {
		if errors.Is(err, qqmail.ErrNeedsManual) {
			a.qqUpdate(st, func() {
				st.status = ""
				st.err = "已扫码登录，但网页控制台这次没有直接返回授权码。请点「打开 QQ 邮箱设置」生成 16 位授权码，再粘贴到上面的密码框。"
			})
			return
		}
		a.qqUpdate(st, func() {
			st.status = ""
			st.err = "扫码成功，但生成授权码失败：" + err.Error()
		})
		return
	}

	a.qqUpdate(st, func() {
		st.status = "已拿到授权码，正在登录邮箱…"
	})
	if a.win == nil {
		return
	}
	// Cancel first, then hand the code to the normal sign-in path. The poll
	// loop is already done, so this only releases the context.
	if st.cancel != nil {
		st.cancel()
	}
	a.win.Update(func() {
		if a.setup == nil || a.setup.qq != st {
			return
		}
		if s.email == "" && email != "" {
			s.email = email
		}
		s.password = code
		a.setup.qq = nil
		if s.mode == setupReauth {
			// Re-authorising an account that already exists: keep its server
			// settings and just test the new code.
			if acc := a.accountByID(s.reauthID); acc != nil {
				s.username = acc.Username
				a.finishSetup(*acc)
			}
			return
		}
		a.startDiscovery()
	})
}

// qqLoginCard renders the QR panel on the sign-in page.
func (a *app) qqLoginCard(c *ui.Context) {
	s := a.setup
	if s == nil {
		return
	}
	t := c.Theme()
	st := s.qq
	ui.Box(c).FillWidth().Radius(12).Background(uiAccentSoft(t)).Padding(16).Children(func() {
		ui.Column(c).Gap(12).AlignItems(ui.Center).Children(func() {
			if st == nil {
				ui.Text(c, "不想自己找授权码？").FontSize(14).FontWeight(600)
				ui.Text(c, "用手机 QQ 扫一下即可：AE Mail 会替你打开 IMAP/SMTP 服务，并把 16 位授权码直接填好。").FontSize(12).TextColor(t.TextMuted).Wrap().TextAlign(ui.Center)
				if ui.PrimaryButton(c, "扫码登录 QQ 邮箱").FontSize(14).Height(38).Radius(8).Clicked() {
					a.beginQQLogin()
				}
				return
			}
			if st.bitmap != nil {
				ui.Image(c, st.bitmap).Size(180, 180).Radius(8)
			}
			if st.status != "" {
				ui.Text(c, st.status).FontSize(12).TextColor(t.TextMuted).Wrap().TextAlign(ui.Center)
			}
			if st.err != "" {
				ui.Text(c, st.err).FontSize(12).TextColor(t.Danger).Wrap()
			}
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				uiQuietButton(c, "刷新二维码", func() { a.refreshQQLogin() })
				if st.err != "" {
					uiQuietButton(c, "打开 QQ 邮箱设置", func() {
						_ = mygo.Shell.OpenExternal("https://mail.qq.com")
					})
				}
				ui.Spacer(c)
				uiQuietButton(c, "取消", func() {
					a.cancelQQLogin()
					if a.win != nil {
						a.win.Invalidate()
					}
				})
			})
			ui.Text(c, "二维码确认前请在手机上保持 QQ 登录；登录成功后授权码会存进本机凭据管理器。").FontSize(12).TextColor(t.TextMuted).Wrap().TextAlign(ui.Center)
		})
	})
}
