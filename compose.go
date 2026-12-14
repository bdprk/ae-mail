package main

import (
	"context"
	"fmt"
	"mime"
	netmail "net/mail"
	"os"
	"path/filepath"
	"strings"
	"time"

	"ae-mail/internal/mail"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

const maxTotalAttachmentBytes = 25 * 1024 * 1024

type composeState struct {
	account            *Account
	mode               string
	original           *Message
	to                 string
	cc                 string
	bcc                string
	subject            string
	body               string
	showCc             bool
	sending            bool
	err                string
	attachments        []mail.Attachment
	loadingAttachments bool
	attachmentErr      string

	draftID         string
	draftAccountID  string
	attachmentPaths []string
	finished        bool
	draftSaved      bool
}

func newComposeState(acc *Account, original *Message) *composeState {
	co := &composeState{account: acc, mode: "new", original: original}
	if acc != nil {
		co.draftAccountID = acc.ID
		co.body = applySignature("", acc.Signature, "new")
	}
	return co
}

func (a *app) prepareReply(msg *Message, all bool) *composeState {
	if msg == nil {
		return nil
	}
	// Reply from the account that received the mail, not whichever account is
	// currently selected in a unified view.
	acc := a.accountByID(msg.AccountID)
	if acc == nil {
		acc = a.activeAccountValue()
	}
	to := msg.FromEmail
	cc := ""
	if all {
		own := ""
		if acc != nil {
			own = strings.ToLower(strings.TrimSpace(acc.Email))
		}
		parts := []string{msg.FromEmail}
		for _, addr := range msg.To {
			if strings.EqualFold(addr, own) || strings.EqualFold(addr, msg.FromEmail) {
				continue
			}
			parts = append(parts, addr)
		}
		to = strings.Join(uniqueStrings(parts), ", ")
		var keep []string
		for _, addr := range msg.Cc {
			if strings.EqualFold(addr, own) {
				continue
			}
			keep = append(keep, addr)
		}
		cc = strings.Join(uniqueStrings(keep), ", ")
	}
	body := "\n\n" + formatFullTime(msg.Date) + "，" + msg.FromName + " 写道：\n" + quoteText(msg.Body)
	if acc != nil {
		body = applySignature(body, acc.Signature, "reply")
	}
	return &composeState{
		account:        acc,
		draftAccountID: accountIDOf(acc),
		mode:           "reply",
		original:       msg,
		to:             to,
		cc:             cc,
		showCc:         cc != "",
		subject:        replySubject(msg.Subject),
		body:           body,
	}
}

func (a *app) openReply(msg *Message, all bool) {
	c := a.prepareReply(msg, all)
	if c == nil {
		return
	}
	a.compose = c
	a.showComposeWindow()
}

func (a *app) prepareForward(msg *Message) *composeState {
	if msg == nil {
		return nil
	}
	acc := a.accountByID(msg.AccountID)
	if acc == nil {
		acc = a.activeAccountValue()
	}
	body := "\n\n---------- 转发邮件 ----------\n发件人：" + msg.FromName + " <" + msg.FromEmail + ">\n日期：" + formatFullTime(msg.Date) + "\n主题：" + msg.Subject + "\n\n" + msg.Body
	if acc != nil {
		body = applySignature(body, acc.Signature, "forward")
	}
	c := &composeState{
		account:        acc,
		draftAccountID: accountIDOf(acc),
		mode:           "forward",
		original:       msg,
		subject:        forwardSubject(msg.Subject),
		body:           body,
		attachments:    forwardAttachments(msg.Attachments),
	}
	a.compose = c
	if msg.HasFiles && len(msg.Attachments) == 0 && msg.AccountID != "demo" {
		srcAcc := a.accountByID(msg.AccountID)
		if srcAcc == nil && msg.AccountID == "" {
			srcAcc = acc
		}
		switch {
		case srcAcc == nil:
			c.attachmentErr = "找不到原邮件所属账户，无法自动加载附件"
		case msg.UID == 0:
			c.attachmentErr = "原邮件缺少服务器标识，无法自动加载附件"
		default:
			secret := a.secretForAccount(srcAcc)
			if secret == "" {
				c.attachmentErr = "账户凭据已失效，无法自动加载原邮件附件"
			} else {
				c.loadingAttachments = true
				folder := a.folderFor(msg)
				remoteFolder := a.remoteForFolder(folder)
				go a.fetchForwardAttachments(c, srcAcc, secret, folder, remoteFolder, msg.UID)
			}
		}
	}
	return c
}

func (a *app) openForward(msg *Message) {
	if a.prepareForward(msg) == nil {
		return
	}
	a.showComposeWindow()
}

func (a *app) fetchForwardAttachments(co *composeState, acc *Account, secret, folder, remoteFolder string, uid uint32) {
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	client, err := mail.Connect(ctx, toMailAccount(*acc), secret)
	var fetched []mail.Attachment
	var rawAtts []Attachment
	if err == nil {
		defer client.Close()
		full, ferr := client.FetchMessage(ctx, remoteFolder, uid, false)
		if ferr != nil {
			err = ferr
		} else {
			out := fromMailMessage(acc.ID, full)
			rawAtts = out.Attachments
			fetched = forwardAttachments(out.Attachments)
		}
	}
	a.update(func() {
		if err == nil && len(rawAtts) > 0 {
			a.applyAttachments(acc.ID, folder, uid, rawAtts)
		}
		if a.compose != co || co.finished {
			return
		}
		co.loadingAttachments = false
		if err != nil {
			co.attachmentErr = "原邮件附件加载失败：" + connectionError(err)
		} else {
			co.attachmentErr = ""
			if len(fetched) > 0 {
				co.attachments = append(co.attachments, fetched...)
			}
		}
		a.invalidateCompose()
	})
}

// forwardAttachments keeps only non-inline attachments that have downloaded bytes.
func forwardAttachments(atts []Attachment) []mail.Attachment {
	var out []mail.Attachment
	for _, att := range atts {
		if att.Inline || len(att.Data) == 0 {
			continue
		}
		size := att.Size
		if size <= 0 {
			size = len(att.Data)
		}
		out = append(out, mail.Attachment{
			Filename:    att.Filename,
			ContentType: att.ContentType,
			ContentID:   att.ContentID,
			Size:        size,
			Data:        att.Data,
		})
	}
	return out
}

// applySignature attaches an RFC 3676 signature ("-- \n") according to compose mode.
func applySignature(body, signature, mode string) string {
	sig := strings.ReplaceAll(signature, "\r\n", "\n")
	sig = strings.Trim(sig, "\n")
	if strings.TrimSpace(sig) == "" {
		return body
	}
	sigBlock := "-- \n" + sig
	if strings.HasPrefix(sig, "-- \n") {
		sigBlock = sig
	}
	if mode == "reply" || mode == "forward" {
		if idx := strings.Index(body, "\n\n"); idx >= 0 {
			prefix := body[:idx]
			rest := strings.TrimLeft(body[idx:], "\n")
			if rest == "" {
				return prefix + "\n\n" + sigBlock
			}
			return prefix + "\n\n" + sigBlock + "\n\n" + rest
		}
		if strings.TrimSpace(body) == "" {
			return "\n\n" + sigBlock
		}
		return "\n\n" + sigBlock + "\n\n" + strings.TrimLeft(body, "\n")
	}
	if strings.TrimSpace(body) == "" {
		return "\n\n" + sigBlock
	}
	return strings.TrimRight(body, "\n") + "\n\n" + sigBlock
}

func accountIDOf(acc *Account) string {
	if acc == nil {
		return ""
	}
	return acc.ID
}

func (a *app) showComposeWindow() {
	if a.compose == nil {
		return
	}
	if a.composeWin != nil {
		a.composeWin.Focus()
		return
	}
	a.composeWin = mygo.NewWindow(mygo.WindowOptions{
		Title:             "写邮件 · AE Mail",
		Parent:            a.win,
		Modal:             true,
		Width:             780,
		Height:            680,
		MinWidth:          560,
		MinHeight:         460,
		TitleBarStyle:     mygo.TitleBarHidden,
		TitleBarHeight:    40,
		HideWindowButtons: true,
		Content:           ui.View(a.composeView),
	})
	a.composeWin.OnClosed(func() {
		if a.compose != nil && !a.compose.finished {
			a.saveDraft(a.compose)
		}
		a.composeWin = nil
		a.compose = nil
	})
}

// invalidateCompose repaints the compose window; the main window may not be
// the one that shows the error or the sending state.
func (a *app) invalidateCompose() {
	if a.composeWin != nil {
		a.composeWin.Invalidate()
		return
	}
	a.refresh()
}

func (a *app) composeView(c *ui.Context) {
	t := aeTheme(c.Theme().Dark)
	c.SetTheme(t)
	if a.compose == nil {
		ui.Column(c).Fill().Center().Children(func() { ui.Text(c, "没有正在编辑的邮件") })
		return
	}
	co := a.compose

	ui.Column(c).Fill().Background(t.Background).Children(func() {
		a.windowControls(c, a.composeWin)
		ui.Row(c).Height(56).FillWidth().Padding(0, 24).Background(t.Surface).BorderWidth(0, 0, 1, 0).BorderColor(t.Border).AlignItems(ui.Center).Gap(12).DragWindow().Children(func() {
			ui.Text(c, "写邮件").FontSize(14).FontWeight(600)
			ui.Spacer(c)
			if co.err != "" {
				ui.Text(c, co.err).FontSize(12).TextColor(t.Danger)
			}
			if ui.PrimaryButton(c, "发送").Tooltip("发送 (Ctrl+Enter)").FontSize(14).Height(34).Radius(8).Disabled(co.sending).Clicked() {
				a.sendCompose()
			}
			uiQuietButton(c, "取消", a.closeCompose)
		})

		ui.Scroll(c).Fill().Children(func() {
			form := ui.Column(c).Padding(24, 32).Gap(16).FillWidth()
			form.Children(func() {
				a.composeField(c, "发件人", co.accountEmail())
				a.composeInput(c, "收件人", &co.to, "name@example.com")
				if co.showCc {
					a.composeInput(c, "抄送", &co.cc, "name@example.com")
					a.composeInput(c, "密送", &co.bcc, "name@example.com")
				} else {
					ui.Row(c).Children(func() {
						uiQuietButton(c, "添加抄送/密送", func() { co.showCc = true })
					})
				}
				a.composeInput(c, "主题", &co.subject, "")
				uiTextArea(c, &co.body).Fill().MinHeight(320).Placeholder("写点什么…")
				totalBytes := composeAttachmentTotalBytes(co.attachments)
				ui.Row(c).Gap(12).AlignItems(ui.Center).Children(func() {
					attach := ui.ButtonBase(c).Label("添加附件").Tooltip("添加附件").Padding(4, 12).Radius(8).Gap(8).AlignItems(ui.Center)
					attachBg := ui.Transparent
					if attach.Hovered() {
						attachBg = t.SurfaceHover
					}
					attach.Background(attach.AnimateColor("attach-btn-bg", attachBg, motionAnim(motionFast))).Children(func() {
						ui.Icon(c, icon("paperclip")).FontSize(14).TextColor(t.TextMuted)
						ui.Text(c, "添加附件").FontSize(14).FontWeight(500).TextColor(t.TextMuted).SingleLine()
					})
					if attach.Clicked() {
						a.addComposeAttachments()
					}
					ui.Text(c, composeAttachmentSummary(co.attachments)).FontSize(12).TextColor(t.TextMuted)
				})
				if totalBytes > maxTotalAttachmentBytes {
					ui.Text(c, "附件总大小已超过 25 MB，部分邮箱服务商可能会拒收").FontSize(12).TextColor(t.Warning)
				}
				for i, att := range co.attachments {
					i := i
					ui.Row(c).Gap(12).AlignItems(ui.Center).Padding(8, 12).Radius(8).Background(uiMutedSurface(t)).Children(func() {
						ui.Icon(c, icon("paperclip")).FontSize(14).TextColor(t.TextMuted)
						ui.Text(c, att.Filename).FontSize(14).Grow(1).SingleLine()
						ui.Text(c, formatBytes(att.Size)).FontSize(12).TextColor(t.TextMuted)
						uiIconButton(c, "x", "移除附件", func() {
							co.attachments = append(co.attachments[:i], co.attachments[i+1:]...)
							if i < len(co.attachmentPaths) {
								co.attachmentPaths = append(co.attachmentPaths[:i], co.attachmentPaths[i+1:]...)
							}
						})
					})
				}
				if co.loadingAttachments {
					ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
						spin := ui.Icon(c, icon("loader-circle")).FontSize(14).TextColor(t.TextMuted)
						spin.Rotate(spin.Loop("compose-attach-spin", time.Second, ui.Linear) * 360)
						ui.Text(c, "正在加载原邮件附件…").FontSize(12).TextColor(t.TextMuted)
					})
				} else if co.attachmentErr != "" {
					ui.Text(c, co.attachmentErr).FontSize(12).TextColor(t.Danger)
				}
			})
			enterPose(c, form, "compose-form", 6)
		})
	})

	if !co.sending && !co.finished && c.Shortcut(ui.Cmd, ui.KeyEnter) && !c.ShortcutRepeated() {
		a.sendCompose()
	}
}

