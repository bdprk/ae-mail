package main

import (
	"context"
	"encoding/base64"
	"fmt"
	"hash/fnv"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"ae-mail/internal/mail"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/richtext"
)

// readerColumn is one measure of the reader: 720 DIPs wide at most, so the
// header, the body and the attachment list share their left edge and a long
// line stays readable in a wide pane.
func (a *app) readerColumn(c *ui.Context) ui.Element {
	return ui.Column(c).MaxWidth(720)
}

func (a *app) readingView(c *ui.Context) {
	t := c.Theme()
	ui.Column(c).Fill().Background(t.Surface).Children(func() {
		msg := a.selectedMessage()
		if msg == nil {
			empty := ui.Column(c).Fill().Center().Gap(12)
			empty.Children(func() {
				ui.Box(c).Size(64, 64).Radius(16).Background(uiMutedSurface(t)).Center().Children(func() {
					ui.Icon(c, icon("mail")).FontSize(24).TextColor(t.TextMuted)
				})
				ui.Text(c, "选择一封邮件开始阅读").FontSize(14).FontWeight(500).TextColor(t.TextMuted)
			})
			enterPose(c, empty, "reader-empty", 6)
			return
		}

		thread := []Message{*msg}
		if a.threadView {
			thread = a.threadMessagesFor(msg)
			// A thread focus belongs to the conversation row it was chosen
			// from; selecting another row starts at that row's latest message.
			if a.threadAnchorID != msg.ID {
				a.threadFocusID = ""
			}
			a.threadAnchorID = msg.ID
			if a.threadFocusID != "" {
				for i := range thread {
					if thread[i].ID == a.threadFocusID {
						msg = &thread[i]
						break
					}
				}
			}
		} else {
			a.threadFocusID = ""
		}
		if a.quickReplyFor != msg.ID {
			a.quickReply = ""
			a.quickReplyErr = ""
			a.quickReplyFor = msg.ID
		}
		if a.richBody && (a.autoLoadImages || a.isTrustedSender(msg.FromEmail)) && !isDraftMessage(*msg) &&
			hasRemoteImages(msg.HTML) && !a.remoteImages[msg.ID] &&
			!a.loadingRemote[msg.ID] && !a.remoteFailed[msg.ID] {
			a.loadRemoteImages(msg)
		}
		if !isDraftMessage(*msg) {
			// Mark read once per selection: marking a message unread again must
			// not be undone by the next frame.
			if a.readCursor != msg.ID {
				a.readCursor = msg.ID
				a.readDone = false
			}
			a.touchRead(msg)
		}
		enterPose(c, a.readingHeader(c, msg, thread), msg.ID+"|header", 6)
		ui.Divider(c)
		if a.threadView && len(thread) > 1 {
			a.threadCardsView(c, msg, thread)
		}
		if !isDraftMessage(*msg) && msg.Body == "" && msg.HTML == "" && msg.AccountID != "demo" {
			a.ensureBody(msg)
			key := msg.ID
			if key == "" {
				key = fmt.Sprintf("%s:%d", msg.AccountID, msg.UID)
			}
			ui.Scroll(c).Fill().Children(func() {
				a.readerColumn(c).Padding(24).Gap(12).Children(func() {
					if err := a.bodyErr[key]; err != "" {
						ui.Text(c, err).FontSize(12).TextColor(t.Danger).Wrap()
						uiQuietButton(c, "重试", func() {
							delete(a.bodyErr, key)
							delete(a.loadingBody, key)
							a.win.Invalidate()
						})
					} else {
						ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
							spin := ui.Icon(c, icon("loader-circle")).FontSize(15).TextColor(t.TextMuted)
							spin.Rotate(spin.Loop("spin", time.Second, ui.Linear) * 360)
							ui.Text(c, "正在加载邮件…").FontSize(12).TextColor(t.TextMuted)
						})
					}
				})
			})
			return
		}
		if msg.HasFiles && len(msg.Attachments) == 0 && msg.AccountID != "demo" && !isDraftMessage(*msg) {
			// A cached body has no attachment bytes; fetch them once when the
			// message is opened. The attachments bar shows the progress.
			a.ensureAttachments(msg)
		}
		body := ui.Column(c).Grow(1).Shrink(1).MinHeight(0).Children(func() {
			if a.richBody && strings.TrimSpace(msg.HTML) != "" && !isDraftMessage(*msg) {
				a.richBodyView(c, msg)
			} else {
				a.plainBodyView(c, msg)
			}
			if msg.HasFiles && !isDraftMessage(*msg) {
				a.attachmentsView(c, msg)
			}
		})
		enterPose(c, body, fmt.Sprintf("%s|body|%t", msg.ID, a.richBody), 8)
		if !isDraftMessage(*msg) {
			a.quickReplyBar(c, msg)
		}
	})
}

// quickReplyBar is the one-line reply composer at the bottom of the reader.
// Enter sends; the full compose window is still one toolbar click away.
func (a *app) quickReplyBar(c *ui.Context, msg *Message) {
	t := c.Theme()
	ui.Column(c).FillWidth().Shrink(0).Padding(12, 24).Gap(8).
		Background(t.Surface).BorderWidth(1, 0, 0, 0).BorderColor(t.Border).Children(func() {
		if a.quickReplyErr != "" {
			ui.Text(c, a.quickReplyErr).FontSize(12).TextColor(t.Danger).Wrap()
		}
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			input := uiField(c, &a.quickReply).Grow(1).Shrink(1)
			input.Placeholder("快速回复 " + msg.FromName + "…")
			if input.Submitted() {
				a.sendQuickReply(msg)
			}
			label := "发送"
			if a.quickReplyBusy {
				label = "发送中…"
			}
			send := ui.PrimaryButton(c, label).FontSize(14).Height(38).Radius(8).Shrink(0).
				Disabled(a.quickReplyBusy || strings.TrimSpace(a.quickReply) == "")
			if send.Clicked() {
				a.sendQuickReply(msg)
			}
		})
	})
}

