//go:build !js

package main

import (
	"context"

	"ae-mail/internal/mail"
)

// Desktop transport: IMAP for reading and SMTP for sending.

const webBuild = false

type desktopPool struct {
	pool *mail.Pool
}

func newMailPool(max int) mailPool {
	return &desktopPool{pool: mail.NewPool(max)}
}

func (d *desktopPool) Do(ctx context.Context, account mail.Account, secret string, fn func(mailSession) error) error {
	return d.pool.Do(ctx, account, secret, func(client *mail.Client) error {
		return fn(client)
	})
}

func (d *desktopPool) CloseAccount(accountID string) { d.pool.CloseAccount(accountID) }
func (d *desktopPool) Close()                        { d.pool.Close() }
func (d *desktopPool) IdleCount(accountID string) int {
	return d.pool.IdleCount(accountID)
}

func mailConnect(ctx context.Context, account mail.Account, secret string) (mailSession, error) {
	return mail.Connect(ctx, account, secret)
}

func mailSend(ctx context.Context, account mail.Account, secret string, out mail.Outgoing) error {
	return mail.Send(ctx, account, secret, out)
}

func mailLogin(ctx context.Context, account mail.Account, secret string) (*loginOutcome, error) {
	result, err := mail.Login(ctx, account, secret, mail.DefaultLoginOptions())
	if err != nil {
		return nil, err
	}
	return &loginOutcome{Account: result.Account, Client: result.Client}, nil
}

func mailDiscover(ctx context.Context, email string) (*mail.Discovered, error) {
	return mail.Discover(ctx, email)
}