func (a *app) composeField(c *ui.Context, label, value string) {
	t := c.Theme()
	ui.Row(c).Gap(12).AlignItems(ui.Center).Children(func() {
		ui.Text(c, label).Width(64).FontSize(12).FontWeight(500).TextColor(t.TextMuted)
		ui.Text(c, value).FontSize(14)
	})
}

func (a *app) composeInput(c *ui.Context, label string, value *string, placeholder string) {
	t := c.Theme()
	ui.Row(c).Gap(12).AlignItems(ui.Center).Children(func() {
		ui.Text(c, label).Width(64).FontSize(12).FontWeight(500).TextColor(t.TextMuted)
		uiField(c, value).Grow(1).Placeholder(placeholder)
	})
}

func (co *composeState) accountEmail() string {
	if co.account != nil {
		return co.account.Email
	}
	return ""
}

func (a *app) closeCompose() {
	if a.compose != nil && !a.compose.finished {
		a.saveDraft(a.compose)
	}
	if a.composeWin != nil {
		a.composeWin.Close()
	}
	a.composeWin = nil
	a.compose = nil
}

func (a *app) addComposeAttachments() {
	if a.compose == nil {
		return
	}
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent:   a.composeWin,
			Title:    "添加附件",
			Multiple: true,
		})
		if err != nil || len(paths) == 0 {
			return
		}
		var added []mail.Attachment
		var attPaths []string
		var skipped []string
		for _, path := range paths {
			info, err := os.Stat(path)
			if err != nil || info.IsDir() {
				continue
			}
			if info.Size() > maxTotalAttachmentBytes {
				skipped = append(skipped, filepath.Base(path)+" 超过 25 MB")
				continue
			}
			data, err := os.ReadFile(path)
			if err != nil {
				continue
			}
			contentType := mime.TypeByExtension(filepath.Ext(path))
			if contentType == "" {
				contentType = "application/octet-stream"
			}
			added = append(added, mail.Attachment{
				Filename:    filepath.Base(path),
				ContentType: contentType,
				Size:        len(data),
				Data:        data,
			})
			attPaths = append(attPaths, path)
		}
		a.update(func() {
			if a.compose != nil {
				a.compose.attachments = append(a.compose.attachments, added...)
				a.compose.attachmentPaths = append(a.compose.attachmentPaths, attPaths...)
				switch {
				case len(skipped) > 0:
					a.compose.err = "未添加：" + strings.Join(skipped, "；")
				case len(added) > 0:
					a.compose.err = ""
				}
			}
			a.invalidateCompose()
		})
	}()
}