// quickReplyOutgoing builds the reply headers and body without touching the
// compose window. It keeps the whole References chain so the reply lands in
// the same conversation in other clients too.
func quickReplyOutgoing(acc *Account, msg *Message, text string) mail.Outgoing {
	out := mail.Outgoing{
		From:    mail.Address{Name: acc.Name, Email: acc.Email},
		To:      []mail.Address{{Name: msg.FromName, Email: msg.FromEmail}},
		Subject: replySubject(msg.Subject),
		Text:    text,
		HTML:    textToHTML(text),
	}
	if id := msg.MessageID(); id != "" {
		out.InReplyTo = []string{id}
		seen := map[string]bool{}
		for _, ref := range append(append([]string(nil), msg.References...), id) {
			ref = strings.Trim(strings.TrimSpace(ref), "<>")
			if ref == "" || seen[strings.ToLower(ref)] {
				continue
			}
			seen[strings.ToLower(ref)] = true
			out.References = append(out.References, ref)
		}
	}
	return out
}

func (a *app) sendQuickReply(msg *Message) {
	text := strings.TrimSpace(a.quickReply)
	if text == "" || a.quickReplyBusy {
		return
	}
	acc := a.accountByID(msg.AccountID)
	if acc == nil {
		acc = a.activeAccountValue()
	}
	if acc == nil {
		a.quickReplyErr = "没有可用的发件账户"
		a.refresh()
		return
	}
	if _, err := parseAddresses(msg.FromEmail); err != nil {
		a.quickReplyErr = "收件人地址不正确：" + err.Error()
		a.refresh()
		return
	}
	out := quickReplyOutgoing(acc, msg, text)
	if acc.ID == "demo" {
		a.quickReply = ""
		a.quickReplyErr = ""
		a.quickReplyBusy = true
		a.status = "已发送（演示）"
		a.refresh()
		go func() {
			time.Sleep(400 * time.Millisecond)
			a.update(func() {
				a.quickReplyBusy = false
				a.refresh()
			})
		}()
		return
	}
	secret := a.secretForAccount(acc)
	if secret == "" {
		a.quickReplyErr = "账户凭据已失效，请重新添加账户"
		a.refresh()
		return
	}
	a.quickReplyBusy = true
	a.quickReplyErr = ""
	a.refresh()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		err := mail.Send(ctx, toMailAccount(*acc), secret, out)
		a.update(func() {
			a.quickReplyBusy = false
			switch {
			case err == nil:
				a.quickReply = ""
				a.status = "已发送"
			case isTransientSendError(err) && a.store != nil:
				if qerr := a.enqueueOutbox(acc, out); qerr == nil {
					a.quickReply = ""
					a.status = "网络不可用，已存入发件箱"
					a.refreshOutboxCount()
				} else {
					a.quickReplyErr = "无法加入发件箱：" + qerr.Error()
				}
			default:
				a.quickReplyErr = connectionError(err)
			}
			a.refresh()
		})
	}()
}

// plainBodyView is the quiet, selectable plain-text reader. It keeps the
// message's paragraph rhythm and stays out of the way.
func (a *app) plainBodyView(c *ui.Context, msg *Message) {
	t := c.Theme()
	ui.Scroll(c).Grow(1).Children(func() {
		a.readerColumn(c).Padding(24).Gap(16).Children(func() {
			body := strings.ReplaceAll(msg.Body, "\r\n", "\n")
			if strings.TrimSpace(body) == "" && strings.TrimSpace(msg.HTML) != "" {
				// An HTML-only message still reads as text when the reader
				// is switched to plain text, links included.
				html := inlineCIDImages(msg.HTML, msg.Attachments)
				text := richtext.ParseHTML(sanitizeEmailHTML(removeRemoteImages(html)))
				body = strings.ReplaceAll(text.String(), string(richtext.ObjectReplacement), "")
			}
			for _, para := range strings.Split(body, "\n\n") {
				para = strings.TrimSpace(para)
				if para == "" {
					continue
				}
				a.plainParagraph(c, para)
			}
			if strings.TrimSpace(msg.Body) == "" {
				ui.Text(c, "这封邮件没有可显示的正文。").FontSize(14).TextColor(t.TextMuted)
			}
		})
	})
}

