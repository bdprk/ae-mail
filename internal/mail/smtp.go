package mail

import (
	"bytes"
	"context"
	"fmt"
	netmail "net/mail"
	"strings"
	"time"

	gomail "github.com/wneessen/go-mail"
)

const smtpTimeout = 30 * time.Second

// Send submits a message over SMTP. Port 465 uses implicit TLS, while other
// ports use STARTTLS unless the account explicitly selects TLSNone. Bcc
// recipients are included in the SMTP envelope but never in the message
// header. If the message is delivered but the best-effort Sent copy fails, a
// *PartialError with Sent set to true is returned.
func Send(ctx context.Context, account Account, secret string, out Outgoing) error {
	if strings.TrimSpace(account.SMTP.Host) == "" {
		return fmt.Errorf("%w: SMTP host is empty", ErrInvalidAccount)
	}
	account.SMTP = normalizedServer(account.SMTP, false)
	if strings.TrimSpace(account.Username) == "" {
		account.Username = account.Email
	}
	if strings.TrimSpace(account.Auth) == "" {
		account.Auth = "password"
	}
	if strings.TrimSpace(out.From.Email) == "" {
		out.From.Email = account.Email
		if strings.TrimSpace(out.From.Name) == "" {
			out.From.Name = account.Name
		}
	}
	if strings.TrimSpace(out.From.Email) == "" {
		return fmt.Errorf("%w: sender address is empty", ErrInvalidAccount)
	}
	if strings.TrimSpace(account.Username) == "" {
		account.Username = strings.TrimSpace(out.From.Email)
	}
	if len(out.To)+len(out.Cc)+len(out.Bcc) == 0 {
		return fmt.Errorf("%w: no recipients", ErrInvalidAccount)
	}
	if ctx == nil {
		ctx = context.Background()
	}

	message, err := buildGoMailMessage(out)
	if err != nil {
		return err
	}

	// Serialize the message once for the optional Sent copy. go-mail does not
	// write a Bcc header, so this copy is safe to store on the server.
	var sentCopy bytes.Buffer
	copyAvailable := false
	if _, writeErr := message.WriteTo(&sentCopy); writeErr == nil {
		copyAvailable = true
	}

	client, err := newSMTPClient(account, secret)
	if err != nil {
		return err
	}
	if err := client.DialAndSendWithContext(ctx, message); err != nil {
		return fmt.Errorf("mail: send message via %s: %w", account.SMTP.Host, err)
	}

	if copyAvailable && strings.TrimSpace(account.IMAP.Host) != "" {
		if appendErr := appendSentCopy(ctx, account, secret, sentCopy.Bytes()); appendErr != nil {
			return &PartialError{Sent: true, Op: "append sent copy", Err: appendErr}
		}
	}
	return nil
}

func newSMTPClient(account Account, secret string) (*gomail.Client, error) {
	options := []gomail.Option{
		gomail.WithPort(account.SMTP.Port),
		gomail.WithTimeout(smtpTimeout),
	}
	switch account.SMTP.TLS {
	case TLSSSL:
		options = append(options, gomail.WithSSL(), gomail.WithTLSConfig(tlsConfigForHost(account.SMTP.Host)))
	case TLSStartTLS:
		options = append(options, gomail.WithTLSPolicy(gomail.TLSMandatory), gomail.WithTLSConfig(tlsConfigForHost(account.SMTP.Host)))
	default:
		options = append(options, gomail.WithTLSPolicy(gomail.NoTLS))
	}

	if strings.TrimSpace(secret) != "" {
		switch strings.ToLower(strings.TrimSpace(account.Auth)) {
		case "oauth2":
			options = append(options,
				gomail.WithSMTPAuth(gomail.SMTPAuthXOAUTH2),
				gomail.WithUsername(account.Username),
				gomail.WithPassword(secret),
			)
		default:
			if account.SMTP.TLS == TLSNone {
				options = append(options,
					gomail.WithOpportunisticSMTPAuth(gomail.SMTPAuthPlainNoEnc, gomail.SMTPAuthLoginNoEnc),
					gomail.WithUsername(account.Username),
					gomail.WithPassword(secret),
				)
			} else {
				options = append(options,
					gomail.WithSMTPAuth(gomail.SMTPAuthAutoDiscover),
					gomail.WithUsername(account.Username),
					gomail.WithPassword(secret),
				)
			}
		}
	}

	return gomail.NewClient(account.SMTP.Host, options...)
}

