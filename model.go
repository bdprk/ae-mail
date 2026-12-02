package main

import (
	"strings"
	"time"
)

// Server is one endpoint of a mail account.
type Server struct {
	Host string
	Port int
	TLS  string // "ssl", "starttls" or "none"
}

// Account is one configured mailbox.
type Account struct {
	ID        string
	Name      string
	Email     string
	Username  string
	Auth      string // "password" or "oauth2"
	Provider  string
	Signature string `json:"signature,omitempty"`
	IMAP      Server
	SMTP      Server
}

// Folder is one mailbox folder shown in the sidebar.
type Folder struct {
	ID         string
	Name       string
	Icon       string
	Unread     int
	Special    string
	RemoteName string
	Selected   bool
}

// Attachment is one file carried by a message. Data is empty until the full
// message has been fetched or read from the local cache.
type Attachment struct {
	Filename    string
	ContentType string
	ContentID   string
	Inline      bool
	Size        int
	Data        []byte
}

// Message is the data the list and the reading pane show.
type Message struct {
	ID           string
	AccountID    string
	Folder       string
	UID          uint32
	FromName     string
	FromEmail    string
	To           []string
	Cc           []string
	Subject      string
	Preview      string
	Body         string
	HTML         string
	InReplyTo    string
	References   []string
	Attachments  []Attachment
	Date         time.Time
	Unread       bool
	Starred      bool
	HasFiles     bool
	ThreadCount  int
	ThreadUnread int
}

func demoAccounts() []Account {
	return []Account{{
		ID:       "demo",
		Name:     "Personal",
		Email:    "parrishmary29@gmail.com",
		Username: "parrishmary29@gmail.com",
		Auth:     "password",
		Provider: "gmail",
		IMAP:     Server{Host: "imap.gmail.com", Port: 993, TLS: "ssl"},
		SMTP:     Server{Host: "smtp.gmail.com", Port: 465, TLS: "ssl"},
	}}
}

func demoFolders() []Folder {
	return []Folder{
		{ID: "inbox", Name: "收件箱", Icon: "inbox", Unread: 12, Special: "inbox", Selected: true},
		{ID: "starred", Name: "星标邮件", Icon: "star", Unread: 3, Special: "starred"},
		{ID: "sent", Name: "已发送", Icon: "send", Special: "sent"},
		{ID: "drafts", Name: "草稿", Icon: "file-text", Unread: 1, Special: "drafts"},
		{ID: "archive", Name: "归档", Icon: "archive", Special: "archive"},
		{ID: "trash", Name: "废纸篓", Icon: "trash-2", Special: "trash"},
	}
}