// plainParagraph renders one plain-text paragraph and makes bare URLs and
// addresses clickable, with a context menu that opens or copies the target.
func (a *app) plainParagraph(c *ui.Context, text string) {
	t := c.Theme()
	text = joinWrappedLinks(text)
	matches := plainLinkRE.FindAllStringIndex(text, -1)
	ui.RichText(c).FontSize(14).LineHeight(1.7).TextColor(t.Text).Selectable().Children(func() {
		last := 0
		for _, loc := range matches {
			if loc[0] > last {
				ui.Text(c, text[last:loc[0]])
			}
			raw := text[loc[0]:loc[1]]
			label := trimLinkEnd(raw)
			if label == "" {
				// The match is only punctuation: leave it as prose.
				ui.Text(c, raw)
				last = loc[1]
				continue
			}
			href := label
			if strings.Contains(label, "@") && !strings.HasPrefix(strings.ToLower(label), "mailto:") {
				href = "mailto:" + label
			}
			link := ui.Link(c, label, href).TextColor(t.Accent).Underline()
			link.ContextMenu(func(m *ui.Menu) {
				if m.Item("打开链接：" + linkLabel(href, 40)).Chosen() {
					a.openLink(href)
				}
				if m.Item("复制链接").Chosen() {
					mygo.Clipboard.WriteText(href)
					a.status = "已复制链接"
					a.refresh()
				}
			})
			last = loc[0] + len(label)
		}
		if last < len(text) {
			ui.Text(c, text[last:])
		}
	})
}

// readerDocument is the rich text reader's document for the message it
// shows. The editor keeps its caret, selection and the link a press began
// on in the document it was given, and publishes the caret there before the
// context menu opens; the app must pass the same document from frame to
// frame, or a right-click reads a caret reset to the end of the mail.
type readerDocument struct {
	key uint64
	doc *richtext.Document
}

// richBodyView turns the message's HTML into MyGo's native rich text. It
// keeps headings, lists, quotations, links, bold/italic and inline code, and
// never executes or loads remote content.
func (a *app) richBodyView(c *ui.Context, msg *Message) {
	html := inlineCIDImages(msg.HTML, msg.Attachments)
	if cached := a.remoteHTML[msg.ID]; cached != "" {
		html = cached
	}
	hasRemote := hasRemoteImages(html)
	if !a.remoteImages[msg.ID] {
		html = removeRemoteImages(html)
	}
	clean := sanitizeEmailHTML(html)
	sum := fnv.New64a()
	_, _ = io.WriteString(sum, msg.ID)
	_, _ = sum.Write([]byte{0})
	_, _ = io.WriteString(sum, clean)
	key := sum.Sum64()
	if a.richDoc == nil || a.richDoc.key != key {
		a.richDoc = &readerDocument{key: key, doc: richtext.NewDocument(linkImageRuns(clean, richtext.ParseHTML(clean)))}
	}
	doc := a.richDoc.doc
	if doc.Text().Len() == 0 {
		a.plainBodyView(c, msg)
		return
	}
	a.readerColumn(c).Grow(1).Padding(16, 24).Children(func() {
		theme := richtext.DefaultTheme(c.Theme())
		theme.Link = c.Theme().Accent
		theme.ParagraphSpacing = 0.6
		theme.Headings = [6]richtext.HeadingStyle{
			{Size: 1.4, Weight: 600, Top: 0.6, Bottom: 0.2},
			{Size: 1.25, Weight: 600, Top: 0.5, Bottom: 0.2},
			{Size: 1.12, Weight: 600, Top: 0.4, Bottom: 0.16},
			{Size: 1.05, Weight: 600, Top: 0.35, Bottom: 0.14},
			{Size: 1.0, Weight: 600, Top: 0.3, Bottom: 0.12},
			{Size: 1.0, Weight: 600, Top: 0.25, Bottom: 0.1},
		}
		if hasRemote && !a.remoteImages[msg.ID] {
			a.remoteImageBanner(c, msg)
		}
		richtext.EditorBase(c, doc, richtext.EditorOptions{
			Label:    "邮件正文",
			Font:     ui.Font{Size: 14, LineHeight: 1.65},
			Theme:    theme,
			ReadOnly: true,
			OnLink: func(url string) {
				a.openLink(url)
			},
			Menu: func(m *ui.Menu) {
				if link := linkAtCaret(doc); link != "" {
					if m.Item("打开链接：" + linkLabel(link, 48)).Chosen() {
						a.openLink(link)
					}
					if m.Item("复制链接").Chosen() {
						mygo.Clipboard.WriteText(link)
						a.status = "已复制链接"
						a.refresh()
					}
					m.Separator()
				}
				m.EditItems()
			},
		}).Grow(1)
	})
}

