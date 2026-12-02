package mail

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"html"
	"io"
	"mime"
	"mime/quotedprintable"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-message"
	"github.com/emersion/go-message/charset"
	messageMail "github.com/emersion/go-message/mail"
)

const (
	// maxRawMessageSize bounds the amount of memory used for a whole message.
	maxRawMessageSize = 50 << 20
	// maxTextBytes bounds each text body.
	maxTextBytes = 10 << 20
	// maxAttachmentBytes bounds each decoded attachment.
	maxAttachmentBytes = 25 << 20
	// maxTotalAttachmentBytes bounds all attachments in one message.
	maxTotalAttachmentBytes = 50 << 20
	// maxRawHeadersBytes bounds the retained raw header block.
	maxRawHeadersBytes = 64 << 10
	// previewFetchBytes is the partial BODY fetch used for list previews.
	previewFetchBytes = 512
	// previewRuneLimit keeps list previews short.
	previewRuneLimit = 200
)

// bodyPart describes one leaf MIME part discovered from an IMAP BODYSTRUCTURE.
type bodyPart struct {
	Path        []int
	MediaType   string
	Encoding    string
	Charset     string
	Filename    string
	Disposition string
	Size        uint32
}

// collectLeafParts walks a BODYSTRUCTURE in DFS order and returns only leaf
// parts. The order matches the order in which go-message returns MIME parts.
func collectLeafParts(bs imap.BodyStructure) []bodyPart {
	if bs == nil {
		return nil
	}
	var parts []bodyPart
	bs.Walk(func(path []int, part imap.BodyStructure) bool {
		single, ok := part.(*imap.BodyStructureSinglePart)
		if !ok {
			return true
		}
		disposition := ""
		if d := single.Disposition(); d != nil {
			disposition = strings.ToLower(strings.TrimSpace(d.Value))
		}
		charsetName := ""
		if single.Params != nil {
			charsetName = single.Params["charset"]
		}
		parts = append(parts, bodyPart{
			Path:        append([]int(nil), path...),
			MediaType:   single.MediaType(),
			Encoding:    strings.ToLower(strings.TrimSpace(single.Encoding)),
			Charset:     charsetName,
			Filename:    single.Filename(),
			Disposition: disposition,
			Size:        single.Size,
		})
		return true
	})
	return parts
}

// previewPart chooses the part used for a list preview. Text/plain wins over
// text/html; attachments are never used.
func previewPart(bs imap.BodyStructure) (*bodyPart, bool) {
	if bs == nil {
		return nil, false
	}
	if single, ok := bs.(*imap.BodyStructureSinglePart); ok {
		mediaType := single.MediaType()
		if mediaType != "text/plain" && mediaType != "text/html" {
			return nil, false
		}
		charsetName := ""
		if single.Params != nil {
			charsetName = single.Params["charset"]
		}
		return &bodyPart{
			MediaType: mediaType,
			Encoding:  strings.ToLower(strings.TrimSpace(single.Encoding)),
			Charset:   charsetName,
			Size:      single.Size,
		}, true
	}

	var htmlPart *bodyPart
	for _, part := range collectLeafParts(bs) {
		if part.Disposition == "attachment" || part.Filename != "" {
			continue
		}
		switch part.MediaType {
		case "text/plain":
			copy := part
			return &copy, true
		case "text/html":
			if htmlPart == nil {
				copy := part
				htmlPart = &copy
			}
		}
	}
	return htmlPart, htmlPart != nil
}

// bodyStructureHasAttachments reports whether any leaf looks like an
// attachment based on its disposition or filename.
func bodyStructureHasAttachments(bs imap.BodyStructure) bool {
	for _, part := range collectLeafParts(bs) {
		if part.Disposition == "attachment" || part.Filename != "" {
			return true
		}
	}
	return false
}

// decodeTransferEncoding decodes base64 or quoted-printable data. Decoding
// errors are ignored so a truncated preview still yields useful text.
func decodeTransferEncoding(data []byte, encoding string) []byte {
	switch strings.ToLower(strings.TrimSpace(encoding)) {
	case "base64":
		decoded, _ := io.ReadAll(base64.NewDecoder(base64.StdEncoding, bytes.NewReader(data)))
		return decoded
	case "quoted-printable":
		decoded, _ := io.ReadAll(quotedprintable.NewReader(bytes.NewReader(data)))
		return decoded
	default:
		return data
	}
}

