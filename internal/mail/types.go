package mail

import (
	"net/mail"
	"strconv"
	"strings"
	"time"
)

// TLSMode describes how a mail server connection is encrypted.
type TLSMode string

const (
	// TLSSSL uses implicit TLS from the first byte (usually port 993 for
	// IMAP and port 465 for SMTP).
	TLSSSL TLSMode = "ssl"
	// TLSStartTLS uses a plain connection upgraded with STARTTLS.
	TLSStartTLS TLSMode = "starttls"
	// TLSNone uses no encryption. It is only appropriate for local or
	// otherwise trusted networks.
	TLSNone TLSMode = "none"
)

// Server is one endpoint of a mail account.
type Server struct {
	Host string
	Port int
	TLS  TLSMode
}

// Address returns host:port, or just the host when Port is zero. The IMAP and
// SMTP code fills in protocol-specific default ports before dialing.
func (s Server) Address() string {
	if s.Port == 0 {
		return s.Host
	}
	return s.Host + ":" + strconv.Itoa(s.Port)
}

// Account is one configured mailbox.
type Account struct {
	ID       string
	Name     string
	Email    string
	Username string
	Auth     string // "password" or "oauth2"
	Provider string // gmail, outlook, qq, 163, 126, yeah, icloud, yahoo, fastmail, custom
	IMAP     Server
	SMTP     Server
}

// Special-use roles used by Folder.SpecialUse and folder name heuristics.
const (
	SpecialUseInbox     = "inbox"
	SpecialUseSent      = "sent"
	SpecialUseDrafts    = "drafts"
	SpecialUseTrash     = "trash"
	SpecialUseJunk      = "junk"
	SpecialUseArchive   = "archive"
	SpecialUseFlagged   = "flagged"
	SpecialUseAll       = "all"
	SpecialUseImportant = "important"
)

// Folder is one mailbox folder.
type Folder struct {
	Name        string
	Delimiter   string
	SpecialUse  string
	Unread      int
	Total       int
	UIDValidity uint32
	// LastUID is the highest UID that existed when the folder was listed
	// (UIDNEXT minus one). It is zero when the server did not report UIDNEXT.
	LastUID uint32
}

// Address is a mail address with an optional display name.
type Address struct {
	Name  string
	Email string
}

// String formats the address in RFC 5322 form.
func (a Address) String() string {
	if a.Email == "" {
		return a.Name
	}
	if a.Name == "" {
		return a.Email
	}
	formatted := (&mail.Address{Name: a.Name, Address: a.Email}).String()
	// net/mail uses the name as a comment when it cannot be encoded as a
	// quoted string. That is still a valid RFC 5322 representation.
	return formatted
}

// MessageSummary is the metadata needed to show a message in a list.
type MessageSummary struct {
	UID            uint32
	MessageID      string
	InReplyTo      string
	References     []string
	From           Address
	To             []Address
	Cc             []Address
	Subject        string
	Preview        string
	Date           time.Time
	Size           uint32
	Seen           bool
	Flagged        bool
	HasAttachments bool
}

// Attachment is one MIME attachment.
type Attachment struct {
	Part        string
	Filename    string
	ContentType string
	ContentID   string
	Inline      bool
	Size        int
	Data        []byte
}

// Message is a full message body together with its list metadata.
type Message struct {
	MessageSummary
	Text        string
	HTML        string
	RawHeaders  string
	Attachments []Attachment
}

// Outgoing is a message to submit over SMTP. InReplyTo and References hold
// message identifiers without angle brackets.
type Outgoing struct {
	From        Address
	To          []Address
	Cc          []Address
	Bcc         []Address
	Subject     string
	Text        string
	HTML        string
	InReplyTo   []string
	References  []string
	Attachments []Attachment
}

// Discovered is the result of automatic account discovery.
type Discovered struct {
	Account Account
	Source  string
	Note    string
}

// PartialError reports that a message was sent successfully but a best-effort
// follow-up operation, such as appending a copy to the Sent folder, failed.
// Callers should treat err as non-fatal for delivery purposes.
type PartialError struct {
	// Sent reports whether the SMTP delivery itself succeeded.
	Sent bool
	// Op is the operation that failed, for example "append sent copy".
	Op string
	// Err is the underlying failure.
	Err error
}

func (e *PartialError) Error() string {
	if e == nil {
		return "mail: partial failure"
	}
	message := "mail: partial failure"
	if e.Op != "" {
		message = "mail: " + e.Op + " failed"
	}
	if e.Err != nil {
		return message + ": " + e.Err.Error()
	}
	return message
}

func (e *PartialError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Err
}

// normalizeTLS maps empty or unknown TLS modes to a sensible default.
func normalizeTLS(mode TLSMode, port int, imapServer bool) TLSMode {
	switch TLSMode(strings.ToLower(strings.TrimSpace(string(mode)))) {
	case TLSSSL, "tls", "implicit":
		return TLSSSL
	case TLSStartTLS, "start-tls":
		return TLSStartTLS
	case TLSNone, "plain", "insecure":
		return TLSNone
	}
	switch port {
	case 993, 465:
		return TLSSSL
	case 143, 587, 25:
		return TLSStartTLS
	}
	if imapServer {
		return TLSSSL
	}
	return TLSStartTLS
}

// normalizedServer fills in a default port for the given protocol.
func normalizedServer(s Server, imapServer bool) Server {
	s.Host = strings.TrimSpace(s.Host)
	s.TLS = normalizeTLS(s.TLS, s.Port, imapServer)
	if s.Port == 0 {
		if imapServer {
			if s.TLS == TLSSSL {
				s.Port = 993
			} else {
				s.Port = 143
			}
		} else {
			if s.TLS == TLSSSL {
				s.Port = 465
			} else {
				s.Port = 587
			}
		}
	}
	return s
}
