package main

import (
	"context"

	"ae-mail/internal/mail"
)

// mailSession is the mailbox client surface the UI uses. The desktop build
// implements it with IMAP and SMTP (internal/mail); the browser build with
// JMAP (internal/jmap). Everything above this line is transport-neutral.
type mailSession interface {
	Account() mail.Account
	Close() error
	ListFolders(ctx context.Context) ([]mail.Folder, error)
	SyncFolder(ctx context.Context, folder string, limit int) ([]mail.MessageSummary, error)
	SyncFolderIncremental(ctx context.Context, folder string, state mail.FolderSyncState, limit int) (*mail.IncrementalSyncResult, error)
	SearchFolder(ctx context.Context, folder string, criteria mail.SearchCriteria, limit, offset int) ([]mail.MessageSummary, bool, error)
	FetchMessage(ctx context.Context, folder string, uid uint32, markSeen bool) (*mail.Message, error)
	SetFlag(ctx context.Context, folder string, uid uint32, flag string, value bool) error
	SetFlagBatch(ctx context.Context, folder string, uids []uint32, flag string, value bool) error
	Move(ctx context.Context, folder string, uid uint32, destination string) error
	MoveBatch(ctx context.Context, folder string, uids []uint32, destination string) error
	Delete(ctx context.Context, folder string, uids []uint32) error
	EmptyFolder(ctx context.Context, folder string) error
	Append(ctx context.Context, folder string, rawMessage []byte, flags []string) error
	CreateFolder(ctx context.Context, name string) error
	DeleteFolder(ctx context.Context, name string) error
}

// mailPool borrows a mailbox session for one operation.
type mailPool interface {
	Do(ctx context.Context, account mail.Account, secret string, fn func(mailSession) error) error
	CloseAccount(accountID string)
	Close()
	IdleCount(accountID string) int
}

// loginOutcome is what a successful sign-in returns: the resolved account and
// a ready client to read its first folders and messages.
type loginOutcome struct {
	Account mail.Account
	Client  mailSession
}

// The build-tagged transport files provide:
//
//	func newMailPool(max int) mailPool
//	func mailConnect(ctx context.Context, account mail.Account, secret string) (mailSession, error)
//	func mailSend(ctx context.Context, account mail.Account, secret string, out mail.Outgoing) error
//	func mailLogin(ctx context.Context, account mail.Account, secret string) (*loginOutcome, error)
//	func mailDiscover(ctx context.Context, email string) (*mail.Discovered, error)