func composeAttachmentTotalBytes(atts []mail.Attachment) int {
	total := 0
	for _, att := range atts {
		size := att.Size
		if size <= 0 {
			size = len(att.Data)
		}
		if size > 0 {
			total += size
		}
	}
	return total
}

func composeAttachmentSummary(atts []mail.Attachment) string {
	if len(atts) == 0 {
		return "0 个附件"
	}
	return fmt.Sprintf("%d 个附件 · %s", len(atts), formatBytes(composeAttachmentTotalBytes(atts)))
}

func formatBytes(n int) string {
	if n < 1024 {
		return fmt.Sprintf("%d B", n)
	}
	if n < 1024*1024 {
		return fmt.Sprintf("%.1f KB", float64(n)/1024)
	}
	return fmt.Sprintf("%.1f MB", float64(n)/(1024*1024))
}

func (a *app) sendCompose() {
	if a.compose == nil || a.compose.sending || a.compose.finished {
		return
	}
	co := a.compose
	if strings.TrimSpace(co.to) == "" {
		co.err = "请填写收件人"
		a.invalidateCompose()
		return
	}
	acc := co.account
	if acc == nil {
		acc = a.activeAccountValue()
	}
	if acc == nil {
		co.err = "没有可用的发件账户"
		a.invalidateCompose()
		return
	}
	to, err := parseAddresses(co.to)
	if err != nil {
		co.err = "收件人格式不正确：" + err.Error()
		a.invalidateCompose()
		return
	}
	cc, _ := parseAddresses(co.cc)
	bcc, _ := parseAddresses(co.bcc)
	out := mail.Outgoing{
		From:        mail.Address{Name: acc.Name, Email: acc.Email},
		To:          to,
		Cc:          cc,
		Bcc:         bcc,
		Subject:     co.subject,
		Text:        co.body,
		HTML:        textToHTML(co.body),
		Attachments: co.attachments,
	}
	if co.original != nil {
		if co.original.MessageID() != "" {
			out.InReplyTo = []string{co.original.MessageID()}
			out.References = []string{co.original.MessageID()}
		}
	}
	secret := a.secretForAccount(acc)
	if acc.ID == "demo" {
		// Keep the demo account useful for UI review without network access.
		co.sending = true
		a.invalidateCompose()
		go func() {
			time.Sleep(500 * time.Millisecond)
			a.update(func() {
				a.closeCompose()
				a.status = "已发送（演示）"
			})
		}()
		return
	}
	if secret == "" {
		co.err = "账户凭据已失效，请重新添加账户"
		a.invalidateCompose()
		return
	}
	if a.store != nil {
		// Give the user a short window to take the message back, like the
		// undo-send window of the big mail clients. The outbox is the source
		// of truth, so a crash during the window still delivers the mail.
		snap := *co
		snap.finished = false
		snap.sending = false
		id, qerr := a.enqueueOutboxAfter(acc, out, 5*time.Second)
		if qerr != nil {
			co.err = "无法加入发件箱：" + qerr.Error()
			a.invalidateCompose()
			return
		}
		co.finished = true
		a.deleteDraft(co.draftID)
		a.dropComposeWindow()
		a.sendUndo = &sendUndo{
			outboxID:  id,
			subject:   co.subject,
			compose:   &snap,
			expiresAt: time.Now().Add(5 * time.Second),
		}
		a.showSendUndo = true
		a.status = "将在 5 秒后发送"
		a.refreshOutboxCount()
		time.AfterFunc(5500*time.Millisecond, func() {
			a.update(func() {
				if a.sendUndo != nil && a.sendUndo.outboxID == id {
					a.showSendUndo = false
					a.sendUndo = nil
					a.status = "正在发送…"
				}
				a.refresh()
			})
			a.retryOutbox()
		})
		return
	}
	co.sending = true
	co.err = ""
	a.invalidateCompose()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		err := mail.Send(ctx, toMailAccount(*acc), secret, out)
		if err != nil {
			var partial *mail.PartialError
			if errorsAs(err, &partial) && partial.Sent {
				a.update(func() {
					co.sending = false
					co.finished = true
					a.deleteDraft(co.draftID)
					a.dropComposeWindow()
					a.status = "已发送（发件箱副本保存失败）"
				})
				return
			}
			if isTransientSendError(err) && a.store != nil {
				if qerr := a.enqueueOutbox(acc, out); qerr == nil {
					a.update(func() {
						co.sending = false
						co.finished = true
						a.deleteDraft(co.draftID)
						a.dropComposeWindow()
						a.status = "网络不可用，已存入发件箱"
						a.refreshOutboxCount()
					})
					return
				}
			}
			a.update(func() {
				co.sending = false
				co.err = connectionError(err)
				a.invalidateCompose()
			})
			return
		}
		a.update(func() {
			co.sending = false
			co.finished = true
			a.deleteDraft(co.draftID)
			a.dropComposeWindow()
			a.status = "已发送"
		})
	}()
}