func demoMessages() []Message {
	now := time.Now()
	return []Message{
		{
			ID: "m1", AccountID: "demo", Folder: "inbox", UID: 1,
			FromName: "Mozilla Thunderbird", FromEmail: "no-reply@thunderbird.net",
			To:      []string{"parrishmary29@gmail.com"},
			Subject: "Welcome to your new inbox",
			Preview: "A calm place for everything that matters. Here are a few tips to get started.",
			Body:    "Hi Mary,\n\nWelcome to AE Mail. This is a quiet, local-first mail client designed to stay out of your way.\n\nA few things you can do right away:\n\n• Add another account from the account menu.\n• Press Ctrl+N to write a new message.\n• Use the search field to find anything in your cached mail.\n\nThat's it. No feeds, no recommendations, no noise.\n\n— The AE Mail team",
			Date:    now.Add(-18 * time.Minute), Unread: true, Starred: true, HasFiles: false,
		},
		{
			ID: "m2", AccountID: "demo", Folder: "inbox", UID: 2,
			FromName: "GitHub", FromEmail: "notifications@github.com",
			To:      []string{"parrishmary29@gmail.com"},
			Subject: "[ae-mail] Your build succeeded",
			Preview: "The Windows amd64 build finished in 2m 14s. All checks passed.",
			Body:    "Your build succeeded.\n\nRepository: ae-mail/ae-mail\nWorkflow: build-windows\nBranch: main\nCommit: 4f7c2a1\n\nAll checks passed. The installer artifact is ready to download.",
			HTML: `<h2>Build succeeded</h2>
<p>Repository: <strong>ae-mail/ae-mail</strong><br>Workflow: build-windows<br>Branch: main<br>Commit: 4f7c2a1</p>
<p><img src="cid:ae-logo" width="48" height="48" alt="AE Mail"> All checks passed. The installer artifact is ready to download.</p>
<ul><li>Windows amd64 build finished in 2m 14s</li><li>Installer and SHA-256 checksums attached</li></ul>
<p><a href="https://github.com/ae-mail/ae-mail/actions">View the workflow run</a></p>`,
			Attachments: []Attachment{
				demoAttachment("build.log", "build windows/amd64\nall checks passed\nartifact: ae-mail-setup.exe\n"),
				{Filename: "ae-logo.png", ContentType: "image/png", ContentID: "ae-logo", Inline: true, Size: len(logoPNG), Data: logoPNG},
			},
			Date: now.Add(-1 * time.Hour), Unread: true, HasFiles: true,
		},
		{
			ID: "m3", AccountID: "demo", Folder: "inbox", UID: 3,
			FromName: "林小满", FromEmail: "xiaoman.lin@example.com",
			To:      []string{"parrishmary29@gmail.com"},
			Subject: "周末的展览",
			Preview: "这周六下午有空吗？美术馆有一个摄影展，我想你应该会喜欢。",
			Body:    "嗨，\n\n这周六下午有空吗？美术馆有一个摄影展，主题是「城市里的光」，我想你应该会喜欢。\n\n如果去的话，我们可以先喝杯咖啡，再慢慢逛。\n\n小满",
			Date:    now.Add(-3 * time.Hour), Unread: true, Starred: false,
		},
		{
			ID: "m4", AccountID: "demo", Folder: "inbox", UID: 4,
			FromName: "Apple", FromEmail: "no_reply@apple.com",
			To:      []string{"parrishmary29@gmail.com"},
			Subject: "Your receipt from Apple",
			Preview: "Thank you for your purchase. Your invoice is attached.",
			Body:    "Thank you for your purchase.\n\nOrder ID: W123456789\nItem: iCloud+ 200 GB\nTotal: ¥21.00\n\nYour invoice is attached to this message.",
			Attachments: []Attachment{
				demoAttachment("invoice-W123456789.txt", "Apple invoice\nOrder: W123456789\niCloud+ 200 GB\nTotal: 21.00 CNY\n"),
			},
			Date: now.Add(-6 * time.Hour), Unread: false, HasFiles: true,
		},
		{
			ID: "m5", AccountID: "demo", Folder: "inbox", UID: 5,
			FromName: "Vercel", FromEmail: "notifications@vercel.com",
			To:      []string{"parrishmary29@gmail.com"},
			Subject: "Deployment ready for ae-mail",
			Preview: "Your production deployment is live. Preview URL and logs inside.",
			Body:    "Your production deployment is live.\n\nProject: ae-mail\nEnvironment: Production\nURL: https://ae-mail.example.com\n\nYou can view the build logs from the dashboard.",
			Date:    now.Add(-1 * 24 * time.Hour), Unread: false, Starred: true,
		},
		{
			ID: "m6", AccountID: "demo", Folder: "inbox", UID: 6,
			FromName: "豆瓣电影", FromEmail: "movie@douban.com",
			To:      []string{"parrishmary29@gmail.com"},
			Subject: "你标记想看的电影有新的预告片",
			Preview: "《沙丘：第三部》发布了首支预告片，点击查看。",
			Body:    "你标记为「想看」的电影有新的动态：\n\n《沙丘：第三部》发布了首支预告片。\n\n点击查看详情。",
			Date:    now.Add(-2 * 24 * time.Hour), Unread: false,
		},
		{
			ID: "m7", AccountID: "demo", Folder: "inbox", UID: 7,
			FromName: "Notion", FromEmail: "team@makenotion.com",
			To:      []string{"parrishmary29@gmail.com"},
			Subject: "Your weekly digest",
			Preview: "Here's what changed in your workspace this week.",
			Body:    "Here's what changed in your workspace this week:\n\n• 3 pages updated\n• 2 comments resolved\n• 1 new database entry\n\nOpen Notion to see the details.",
			Date:    now.Add(-3 * 24 * time.Hour), Unread: false,
		},
		{
			ID: "m8", AccountID: "demo", Folder: "inbox", UID: 8,
			FromName: "Stripe", FromEmail: "receipts@stripe.com",
			To:      []string{"parrishmary29@gmail.com"},
			Subject: "Your invoice for November",
			Preview: "Payment received. Thank you for your business.",
			Body:    "Payment received.\n\nInvoice: INV-2026-11-0042\nAmount: $19.00\nStatus: Paid\n\nThank you for your business.",
			Attachments: []Attachment{
				demoAttachment("receipt-INV-2026-11-0042.txt", "Stripe receipt\nInvoice: INV-2026-11-0042\nAmount: $19.00\nStatus: paid\n"),
			},
			Date: now.Add(-4 * 24 * time.Hour), Unread: false, HasFiles: true,
		},
		{
			ID: "draft:demo-plan", AccountID: "demo", Folder: "drafts", UID: 9,
			To:      []string{"team@example.com"},
			Subject: "下周的发布计划",
			Preview: "这是保存在本机的草稿，关闭窗口后会自动保存。",
			Body:    "这是保存在本机的草稿。\n\n关闭窗口时会自动保存，发送成功后自动删除。",
			Date:    now.Add(-2 * time.Hour), Unread: false,
		},
	}
}

func demoAttachment(name, content string) Attachment {
	data := []byte(content)
	return Attachment{Filename: name, ContentType: "text/plain; charset=utf-8", Size: len(data), Data: data}
}

// MessageID returns the RFC 5322 identifier without angle brackets, as the
// mail engine expects it for replies.
func (m *Message) MessageID() string {
	if m == nil {
		return ""
	}
	return strings.Trim(m.ID, "<>")
}
