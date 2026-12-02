package main

import (
	"context"
	"strings"
	"testing"

	"ae-mail/internal/mail"
)

func TestDiscoverAccountUsesEnginePreset(t *testing.T) {
	found, err := discoverAccount(context.Background(), "Alice@Gmail.com")
	if err != nil {
		t.Fatalf("discoverAccount() error = %v", err)
	}
	if found.Account.IMAP.Host != "imap.gmail.com" || found.Account.SMTP.Host != "smtp.gmail.com" {
		t.Errorf("servers = %s / %s, want Gmail's", found.Account.IMAP.Host, found.Account.SMTP.Host)
	}
	if found.Account.ID != "alice@gmail.com" {
		t.Errorf("ID = %q, want the normalized address", found.Account.ID)
	}
	if found.Source != "内置服务商预设" {
		t.Errorf("Source = %q, want the Chinese label", found.Source)
	}
	if !strings.Contains(found.Note, "应用专用密码") {
		t.Errorf("Note = %q, want the Gmail app-password hint", found.Note)
	}
}

func TestDiscoverAccountRejectsEmptyAddress(t *testing.T) {
	if _, err := discoverAccount(context.Background(), "  "); err == nil {
		t.Fatal("discoverAccount() error = nil, want an error")
	}
}

func TestProvidersExposeChineseNotes(t *testing.T) {
	providers := mail.Providers()
	if len(providers) < 5 {
		t.Fatalf("Providers() returned %d providers", len(providers))
	}
	for _, p := range providers {
		if p.ID == "" || p.Name == "" || p.Note == "" || len(p.Domains) == 0 {
			t.Errorf("provider %+v is incomplete", p)
		}
	}
	qq, ok := mail.ProviderForEmail("someone@qq.com")
	if !ok || qq.ID != "qq" {
		t.Fatalf("ProviderForEmail(qq.com) = %+v, %v", qq, ok)
	}
	if !strings.Contains(qq.Note, "授权码") {
		t.Errorf("QQ note = %q, want the authorization-code hint", qq.Note)
	}
	for _, source := range []string{
		"provider preset", "Mozilla autoconfig", "Thunderbird ISPDB",
		"DNS SRV", "common host names",
	} {
		if label := sourceLabel(source); label == source || label == "" {
			t.Errorf("sourceLabel(%q) = %q, want a Chinese label", source, label)
		}
	}
	// Autodiscover is a Microsoft product name and stays as it is.
	if got := sourceLabel("Microsoft Autodiscover"); got != "Microsoft Autodiscover" {
		t.Errorf("sourceLabel(Microsoft Autodiscover) = %q", got)
	}
}

func TestDiscoveryAndWizardAgreeOnAccountID(t *testing.T) {
	// An account added by the wizard must have the same ID discovery returns,
	// or the same mailbox would be added twice.
	email := "First.Last+tag@example.com"
	if got, want := newAccountID(email), mail.AccountID(email); got != want {
		t.Errorf("newAccountID() = %q, want %q", got, want)
	}
	if got, want := displayNameFromEmail(email), mail.DisplayName(email); got != want {
		t.Errorf("displayNameFromEmail() = %q, want %q", got, want)
	}
}