var (
	htmlScriptRE = regexp.MustCompile(`(?is)<script[^>]*>.*?</script>|<style[^>]*>.*?</style>`)
	htmlTagRE    = regexp.MustCompile(`(?s)<[^>]*>`)
	spaceRE      = regexp.MustCompile(`\s+`)
)

func htmlToText(fragment string) string {
	text := htmlScriptRE.ReplaceAllString(fragment, " ")
	text = strings.ReplaceAll(text, "<br>", " ")
	text = strings.ReplaceAll(text, "<br/>", " ")
	text = strings.ReplaceAll(text, "<br />", " ")
	text = strings.ReplaceAll(text, "</p>", " ")
	text = htmlTagRE.ReplaceAllString(text, " ")
	text = html.UnescapeString(text)
	return text
}

// cleanPreview normalizes whitespace and truncates to a short single line.
func cleanPreview(text string, isHTML bool) string {
	if isHTML {
		text = htmlToText(text)
	}
	text = strings.ReplaceAll(text, "\r\n", " ")
	text = strings.ReplaceAll(text, "\n", " ")
	text = strings.ReplaceAll(text, "\r", " ")
	text = strings.ReplaceAll(text, "\t", " ")
	text = strings.ReplaceAll(text, "\u00a0", " ")
	text = spaceRE.ReplaceAllString(text, " ")
	text = strings.TrimSpace(text)
	if utf8.RuneCountInString(text) <= previewRuneLimit {
		return text
	}
	runes := []rune(text)
	return strings.TrimSpace(string(runes[:previewRuneLimit])) + "\u2026"
}

// previewText converts a partial raw part body into a preview string.
func previewText(data []byte, part *bodyPart, isHTML bool) string {
	if part == nil {
		return ""
	}
	decoded := decodeTransferEncoding(data, part.Encoding)
	if !strings.EqualFold(part.Charset, "utf-8") && !strings.EqualFold(part.Charset, "us-ascii") && part.Charset != "" {
		if converted, err := charset.Reader(part.Charset, bytes.NewReader(decoded)); err == nil {
			if bounded, readErr := io.ReadAll(io.LimitReader(converted, 64<<10)); readErr == nil {
				decoded = bounded
			}
		}
	}
	return cleanPreview(string(decoded), isHTML)
}

