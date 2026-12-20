package mail

import (
	"bytes"
	"fmt"
)

// BuildRawMessage serializes an outgoing message as RFC 5322 bytes. It is the
// same serialization SMTP sends; transports that submit over JMAP use it to
// upload the message as a blob.
func BuildRawMessage(out Outgoing) ([]byte, error) {
	message, err := buildGoMailMessage(out)
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	if _, err := message.WriteTo(&buf); err != nil {
		return nil, fmt.Errorf("mail: serialize message: %w", err)
	}
	return buf.Bytes(), nil
}