// attachmentsView lists the files carried by the message. A cached message
// without bytes offers a download action; a fetched message can open or save
// each file.
func (a *app) attachmentsView(c *ui.Context, msg *Message) {
	files := fileAttachments(msg.Attachments)
	if len(files) == 0 {
		if len(msg.Attachments) > 0 {
			return // inline images are shown in the body
		}
		if !msg.HasFiles {
			return
		}
		key := msg.ID
		if key == "" {
			key = fmt.Sprintf("%s:%d", msg.AccountID, msg.UID)
		}
		t := c.Theme()
		ui.Row(c).FillWidth().Padding(12, 24).Gap(8).AlignItems(ui.Center).
			BorderWidth(1, 0, 0, 0).BorderColor(t.Border).Children(func() {
			ui.Icon(c, icon("paperclip")).FontSize(14).TextColor(t.TextMuted)
			if a.loadingAttachments[key] || a.loadingBody[key] {
				spin := ui.Icon(c, icon("loader-circle")).FontSize(14).TextColor(t.TextMuted)
				spin.Rotate(spin.Loop("attach-spin", time.Second, ui.Linear) * 360)
				ui.Text(c, "正在下载附件…").FontSize(12).TextColor(t.TextMuted)
				return
			}
			if err := a.bodyErr[key]; err != "" {
				ui.Text(c, err).FontSize(12).TextColor(t.Danger).Grow(1).SingleLine()
				uiQuietButton(c, "重试", func() {
					delete(a.bodyErr, key)
					delete(a.loadingBody, key)
					delete(a.loadingAttachments, key)
					a.ensureAttachments(msg)
					a.refresh()
				})
				return
			}
			ui.Text(c, "附件尚未下载").FontSize(12).TextColor(t.TextMuted).Grow(1)
			uiQuietButton(c, "下载附件", func() {
				a.ensureAttachments(msg)
				a.refresh()
			})
		})
		return
	}
	t := c.Theme()
	ui.Column(c).FillWidth().Padding(16, 32, 20, 32).BorderWidth(1, 0, 0, 0).BorderColor(t.Border).Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, icon("paperclip")).FontSize(14).TextColor(t.TextMuted)
			title := fmt.Sprintf("附件 · %d 个", len(files))
			ui.Text(c, title).FontSize(12).FontWeight(500).TextColor(t.TextMuted)
			ui.Spacer(c)
		})
		ui.Row(c).Wrap().Gap(8).Padding(12, 0, 0, 0).Children(func() {
			for _, att := range files {
				att := att
				card := ui.Box(c).Width(248).Padding(12).Radius(12)
				bg := uiMutedSurface(t)
				if card.Hovered() {
					bg = t.SurfacePressed
				}
				card.Background(card.AnimateColor("attach-bg-"+att.Filename, bg, motionAnim(motionStandard)))
				card.Children(func() {
					ui.Row(c).Gap(12).AlignItems(ui.Center).Children(func() {
						ui.Box(c).Size(30, 30).Radius(8).Background(t.Surface).Center().Children(func() {
							ui.Icon(c, icon(attachmentIcon(att))).FontSize(15).TextColor(t.TextMuted)
						})
						ui.Column(c).Grow(1).Gap(4).Children(func() {
							ui.Text(c, att.Filename).FontSize(14).SingleLine()
							ui.Text(c, formatBytes(att.Size)).FontSize(12).TextColor(t.TextMuted)
						})
						if ui.ButtonBase(c).Label("打开附件").Tooltip("打开").Width(28).Height(28).Center().Radius(8).Children(func() {
							ui.Icon(c, icon("external-link")).FontSize(14).TextColor(t.TextMuted)
						}).Clicked() {
							a.openAttachment(msg, att)
						}
						if ui.ButtonBase(c).Label("保存附件").Tooltip("保存").Width(28).Height(28).Center().Radius(8).Children(func() {
							ui.Icon(c, icon("download")).FontSize(14).TextColor(t.TextMuted)
						}).Clicked() {
							a.saveAttachment(msg, att)
						}
					})
				})
			}
		})
	})
}

func (a *app) remoteImageBanner(c *ui.Context, msg *Message) {
	t := c.Theme()
	ui.Row(c).Gap(8).AlignItems(ui.Center).Padding(8, 12).Radius(8).Background(uiMutedSurface(t)).Children(func() {
		ui.Icon(c, icon("eye")).FontSize(14).TextColor(t.TextMuted)
		if a.loadingRemote[msg.ID] {
			ui.Text(c, "正在加载远程图片…").FontSize(12).TextColor(t.TextMuted).Grow(1)
			spin := ui.Icon(c, icon("loader-circle")).FontSize(14).TextColor(t.TextMuted)
			spin.Rotate(spin.Loop("remote-spin", time.Second, ui.Linear) * 360)
			return
		}
		if a.remoteFailed[msg.ID] {
			ui.Text(c, "远程图片未能加载").FontSize(12).TextColor(t.TextMuted).Grow(1)
			uiQuietButton(c, "重试", func() { a.loadRemoteImages(msg) })
			return
		}
		ui.Text(c, "远程图片已阻止").FontSize(12).TextColor(t.TextMuted).Grow(1)
		if normalizeSenderEmail(msg.FromEmail) != "" && !a.isTrustedSender(msg.FromEmail) {
			uiQuietButton(c, "始终信任此发件人", func() {
				a.trustSender(msg.FromEmail)
				a.loadRemoteImages(msg)
			})
		}
		uiQuietButton(c, "显示图片", func() { a.loadRemoteImages(msg) })
	})
}

func normalizeSenderEmail(email string) string {
	return strings.ToLower(strings.TrimSpace(email))
}

func (a *app) isTrustedSender(email string) bool {
	key := normalizeSenderEmail(email)
	return key != "" && a.trustedSenders[key]
}

func (a *app) trustSender(email string) {
	key := normalizeSenderEmail(email)
	if key == "" {
		return
	}
	if a.trustedSenders == nil {
		a.trustedSenders = map[string]bool{}
	}
	a.trustedSenders[key] = true
	a.saveState()
}

func (a *app) loadRemoteImages(msg *Message) {
	if msg == nil || a.loadingRemote[msg.ID] {
		return
	}
	if a.loadingRemote == nil {
		a.loadingRemote = map[string]bool{}
	}
	if a.remoteImages == nil {
		a.remoteImages = map[string]bool{}
	}
	if a.remoteHTML == nil {
		a.remoteHTML = map[string]string{}
	}
	if a.remoteFailed == nil {
		a.remoteFailed = map[string]bool{}
	}
	msgID := msg.ID
	html := inlineCIDImages(msg.HTML, msg.Attachments)
	if cached := a.remoteHTML[msgID]; cached != "" {
		html = cached
	}
	delete(a.remoteFailed, msgID)
	a.loadingRemote[msgID] = true
	a.refresh()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		loaded, any := fetchRemoteImages(ctx, html)
		a.update(func() {
			delete(a.loadingRemote, msgID)
			if any {
				delete(a.remoteFailed, msgID)
				a.remoteHTML[msgID] = loaded
				a.remoteImages[msgID] = true
				a.status = "已显示远程图片"
			} else {
				a.remoteFailed[msgID] = true
				a.status = "远程图片加载失败"
			}
			a.refresh()
		})
	}()
}