// parseMessage parses a raw RFC 5322 message into a Message. base supplies the
// summary metadata fetched from IMAP; bs is the BODYSTRUCTURE used to map
// attachment part paths.
func parseMessage(raw []byte, base MessageSummary, bs imap.BodyStructure) (*Message, error) {
	reader, err := messageMail.CreateReader(bytes.NewReader(raw))
	if err != nil && !message.IsUnknownCharset(err) {
		return nil, fmt.Errorf("mail: parse message: %w", err)
	}
	if reader == nil {
		return nil, fmt.Errorf("mail: parse message: empty message")
	}
	defer reader.Close()

	msg := &Message{
		MessageSummary: base,
		RawHeaders:     rawHeaderBlock(raw),
	}

	if subject, subjErr := reader.Header.Subject(); subject != "" || subjErr == nil {
		msg.Subject = subject
	}
	if date, dateErr := reader.Header.Date(); dateErr == nil && !date.IsZero() {
		msg.Date = date
	}
	if messageID, idErr := reader.Header.MessageID(); idErr == nil {
		msg.MessageID = messageID
	}
	if inReplyTo, idErr := reader.Header.MsgIDList("In-Reply-To"); idErr == nil && len(inReplyTo) > 0 {
		msg.InReplyTo = inReplyTo[0]
	}
	if references, idErr := reader.Header.MsgIDList("References"); idErr == nil && len(references) > 0 {
		msg.References = references
	}
	if addresses, addrErr := reader.Header.AddressList("From"); addrErr == nil && len(addresses) > 0 {
		msg.From = convertMailAddress(addresses[0])
	}
	if addresses, addrErr := reader.Header.AddressList("To"); addrErr == nil && len(addresses) > 0 {
		msg.To = convertMailAddresses(addresses)
	}
	if addresses, addrErr := reader.Header.AddressList("Cc"); addrErr == nil && len(addresses) > 0 {
		msg.Cc = convertMailAddresses(addresses)
	}

	leafParts := collectLeafParts(bs)
	leafIndex := 0
	totalAttachmentBytes := 0

	for {
		part, partErr := reader.NextPart()
		if partErr == io.EOF {
			break
		}
		if partErr != nil && !message.IsUnknownCharset(partErr) && !message.IsUnknownEncoding(partErr) {
			return nil, fmt.Errorf("mail: read MIME part: %w", partErr)
		}
		if part == nil {
			break
		}

		contentType := "text/plain"
		filename := ""
		contentID := ""
		attachment := false
		inline := false
		switch header := part.Header.(type) {
		case *messageMail.InlineHeader:
			inline = true
			contentID = strings.Trim(strings.TrimSpace(header.Get("Content-ID")), "<>")
			if mediaType, _, err := header.ContentType(); err == nil && mediaType != "" {
				contentType = mediaType
			}
		case *messageMail.AttachmentHeader:
			attachment = true
			contentID = strings.Trim(strings.TrimSpace(header.Get("Content-ID")), "<>")
			inline = contentID != "" || strings.HasPrefix(strings.ToLower(strings.TrimSpace(header.Get("Content-Disposition"))), "inline")
			if name, err := header.Filename(); err == nil {
				filename = strings.TrimSpace(name)
			}
			if mediaType, _, err := header.ContentType(); err == nil && mediaType != "" {
				contentType = mediaType
			}
		default:
			if rawType := part.Header.Get("Content-Type"); rawType != "" {
				if mediaType, _, err := mime.ParseMediaType(rawType); err == nil && mediaType != "" {
					contentType = mediaType
				}
			}
		}
		contentType = strings.ToLower(strings.TrimSpace(contentType))
		if contentType == "" {
			contentType = "application/octet-stream"
		}

		partPath := ""
		if leafIndex < len(leafParts) {
			partPath = pathString(leafParts[leafIndex].Path)
		}
		leafIndex++

		isTextBody := !attachment && (contentType == "text/plain" || contentType == "text/html")
		if isTextBody {
			body := readLimited(part.Body, maxTextBytes)
			switch contentType {
			case "text/plain":
				if msg.Text == "" {
					msg.Text = string(body)
				}
			case "text/html":
				if msg.HTML == "" {
					msg.HTML = string(body)
				}
			}
			continue
		}

		body := readLimited(part.Body, maxAttachmentBytes)
		remaining := maxTotalAttachmentBytes - totalAttachmentBytes
		if remaining < 0 {
			remaining = 0
		}
		if len(body) > remaining {
			body = body[:remaining]
		}
		totalAttachmentBytes += len(body)

		if filename == "" {
			if inline && contentID != "" {
				filename = contentID
			} else {
				filename = fmt.Sprintf("attachment-%d", len(msg.Attachments)+1)
			}
		}
		msg.Attachments = append(msg.Attachments, Attachment{
			Part:        partPath,
			Filename:    filename,
			ContentType: contentType,
			ContentID:   contentID,
			Inline:      inline,
			Size:        len(body),
			Data:        body,
		})
	}

	if len(msg.Attachments) > 0 {
		msg.HasAttachments = true
	}
	return msg, nil
}

func readLimited(reader io.Reader, limit int64) []byte {
	data, _ := io.ReadAll(io.LimitReader(reader, limit+1))
	if int64(len(data)) > limit {
		data = data[:limit]
	}
	return data
}

func rawHeaderBlock(raw []byte) string {
	index := bytes.Index(raw, []byte("\r\n\r\n"))
	if index < 0 {
		index = bytes.Index(raw, []byte("\n\n"))
	}
	var header []byte
	if index >= 0 {
		header = raw[:index]
	} else {
		header = raw
	}
	if len(header) > maxRawHeadersBytes {
		header = header[:maxRawHeadersBytes]
	}
	return string(header)
}

func pathString(path []int) string {
	if len(path) == 0 {
		return ""
	}
	values := make([]string, len(path))
	for i, number := range path {
		values[i] = fmt.Sprintf("%d", number)
	}
	return strings.Join(values, ".")
}

func convertMailAddress(address *messageMail.Address) Address {
	if address == nil {
		return Address{}
	}
	return Address{Name: address.Name, Email: address.Address}
}

func convertMailAddresses(addresses []*messageMail.Address) []Address {
	result := make([]Address, 0, len(addresses))
	for _, address := range addresses {
		if address == nil {
			continue
		}
		result = append(result, convertMailAddress(address))
	}
	return result
}