func parseAddresses(s string) ([]mail.Address, error) {
	parts, err := netmail.ParseAddressList(strings.TrimSpace(s))
	if err != nil {
		return nil, err
	}
	out := make([]mail.Address, 0, len(parts))
	for _, p := range parts {
		out = append(out, mail.Address{Name: p.Name, Email: p.Address})
	}
	return out, nil
}

func textToHTML(s string) string {
	escaped := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace(s)
	return "<div style=\"white-space: pre-wrap\">" + strings.ReplaceAll(escaped, "\n", "<br>") + "</div>"
}

func errorsAs(err error, target **mail.PartialError) bool {
	for err != nil {
		if p, ok := err.(*mail.PartialError); ok {
			*target = p
			return true
		}
		u, ok := err.(interface{ Unwrap() error })
		if !ok {
			return false
		}
		err = u.Unwrap()
	}
	return false
}

func replySubject(s string) string {
	if strings.HasPrefix(strings.ToLower(s), "re:") {
		return s
	}
	return "Re: " + s
}

func forwardSubject(s string) string {
	if strings.HasPrefix(strings.ToLower(s), "fwd:") {
		return s
	}
	return "Fwd: " + s
}

func quoteText(s string) string {
	lines := strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n")
	for i := range lines {
		lines[i] = "> " + lines[i]
	}
	return strings.Join(lines, "\n")
}

func uniqueStrings(in []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, s := range in {
		s = strings.TrimSpace(s)
		if s == "" || seen[strings.ToLower(s)] {
			continue
		}
		seen[strings.ToLower(s)] = true
		out = append(out, s)
	}
	return out
}

var _ = fmt.Sprintf