var remoteImgRE = regexp.MustCompile(`(?is)<img\b[^>]*\bsrc\s*=\s*["'](https?://[^"']+)["'][^>]*>`)

func hasRemoteImages(html string) bool { return remoteImgRE.MatchString(html) }

func removeRemoteImages(html string) string {
	return remoteImgRE.ReplaceAllString(html, "")
}

func fetchRemoteImages(ctx context.Context, html string) (string, bool) {
	matches := remoteImgRE.FindAllStringSubmatch(html, -1)
	if len(matches) == 0 {
		return html, false
	}
	client := remoteImageClientFactory()
	seen := map[string]string{}
	total := 0
	any := false
	for _, match := range matches {
		if len(match) < 2 {
			continue
		}
		src := match[1]
		if data, ok := seen[src]; ok {
			html = strings.ReplaceAll(html, src, data)
			continue
		}
		parsed, err := url.Parse(src)
		if err != nil {
			continue
		}
		scheme := strings.ToLower(parsed.Scheme)
		if scheme != "http" && scheme != "https" {
			continue
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, src, nil)
		if err != nil {
			continue
		}
		req.Header.Set("User-Agent", "AE-Mail/1.0")
		resp, err := client.Do(req)
		if err != nil {
			continue
		}
		data, readErr := io.ReadAll(io.LimitReader(resp.Body, 5<<20))
		resp.Body.Close()
		mediaType, allowedMIME := isAllowedRemoteImageContentType(resp.Header.Get("Content-Type"))
		if readErr != nil || resp.StatusCode != http.StatusOK || !allowedMIME {
			continue
		}
		if total+len(data) > 20<<20 {
			continue
		}
		total += len(data)
		uri := "data:" + mediaType + ";base64," + base64.StdEncoding.EncodeToString(data)
		seen[src] = uri
		html = strings.ReplaceAll(html, src, uri)
		any = true
	}
	return html, any
}

func attachmentIcon(att Attachment) string {
	ct := strings.ToLower(att.ContentType)
	switch {
	case strings.HasPrefix(ct, "image/"):
		return "eye"
	case strings.Contains(ct, "pdf"):
		return "file-text"
	default:
		return "file-text"
	}
}

func (a *app) openAttachment(msg *Message, att Attachment) {
	if len(att.Data) == 0 {
		a.ensureAttachments(msg)
		a.status = "正在下载附件…"
		a.refresh()
		return
	}
	if isDangerousAttachment(att.Filename) {
		a.err = fmt.Sprintf("出于安全考虑，不能直接打开高危附件“%s”，请使用“保存”按钮下载后再谨慎检查", safeAttachmentName(att.Filename))
		a.refresh()
		return
	}
	path, err := writeAttachmentTemp(att)
	if err != nil {
		a.err = "无法打开附件：" + err.Error()
		a.refresh()
		return
	}
	if err := mygo.Shell.OpenPath(path); err != nil {
		a.err = "无法打开附件：" + err.Error()
	} else {
		a.status = "已打开 " + att.Filename
	}
	a.refresh()
}

func (a *app) saveAttachment(msg *Message, att Attachment) {
	if len(att.Data) == 0 {
		a.ensureAttachments(msg)
		a.status = "正在下载附件…"
		a.refresh()
		return
	}
	go func() {
		path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
			Parent:      a.win,
			Title:       "保存附件",
			DefaultPath: safeAttachmentName(att.Filename),
		})
		if err != nil || path == "" {
			return
		}
		if err := os.WriteFile(path, att.Data, 0o600); err != nil {
			a.update(func() {
				a.err = "保存附件失败：" + err.Error()
				a.refresh()
			})
			return
		}
		mygo.Shell.ShowItemInFolder(path)
		a.update(func() {
			a.status = "已保存 " + att.Filename
			a.refresh()
		})
	}()
}

func writeAttachmentTemp(att Attachment) (string, error) {
	dir := filepath.Join(os.TempDir(), "ae-mail-attachments")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	name := safeAttachmentName(att.Filename)
	path := filepath.Join(dir, fmt.Sprintf("%d-%s", time.Now().UnixNano(), name))
	if err := os.WriteFile(path, att.Data, 0o600); err != nil {
		return "", err
	}
	return path, nil
}