var headerInjectionReplacer = strings.NewReplacer("\r", "", "\n", "", "\x00", "")

func sanitizeHeaderValue(value string) string {
	return headerInjectionReplacer.Replace(value)
}

func buildGoMailMessage(out Outgoing) (*gomail.Msg, error) {
	message := gomail.NewMsg()
	message.FromMailAddress(&netmail.Address{
		Name:    sanitizeHeaderValue(out.From.Name),
		Address: sanitizeHeaderValue(out.From.Email),
	})
	if len(out.To) > 0 {
		message.ToMailAddress(convertToNetMail(out.To)...)
	}
	if len(out.Cc) > 0 {
		message.CcMailAddress(convertToNetMail(out.Cc)...)
	}
	if len(out.Bcc) > 0 {
		message.BccMailAddress(convertToNetMail(out.Bcc)...)
	}
	message.Subject(sanitizeHeaderValue(out.Subject))

	switch {
	case strings.TrimSpace(out.HTML) != "" && strings.TrimSpace(out.Text) != "":
		message.SetBodyString(gomail.TypeTextPlain, out.Text)
		message.AddAlternativeString(gomail.TypeTextHTML, out.HTML)
	case strings.TrimSpace(out.HTML) != "":
		message.SetBodyString(gomail.TypeTextHTML, out.HTML)
	default:
		message.SetBodyString(gomail.TypeTextPlain, out.Text)
	}

	for index := range out.Attachments {
		attachment := out.Attachments[index]
		filename := strings.TrimSpace(sanitizeHeaderValue(attachment.Filename))
		if filename == "" {
			filename = fmt.Sprintf("attachment-%d", index+1)
		}
		fileOptions := []gomail.FileOption{gomail.WithFileName(filename)}
		if ct := strings.TrimSpace(sanitizeHeaderValue(attachment.ContentType)); ct != "" {
			fileOptions = append(fileOptions, gomail.WithFileContentType(gomail.ContentType(ct)))
		}
		if err := message.AttachReader(filename, bytes.NewReader(attachment.Data), fileOptions...); err != nil {
			return nil, fmt.Errorf("mail: attach %q: %w", filename, err)
		}
	}

	message.SetMessageID()
	message.SetDateWithValue(time.Now())
	message.SetUserAgent("AE Mail/1.0")

	if header := formatMessageIDs(out.InReplyTo); header != "" {
		message.SetGenHeader(gomail.HeaderInReplyTo, header)
	}
	references := out.References
	if len(references) == 0 {
		references = out.InReplyTo
	}
	if header := formatMessageIDs(references); header != "" {
		message.SetGenHeader(gomail.HeaderReferences, header)
	}
	return message, nil
}

func convertToNetMail(addresses []Address) []*netmail.Address {
	result := make([]*netmail.Address, 0, len(addresses))
	for _, address := range addresses {
		email := strings.TrimSpace(sanitizeHeaderValue(address.Email))
		if email == "" {
			continue
		}
		result = append(result, &netmail.Address{
			Name:    sanitizeHeaderValue(address.Name),
			Address: email,
		})
	}
	return result
}

func formatMessageIDs(ids []string) string {
	cleaned := make([]string, 0, len(ids))
	for _, id := range ids {
		id = strings.TrimSpace(strings.Trim(sanitizeHeaderValue(id), "<>"))
		if id != "" {
			cleaned = append(cleaned, id)
		}
	}
	if len(cleaned) == 0 {
		return ""
	}
	return "<" + strings.Join(cleaned, "> <") + ">"
}

// appendSentCopy connects to IMAP and appends the serialized message to the
// Sent folder. It is deliberately best-effort: a missing Sent folder is not an
// error, while a connection or append failure is reported to the caller.
func appendSentCopy(ctx context.Context, account Account, secret string, rawMessage []byte) error {
	client, err := Connect(ctx, account, secret)
	if err != nil {
		return err
	}
	defer client.Close()

	folders, err := client.ListFolders(ctx)
	if err != nil {
		return err
	}
	sentFolder := findSentFolder(folders)
	if sentFolder == "" {
		return nil
	}
	return client.Append(ctx, sentFolder, rawMessage, []string{"\\Seen"})
}

func findSentFolder(folders []Folder) string {
	for _, folder := range folders {
		if folder.SpecialUse == SpecialUseSent {
			return folder.Name
		}
	}
	for _, folder := range folders {
		if specialUseFromName(folder.Name, folder.Delimiter) == SpecialUseSent {
			return folder.Name
		}
	}
	return ""
}
