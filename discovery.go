package main

import (
	"context"
	"errors"
	"strings"

	"ae-mail/internal/mail"
)

// discoveredAccount is what auto-discovery returns to the account wizard.
// Source is already the Chinese label the wizard shows; the canonical source
// name stays in internal/mail.
type discoveredAccount struct {
	Account Account
	Source  string
	Note    string
}

// discoverAccount finds IMAP/SMTP settings through internal/mail: provider
// presets first, then Mozilla autoconfig, the Thunderbird ISPDB, Microsoft
// Autodiscover, DNS SRV and finally common host names. This file only adapts
// the engine's account to the UI's and turns its errors into Chinese.
func discoverAccount(ctx context.Context, email string) (*discoveredAccount, error) {
	email = strings.TrimSpace(email)
	if email == "" {
		return nil, errors.New("请输入完整的邮箱地址")
	}

	found, err := mail.Discover(ctx, email)
	if err != nil {
		switch {
		case errors.Is(err, mail.ErrInvalidAccount):
			return nil, errors.New("请输入完整的邮箱地址")
		case errors.Is(err, mail.ErrNoConfiguration):
			return nil, errors.New("没有自动找到服务器设置，请手动填写 IMAP/SMTP 地址")
		case errors.Is(err, context.DeadlineExceeded), errors.Is(err, context.Canceled):
			return nil, errors.New("查找服务器设置超时，请检查网络后重试")
		default:
			return nil, errors.New("查找服务器设置失败，请检查网络后重试，或手动填写服务器地址")
		}
	}

	return &discoveredAccount{
		Account: fromMailAccount(found.Account),
		Source:  sourceLabel(found.Source),
		Note:    found.Note,
	}, nil
}

// sourceLabel is the Chinese name of a discovery source for the wizard.
func sourceLabel(source string) string {
	switch source {
	case "provider preset":
		return "内置服务商预设"
	case "Mozilla autoconfig":
		return "Mozilla 自动配置"
	case "Thunderbird ISPDB":
		return "Thunderbird 配置库"
	case "Microsoft Autodiscover":
		return "Microsoft Autodiscover"
	case "DNS SRV":
		return "DNS SRV 记录"
	case "common host names":
		return "常见服务器地址"
	case "":
		return "自动发现"
	}
	return source
}

// newAccountID and displayNameFromEmail delegate to the engine so an account
// discovered, created or reopened always gets the same ID and default name.
func newAccountID(email string) string {
	return mail.AccountID(email)
}

func displayNameFromEmail(email string) string {
	return mail.DisplayName(email)
}