func (a *app) readingHeader(c *ui.Context, msg *Message, thread []Message) ui.Element {
	t := c.Theme()
	draft := isDraftMessage(*msg)
	hdr := a.readerColumn(c).Padding(24, 24, 16, 24).Gap(16)
	hdr.Children(func() {
		// The subject gets the full width. Actions live on their own row so a
		// long subject wraps naturally instead of being squeezed into a column
		// one word wide by the toolbar.
		ui.Row(c).AlignItems(ui.Start).Gap(8).Children(func() {
			ui.Text(c, msg.Subject).FontSize(20).FontWeight(600).LetterSpacing(-0.2).Wrap().Grow(1)
			if strings.TrimSpace(msg.HTML) != "" && !draft {
				label := "纯文本"
				if !a.richBody {
					label = "富文本"
				}
				uiQuietButton(c, label, func() {
					a.richBody = !a.richBody
					a.win.Invalidate()
				})
			}
			if a.threadView && len(thread) > 1 {
				ui.MenuButton(c, fmt.Sprintf("对话 %d 封", len(thread)), func(m *ui.Menu) {
					for _, tm := range thread {
						tm := tm
						label := fmt.Sprintf("%s · %s", tm.FromName, formatListTime(tm.Date))
						if m.Item(label).Checked(tm.ID == msg.ID).Chosen() {
							a.threadFocusID = tm.ID
							a.refresh()
						}
					}
				}).FontSize(12).Padding(4, 8)
			}
		})
		// The sender block and the date share a row while the pane has room; when
		// it narrows, the date wraps under the sender instead of squeezing it.
		ui.Row(c).Gap(12).AlignItems(ui.Center).Wrap().Children(func() {
			avatarName := msg.FromName
			if draft {
				avatarName = "草稿"
			}
			uiAvatar(c, avatarName, 32, false)
			ui.Column(c).Gap(4).Grow(1).MinWidth(160).Shrink(1).Children(func() {
				if draft {
					ui.Text(c, "草稿").FontSize(14).FontWeight(600).SingleLine()
					ui.Text(c, "收件人："+strings.Join(msg.To, "、")).FontSize(12).TextColor(t.TextMuted).SingleLine()
				} else {
					ui.Text(c, msg.FromName).FontSize(14).FontWeight(600).SingleLine()
					ui.Text(c, msg.FromEmail).FontSize(12).TextColor(t.TextMuted).SingleLine()
					if a.folderFor(msg) == "sent" && len(msg.To) > 0 {
						// On sent mail the recipient is the address worth showing.
						ui.Text(c, "收件人："+strings.Join(msg.To, "、")).FontSize(12).TextColor(t.TextMuted).SingleLine()
					}
				}
			})
			ui.Text(c, formatFullTime(msg.Date)).FontSize(12).TextColor(t.TextMuted).SingleLine().Shrink(0)
		})
		ui.Row(c).AlignItems(ui.Center).Gap(4).Wrap().Children(func() {
			if draft {
				if ui.PrimaryButton(c, "继续编辑").FontSize(14).Height(32).Radius(8).Clicked() {
					a.openDraftMessage(msg)
				}
				uiQuietButton(c, "删除草稿", func() {
					a.deleteDraft(draftIDFromMessage(*msg))
					a.removeMessage(msg.ID)
					a.status = "已删除草稿"
					a.win.Invalidate()
				})
				return
			}
			a.readingAction(c, "reply", "回复", t.TextMuted, func() { a.openReply(msg, false) })
			a.readingAction(c, "reply-all", "全部回复", t.TextMuted, func() { a.openReply(msg, true) })
			a.readingAction(c, "forward", "转发", t.TextMuted, func() { a.openForward(msg) })
			starColor := t.TextMuted
			if msg.Starred {
				starColor = t.Warning
			}
			a.readingAction(c, "star", "切换星标", starColor, func() { a.toggleStarByID(msg.ID) })
			a.readingAction(c, "mail", "标记未读", t.TextMuted, func() { a.setSeenByID(msg, false) })
			if a.folderFor(msg) != "trash" {
				a.readingAction(c, "archive", "归档", t.TextMuted, func() { a.moveMessage(msg, "archive") })
			}
			deleteLabel := "删除"
			if a.folderFor(msg) == "trash" {
				deleteLabel = "永久删除"
			}
			a.readingAction(c, "trash-2", deleteLabel, t.TextMuted, func() { a.moveMessage(msg, "trash") })
			a.readingMoveAction(c, msg)
		})
	})
	return hdr
}

func (a *app) isThreadExpanded(anchorID string) bool {
	if a.threadExpanded == nil {
		return false
	}
	return a.threadExpanded[anchorID]
}

func (a *app) toggleThreadExpanded(anchorID string) {
	if a.threadExpanded == nil {
		a.threadExpanded = map[string]bool{}
	}
	a.threadExpanded[anchorID] = !a.threadExpanded[anchorID]
	a.refresh()
}

// threadCardsView renders compact, quiet inline cards for the other messages in
// the active conversation between the header and the current message body.
func (a *app) threadCardsView(c *ui.Context, msg *Message, thread []Message) {
	if msg == nil {
		return
	}
	earlier := earlierThreadMessages(thread, msg.ID)
	if len(earlier) == 0 {
		return
	}
	anchorKey := a.threadAnchorID
	if anchorKey == "" {
		anchorKey = msg.ID
	}
	expanded := a.isThreadExpanded(anchorKey)
	visible, hiddenCount := visibleThreadCards(earlier, expanded)
	t := c.Theme()

	ui.Column(c).FillWidth().Padding(12, 24).Gap(4).
		Background(t.Background).BorderWidth(0, 0, 1, 0).BorderColor(t.Border).Children(func() {
		if hiddenCount > 0 {
			a.threadExpandPill(c, anchorKey, hiddenCount, expanded)
		}
		for i, tm := range visible {
			a.threadCardRow(c, tm, i)
		}
	})
}

