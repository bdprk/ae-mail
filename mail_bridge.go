package main

import (
	"fmt"
	"strings"

	"ae-mail/internal/mail"
)

func toMailServer(s Server) mail.Server {
	return mail.Server{Host: s.Host, Port: s.Port, TLS: mail.TLSMode(s.TLS)}
}

func toMailAccount(a Account) mail.Account {
	return mail.Account{
		ID:       a.ID,
		Name:     a.Name,
		Email:    a.Email,
		Username: a.Username,
		Auth:     a.Auth,
		Provider: a.Provider,
		IMAP:     toMailServer(a.IMAP),
		SMTP:     toMailServer(a.SMTP),
	}
}

func fromMailAccount(a mail.Account) Account {
	return Account{
		ID:       a.ID,
		Name:     a.Name,
		Email:    a.Email,
		Username: a.Username,
		Auth:     a.Auth,
		Provider: a.Provider,
		IMAP:     Server{Host: a.IMAP.Host, Port: a.IMAP.Port, TLS: string(a.IMAP.TLS)},
		SMTP:     Server{Host: a.SMTP.Host, Port: a.SMTP.Port, TLS: string(a.SMTP.TLS)},
	}
}

func fromMailFolder(f mail.Folder) Folder {
	out := Folder{
		ID:         f.Name,
		Name:       f.Name,
		Icon:       "folder",
		Unread:     f.Unread,
		Special:    f.SpecialUse,
		RemoteName: f.Name,
	}
	switch f.SpecialUse {
	case mail.SpecialUseInbox:
		out.ID, out.Name, out.Icon = "inbox", "收件箱", "inbox"
	case mail.SpecialUseSent:
		out.ID, out.Name, out.Icon = "sent", "已发送", "send"
	case mail.SpecialUseDrafts:
		out.ID, out.Name, out.Icon = "drafts", "草稿", "file-text"
	case mail.SpecialUseTrash:
		out.ID, out.Name, out.Icon = "trash", "废纸篓", "trash-2"
	case mail.SpecialUseJunk:
		out.ID, out.Name, out.Icon = "junk", "垃圾邮件", "circle-alert"
	case mail.SpecialUseArchive:
		out.ID, out.Name, out.Icon = "archive", "归档", "archive"
	case mail.SpecialUseFlagged:
		out.ID, out.Name, out.Icon = "starred", "星标邮件", "star"
	default:
		// Servers that do not advertise special-use still name their folders
		// predictably. Normalising the well-known ones keeps the sidebar in
		// Chinese and lets Move/Undo target them by logical id.
		switch strings.ToLower(strings.TrimSpace(f.Name)) {
		case "inbox", "收件箱":
			out.ID, out.Name, out.Icon = "inbox", "收件箱", "inbox"
		case "sent", "sent mail", "sent items", "sent messages", "已发送":
			out.ID, out.Name, out.Icon = "sent", "已发送", "send"
		case "drafts", "draft", "草稿", "草稿箱":
			out.ID, out.Name, out.Icon = "drafts", "草稿", "file-text"
		case "trash", "deleted", "deleted items", "deleted messages", "废纸篓", "已删除":
			out.ID, out.Name, out.Icon = "trash", "废纸篓", "trash-2"
		case "junk", "junk mail", "junk e-mail", "spam", "垃圾邮件":
			out.ID, out.Name, out.Icon = "junk", "垃圾邮件", "circle-alert"
		case "archive", "archives", "all mail", "归档":
			out.ID, out.Name, out.Icon = "archive", "归档", "archive"
		}
	}
	return out
}

func fromMailSummary(accountID string, m mail.MessageSummary) Message {
	to := make([]string, 0, len(m.To))
	for _, a := range m.To {
		to = append(to, a.Email)
	}
	cc := make([]string, 0, len(m.Cc))
	for _, a := range m.Cc {
		cc = append(cc, a.Email)
	}
	id := m.MessageID
	if strings.TrimSpace(id) == "" {
		// Some servers omit Message-ID; the UID is unique inside the account,
		// so it still gives the list rows a stable identity.
		id = fmt.Sprintf("%s#%d", accountID, m.UID)
	}
	return Message{
		ID:         id,
		AccountID:  accountID,
		UID:        m.UID,
		FromName:   displayNameOrAddress(m.From),
		FromEmail:  m.From.Email,
		To:         to,
		Cc:         cc,
		Subject:    m.Subject,
		Preview:    m.Preview,
		InReplyTo:  m.InReplyTo,
		References: append([]string(nil), m.References...),
		Date:       m.Date,
		Unread:     !m.Seen,
		Starred:    m.Flagged,
		HasFiles:   m.HasAttachments,
	}
}

func fromMailMessage(accountID string, m *mail.Message) Message {
	out := fromMailSummary(accountID, m.MessageSummary)
	out.Body = m.Text
	if strings.TrimSpace(out.Body) == "" && strings.TrimSpace(m.HTML) != "" {
		out.Body = htmlToText(m.HTML)
	}
	out.HTML = m.HTML
	out.Attachments = make([]Attachment, 0, len(m.Attachments))
	for _, att := range m.Attachments {
		out.Attachments = append(out.Attachments, Attachment{
			Filename:    att.Filename,
			ContentType: att.ContentType,
			ContentID:   att.ContentID,
			Inline:      att.Inline,
			Size:        att.Size,
			Data:        att.Data,
		})
	}
	return out
}

func toMailAttachments(atts []Attachment) []mail.Attachment {
	out := make([]mail.Attachment, 0, len(atts))
	for _, att := range atts {
		if len(att.Data) == 0 {
			continue
		}
		out = append(out, mail.Attachment{
			Filename:    att.Filename,
			ContentType: att.ContentType,
			ContentID:   att.ContentID,
			Inline:      att.Inline,
			Size:        att.Size,
			Data:        att.Data,
		})
	}
	return out
}

func displayNameOrAddress(a mail.Address) string {
	if strings.TrimSpace(a.Name) != "" {
		return a.Name
	}
	if a.Email != "" {
		return a.Email
	}
	return "未知发件人"
}

func htmlToText(s string) string {
	// A deliberately small fallback. The mail engine normally provides a
	// text/plain part; this only keeps a message readable when it does not.
	replacer := strings.NewReplacer(
		"<br>", "\n", "<br/>", "\n", "<br />", "\n",
		"</p>", "\n\n", "</div>", "\n", "</li>", "\n", "</tr>", "\n",
		"<script", "<!--script", "</script>", "-->",
		"<style", "<!--style", "</style>", "-->",
	)
	s = replacer.Replace(s)
	var b strings.Builder
	inTag := false
	for _, r := range s {
		switch r {
		case '<':
			inTag = true
		case '>':
			inTag = false
		default:
			if !inTag {
				b.WriteRune(r)
			}
		}
	}
	return strings.TrimSpace(b.String())
}
