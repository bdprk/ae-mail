package mail

import "errors"

var (
	// ErrNoConfiguration is returned when automatic discovery cannot find a
	// usable IMAP and SMTP configuration.
	ErrNoConfiguration = errors.New("mail: no automatic server configuration found")
	// ErrMessageNotFound is returned when a requested UID does not exist in
	// the selected folder.
	ErrMessageNotFound = errors.New("mail: message not found")
	// ErrMessageTooLarge is returned when a message exceeds the configured
	// in-memory download limit.
	ErrMessageTooLarge = errors.New("mail: message exceeds the size limit")
	// ErrNotConnected is returned when an operation is attempted on a closed
	// client.
	ErrNotConnected = errors.New("mail: not connected")
	// ErrInvalidAccount is returned when required account fields are missing.
	ErrInvalidAccount = errors.New("mail: invalid account")
)