func (a *app) threadExpandPill(c *ui.Context, anchorKey string, hiddenCount int, expanded bool) {
	t := c.Theme()
	label := fmt.Sprintf("展开更早的 %d 封邮件", hiddenCount)
	iconName := "chevron-right"
	if expanded {
		label = fmt.Sprintf("收起更早的 %d 封邮件", hiddenCount)
		iconName = "chevron-down"
	}
	ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
		pill := ui.ButtonBase(c).Label(label).Padding(4, 12).Radius(999).
			Border(1, t.Border).Gap(8).AlignItems(ui.Center)
		bg := ui.Transparent
		if pill.Hovered() {
			bg = t.SurfaceHover
		}
		pill.Background(pill.AnimateColor("thread-pill-"+anchorKey, bg, ui.Animation{Duration: motionFast, Ease: motionEase})).
			Children(func() {
				ui.Icon(c, icon(iconName)).FontSize(12).TextColor(t.TextMuted)
				ui.Text(c, label).FontSize(12).TextColor(t.TextMuted).SingleLine()
			})
		if pill.Clicked() {
			a.toggleThreadExpanded(anchorKey)
		}
	})
}

func (a *app) threadCardRow(c *ui.Context, tm Message, index int) {
	t := c.Theme()
	sender := strings.TrimSpace(tm.FromName)
	if sender == "" {
		sender = strings.TrimSpace(tm.FromEmail)
	}
	if sender == "" && isDraftMessage(tm) {
		sender = "草稿"
	}
	preview := threadCardPreview(tm)
	cardLabel := sender
	if preview != "" {
		cardLabel = sender + " " + preview
	}
	card := ui.ButtonBase(c).Label(cardLabel).FillWidth().Padding(8, 12).Radius(8).
		Gap(12).AlignItems(ui.Center)
	bg := ui.Transparent
	if card.Hovered() {
		bg = t.SurfaceHover
	}
	animKey := fmt.Sprintf("thread-card-%s-%d", tm.ID, index)
	card.Background(card.AnimateColor(animKey, bg, motionAnim(motionFast)))
	card.
		Children(func() {
			uiAvatar(c, msgAvatarName(tm), 26, tm.Unread)
			nameColor := t.Text.Mix(t.TextMuted, 0.45)
			if tm.Unread {
				nameColor = t.Text
			}
			name := ui.Text(c, sender).FontSize(14).TextColor(nameColor).SingleLine().MaxWidth(180).Shrink(0)
			if tm.Unread {
				name.FontWeight(600)
			}
			if preview != "" {
				ui.Text(c, preview).FontSize(12).TextColor(t.TextMuted).SingleLine().Grow(1)
			} else {
				ui.Spacer(c)
			}
			if tm.HasFiles {
				ui.Icon(c, icon("paperclip")).FontSize(13).TextColor(t.TextMuted).Shrink(0)
			}
			ui.Text(c, formatListTime(tm.Date)).FontSize(12).TextColor(t.TextMuted).Shrink(0)
		})
	if card.Clicked() {
		a.threadFocusID = tm.ID
		a.refresh()
	}
}

// readingAction is a compact icon button for the reader's action row.
func (a *app) readingAction(c *ui.Context, iconName, label string, color ui.Color, fn func()) {
	b := ui.ButtonBase(c).Label(label).Tooltip(label).Width(32).Height(32).Center().Radius(8)
	bg := ui.Transparent
	if b.Hovered() {
		bg = c.Theme().SurfaceHover
	}
	b.Background(b.AnimateColor("reading-action-bg", bg, motionAnim(motionFast)))
	b.Children(func() {
		ui.Icon(c, icon(iconName)).FontSize(16).TextColor(color)
	})
	if b.Clicked() {
		fn()
	}
}

// readingMoveAction is the icon form of the folder menu, matching the other
// reader actions instead of adding a text button to the row.
func (a *app) readingMoveAction(c *ui.Context, msg *Message) {
	b := ui.ButtonBase(c).Label("移动").Tooltip("移动到文件夹").Width(32).Height(32).Center().Radius(8)
	bg := ui.Transparent
	if b.Hovered() {
		bg = c.Theme().SurfaceHover
	}
	b.Background(b.AnimateColor("reading-action-bg", bg, motionAnim(motionFast)))
	b.Children(func() {
		ui.Icon(c, icon("folder")).FontSize(16).TextColor(c.Theme().TextMuted)
	})
	b.PopoverMenuButton(func(m *ui.Menu) {
		a.moveMenuItems(m, msg)
	})
}

func (a *app) moveMenuItems(m *ui.Menu, msg *Message) {
	current := a.folderFor(msg)
	for _, f := range a.folders {
		if f.ID == current || f.ID == "unified" || f.ID == "starred" || f.ID == "drafts" {
			continue
		}
		f := f
		if m.Item(f.Name).Chosen() {
			a.moveMessage(msg, f.ID)
		}
	}
	if len(a.folders) == 0 {
		m.Item("没有可用文件夹").Disabled(true)
	}
}

func (a *app) toggleStarByID(id string) {
	msg := a.messageByID(id)
	if msg == nil {
		return
	}
	value := !msg.Starred
	msg.Starred = value
	a.applyStar(id, msg.AccountID, msg.UID, value)
	if value {
		a.status = "已加星标"
	} else {
		a.status = "已取消星标"
	}
	accountID := msg.AccountID
	if a.store != nil && accountID != "demo" {
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
			defer cancel()
			_ = a.store.SetFlagged(ctx, accountID, a.folderFor(msg), msg.UID, value)
		}()
	}
	if accountID == "demo" {
		return
	}
	acc := a.accountByID(accountID)
	if acc == nil {
		return
	}
	secret := a.secretForAccount(acc)
	if secret == "" {
		return
	}
	folder := a.remoteForFolder(a.folderFor(msg))
	uid := msg.UID
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		client, err := mail.Connect(ctx, toMailAccount(*acc), secret)
		if err == nil {
			defer client.Close()
			err = client.SetFlag(ctx, folder, uid, "flagged", value)
		}
		a.update(func() {
			if err != nil {
				a.err = connectionError(err)
				a.applyStar(id, accountID, uid, !value)
				a.refresh()
			}
		})
	}()
}

