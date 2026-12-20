//go:build js

package main

import (
	"context"
	"strings"

	"ae-mail/internal/jmap"
	"ae-mail/internal/mail"
)

// Browser transport: every mailbox operation goes to the JMAP endpoint of the
// page's own origin. Browsers cannot open IMAP/SMTP sockets, and the mail
// server behind mail.bdprk.com speaks JMAP natively.

const webBuild = true

type webPool struct{}

func newMailPool(int) mailPool { return webPool{} }

func (webPool) Do(ctx context.Context, account mail.Account, secret string, fn func(mailSession) error) error {
	client, err := mailConnect(ctx, account, secret)
	if err != nil {
		return err
	}
	defer client.Close()
	return fn(client)
}

func (webPool) CloseAccount(string)  {}
func (webPool) Close()               {}
func (webPool) IdleCount(string) int { return 0 }

func mailConnect(ctx context.Context, account mail.Account, secret string) (mailSession, error) {
	client, err := jmap.Connect(ctx, platformBaseURL(), account.Email, secret)
	if err != nil {
		return nil, err
	}
	return client, nil
}

func mailSend(ctx context.Context, account mail.Account, secret string, out mail.Outgoing) error {
	client, err := jmap.Connect(ctx, platformBaseURL(), account.Email, secret)
	if err != nil {
		return err
	}
	defer client.Close()
	return client.Send(ctx, out)
}

func mailLogin(ctx context.Context, account mail.Account, secret string) (*loginOutcome, error) {
	client, err := jmap.Connect(ctx, platformBaseURL(), account.Email, secret)
	if err != nil {
		return nil, err
	}
	return &loginOutcome{Account: client.Account(), Client: client}, nil
}

// mailDiscover on the web needs no server probing: the page's own origin is
// the mail server, and the JMAP session endpoint answers for any account the
// server hosts.
func mailDiscover(ctx context.Context, email string) (*mail.Discovered, error) {
	email = strings.TrimSpace(email)
	if email == "" || !strings.Contains(email, "@") {
		return nil, mail.ErrInvalidAccount
	}
	account := mail.Account{
		ID:       mail.AccountID(email),
		Name:     mail.DisplayName(email),
		Email:    email,
		Username: email,
		Auth:     "password",
		Provider: "custom",
	}
	return &mail.Discovered{Account: account, Source: "jmap"}, nil
}
