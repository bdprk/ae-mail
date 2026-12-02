// Package mail implements a UI-agnostic mail engine for AE Mail.
//
// It provides Thunderbird-style account discovery, IMAP folder and message
// access with MIME parsing, and SMTP submission with an optional copy in the
// Sent folder. The package has no knowledge of any UI toolkit and is safe to
// use from a native MyGo application.
package mail