func (a *app) messageByID(id string) *Message {
	for i := range a.messages {
		if a.messages[i].ID == id {
			return &a.messages[i]
		}
	}
	for i := range a.searchHits {
		if a.searchHits[i].ID == id {
			return &a.searchHits[i]
		}
	}
	return nil
}

func (a *app) applyStar(id, accountID string, uid uint32, value bool) {
	for i := range a.messages {
		if a.messages[i].ID == id {
			a.messages[i].Starred = value
		}
	}
	for i := range a.searchHits {
		if a.searchHits[i].ID == id {
			a.searchHits[i].Starred = value
		}
	}
	if a.folder == "starred" && !value {
		a.removeMessage(id)
	}
	a.refresh()
}

// setSeenByID marks a message read or unread here and on the server.
func (a *app) setSeenByID(msg *Message, seen bool) {
	if msg == nil {
		return
	}
	id, accountID, uid := msg.ID, msg.AccountID, msg.UID
	folder := a.folderFor(msg)
	wasUnread := msg.Unread
	setLocal := func(value bool) {
		for i := range a.messages {
			if a.messages[i].ID == id {
				a.messages[i].Unread = !value
			}
		}
		for i := range a.searchHits {
			if a.searchHits[i].ID == id {
				a.searchHits[i].Unread = !value
			}
		}
		if value {
			a.status = "已标记为已读"
		} else {
			a.status = "已标记为未读"
		}
		a.refresh()
	}
	setLocal(seen)
	if !seen {
		// Keep the reading pane from marking it read again right away.
		a.readDone = true
	}
	if seen && wasUnread {
		a.bumpFolderUnread(folder, -1)
	} else if !seen && !wasUnread {
		a.bumpFolderUnread(folder, 1)
	}
	if accountID == "demo" {
		return
	}
	if a.store != nil {
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
			defer cancel()
			_ = a.store.SetSeen(ctx, accountID, folder, uid, seen)
		}()
	}
	acc := a.accountByID(accountID)
	if acc == nil {
		return
	}
	secret := a.secretForAccount(acc)
	if secret == "" {
		return
	}
	remote := a.remoteForFolder(folder)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		client, err := mail.Connect(ctx, toMailAccount(*acc), secret)
		if err == nil {
			defer client.Close()
			err = client.SetFlag(ctx, remote, uid, "\\Seen", seen)
		}
		if err != nil {
			a.update(func() {
				a.err = connectionError(err)
			})
		}
	}()
}

func fileAttachments(atts []Attachment) []Attachment {
	out := make([]Attachment, 0, len(atts))
	for _, att := range atts {
		if !att.Inline {
			out = append(out, att)
		}
	}
	return out
}

func attachmentsHaveData(atts []Attachment) bool {
	for _, att := range atts {
		if len(att.Data) > 0 {
			return true
		}
	}
	return false
}

// inlineCIDImages resolves cid: references in an HTML body to the bytes the
// MIME parser already decoded. The native rich text reader decodes data: image
// URIs and shows them in place; nothing is fetched from the network.
func inlineCIDImages(html string, atts []Attachment) string {
	for _, att := range atts {
		mediaType, ok := isAllowedRemoteImageContentType(att.ContentType)
		if att.ContentID == "" || len(att.Data) == 0 || !ok {
			continue
		}
		data := "data:" + mediaType + ";base64," + base64.StdEncoding.EncodeToString(att.Data)
		ids := []string{att.ContentID, url.PathEscape(att.ContentID), url.QueryEscape(att.ContentID)}
		for _, id := range ids {
			html = strings.ReplaceAll(html, "cid:"+id, data)
			html = strings.ReplaceAll(html, "cid:<"+id+">", data)
		}
	}
	return html
}

func linkAtCaret(doc *richtext.Document) string {
	if doc == nil {
		return ""
	}
	anchor, caret := doc.Selection()
	text := doc.Text()
	if caret < 0 || text.Len() == 0 {
		return ""
	}
	// A selection that lies in one link: that link, at either end.
	if anchor != caret {
		lo, hi := min(anchor, caret), max(anchor, caret)
		if link := text.AttributesAt(lo).Link; link != "" && lo < hi {
			if text.AttributesAt(hi-1).Link == link {
				return link
			}
		}
	}
	// The rune after the caret first: a right-click at the start of a link
	// leaves the caret there, and the rune before it belongs to what came
	// before, often another link.
	if caret < text.Len() {
		if link := text.AttributesAt(caret).Link; link != "" {
			return link
		}
	}
	if caret > 0 {
		if link := text.AttributesAt(caret - 1).Link; link != "" {
			return link
		}
	}
	return ""
}

var plainLinkRE = regexp.MustCompile(`(?i)(https?://[^\s<>"']+|mailto:[^\s<>"']+|[\w.+-]+@[\w.-]+\.[A-Za-z]{2,})`)
