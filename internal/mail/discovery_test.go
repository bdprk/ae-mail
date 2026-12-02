package mail

import (
	"context"
	"errors"
	"testing"
)

func TestDiscoverProviderPreset(t *testing.T) {
	first, err := Discover(context.Background(), "alice@gmail.com")
	if err != nil {
		t.Fatalf("Discover() error = %v", err)
	}
	if first.Source != "provider preset" {
		t.Errorf("Source = %q, want provider preset", first.Source)
	}
	if first.Account.Email != "alice@gmail.com" {
		t.Errorf("Email = %q", first.Account.Email)
	}
	if first.Account.IMAP.Host != "imap.gmail.com" || first.Account.IMAP.Port != 993 || first.Account.IMAP.TLS != TLSSSL {
		t.Errorf("IMAP = %+v", first.Account.IMAP)
	}
	if first.Account.SMTP.Host != "smtp.gmail.com" || first.Account.SMTP.Port != 465 || first.Account.SMTP.TLS != TLSSSL {
		t.Errorf("SMTP = %+v", first.Account.SMTP)
	}

	// A cached preset result must adapt to a different address in the same
	// domain.
	second, err := Discover(context.Background(), "bob@gmail.com")
	if err != nil {
		t.Fatalf("Discover() cached error = %v", err)
	}
	if second.Account.Email != "bob@gmail.com" {
		t.Errorf("cached Email = %q", second.Account.Email)
	}
	if second.Account.Username != "bob@gmail.com" {
		t.Errorf("cached Username = %q", second.Account.Username)
	}
	if second.Account.ID != "bob@gmail.com" {
		t.Errorf("cached ID = %q", second.Account.ID)
	}
}

func TestDiscoverRejectsInvalidEmail(t *testing.T) {
	if _, err := Discover(context.Background(), "not-an-address"); err == nil {
		t.Fatal("Discover() error = nil, want error")
	}
}

func TestParseAutoconfig(t *testing.T) {
	data := []byte(`<?xml version="1.0" encoding="utf-8"?>
<clientConfig version="1.1">
  <emailProvider id="example.com">
    <displayName>Example Mail</displayName>
    <incomingServer type="imap">
      <hostname>imap.example.com</hostname>
      <port>993</port>
      <socketType>SSL</socketType>
      <authentication>password-cleartext</authentication>
      <username>%EMAILADDRESS%</username>
    </incomingServer>
    <outgoingServer type="smtp">
      <hostname>smtp.example.com</hostname>
      <port>587</port>
      <socketType>STARTTLS</socketType>
      <authentication>OAuth2</authentication>
      <username>%EMAILLOCALPART%</username>
    </outgoingServer>
  </emailProvider>
</clientConfig>`)

	account, usernameTemplate, err := parseAutoconfig(data, "alice@example.com")
	if err != nil {
		t.Fatalf("parseAutoconfig() error = %v", err)
	}
	if account.IMAP.Host != "imap.example.com" || account.IMAP.Port != 993 || account.IMAP.TLS != TLSSSL {
		t.Errorf("IMAP = %+v", account.IMAP)
	}
	if account.SMTP.Host != "smtp.example.com" || account.SMTP.Port != 587 || account.SMTP.TLS != TLSStartTLS {
		t.Errorf("SMTP = %+v", account.SMTP)
	}
	if account.Auth != "oauth2" {
		t.Errorf("Auth = %q, want oauth2", account.Auth)
	}
	if account.Username != "alice@example.com" {
		t.Errorf("Username = %q, want alice@example.com", account.Username)
	}
	if usernameTemplate != "%EMAILADDRESS%" {
		t.Errorf("usernameTemplate = %q", usernameTemplate)
	}
	if account.Email != "alice@example.com" {
		t.Errorf("Email = %q", account.Email)
	}
}

func TestParseAutoconfigDefaultsAndPlain(t *testing.T) {
	data := []byte(`<clientConfig>
  <emailProvider>
    <incomingServer type="imap">
      <hostname>%EMAILDOMAIN%</hostname>
      <socketType>plain</socketType>
      <username>%EMAILADDRESS%</username>
    </incomingServer>
    <outgoingServer type="smtp">
      <hostname>mail.%EMAILDOMAIN%</hostname>
      <socketType>plain</socketType>
      <username>%EMAILADDRESS%</username>
    </outgoingServer>
  </emailProvider>
</clientConfig>`)

	account, _, err := parseAutoconfig(data, "user@example.org")
	if err != nil {
		t.Fatalf("parseAutoconfig() error = %v", err)
	}
	if account.IMAP.Host != "example.org" || account.IMAP.Port != 143 || account.IMAP.TLS != TLSNone {
		t.Errorf("IMAP = %+v", account.IMAP)
	}
	if account.SMTP.Host != "mail.example.org" || account.SMTP.Port != 587 || account.SMTP.TLS != TLSNone {
		t.Errorf("SMTP = %+v", account.SMTP)
	}
	if account.Auth != "password" {
		t.Errorf("Auth = %q, want password", account.Auth)
	}
}

func TestParseAutoconfigRejectsMissingServer(t *testing.T) {
	data := []byte(`<clientConfig><emailProvider><incomingServer type="imap"><hostname>imap.example.com</hostname></incomingServer></emailProvider></clientConfig>`)
	if _, _, err := parseAutoconfig(data, "user@example.com"); err == nil {
		t.Fatal("parseAutoconfig() error = nil, want error")
	}
}

func TestParseAutodiscover(t *testing.T) {
	data := []byte(`<?xml version="1.0" encoding="utf-8"?>
<Autodiscover xmlns="http://schemas.microsoft.com/exchange/autodiscover/outlook/responseschema/2006a">
  <Response>
    <Account>
      <AccountType>email</AccountType>
      <Action>settings</Action>
      <Protocol>
        <Type>IMAP</Type>
        <Server>imap.example.com</Server>
        <Port>993</Port>
        <SSL>on</SSL>
        <LoginName>alice@example.com</LoginName>
      </Protocol>
      <Protocol>
        <Type>SMTP</Type>
        <Server>smtp.example.com</Server>
        <Port>587</Port>
        <Encryption>STARTTLS</Encryption>
        <LoginName>alice@example.com</LoginName>
      </Protocol>
    </Account>
  </Response>
</Autodiscover>`)

	account, usernameTemplate, redirect, err := parseAutodiscover(data, "alice@example.com")
	if err != nil {
		t.Fatalf("parseAutodiscover() error = %v", err)
	}
	if redirect != "" {
		t.Errorf("redirect = %q, want empty", redirect)
	}
	if account.IMAP.Host != "imap.example.com" || account.IMAP.Port != 993 || account.IMAP.TLS != TLSSSL {
		t.Errorf("IMAP = %+v", account.IMAP)
	}
	if account.SMTP.Host != "smtp.example.com" || account.SMTP.Port != 587 || account.SMTP.TLS != TLSStartTLS {
		t.Errorf("SMTP = %+v", account.SMTP)
	}
	if usernameTemplate != "%EMAILADDRESS%" {
		t.Errorf("usernameTemplate = %q", usernameTemplate)
	}
}

func TestParseAutodiscoverRedirect(t *testing.T) {
	data := []byte(`<Autodiscover><Response><Account><Action>redirect</Action><RedirectURL>https://autodiscover.example.com/autodiscover/autodiscover.xml</RedirectURL></Account></Response></Autodiscover>`)
	account, _, redirect, err := parseAutodiscover(data, "alice@example.com")
	if err != nil {
		t.Fatalf("parseAutodiscover() error = %v", err)
	}
	if account != nil {
		t.Errorf("account = %+v, want nil", account)
	}
	if redirect == "" {
		t.Error("redirect = empty, want URL")
	}
}

func TestSpecialUseFromName(t *testing.T) {
	tests := []struct {
		name      string
		delimiter string
		want      string
	}{
		{"INBOX", "/", SpecialUseInbox},
		{"[Gmail]/Sent Mail", "/", SpecialUseSent},
		{"Sent Items", "/", SpecialUseSent},
		{"已发送", "/", SpecialUseSent},
		{"Drafts", "/", SpecialUseDrafts},
		{"Deleted Items", "/", SpecialUseTrash},
		{"Junk E-mail", "/", SpecialUseJunk},
		{"Archive", "/", SpecialUseArchive},
		{"Starred", "/", SpecialUseFlagged},
		{"Projects", "/", ""},
	}
	for _, test := range tests {
		if got := specialUseFromName(test.name, test.delimiter); got != test.want {
			t.Errorf("specialUseFromName(%q) = %q, want %q", test.name, got, test.want)
		}
	}
}

func TestParseMessageIDs(t *testing.T) {
	got := parseMessageIDs(`<one@example.com> <two@example.com>`)
	if len(got) != 2 || got[0] != "one@example.com" || got[1] != "two@example.com" {
		t.Errorf("parseMessageIDs() = %v", got)
	}
}

func TestPartialError(t *testing.T) {
	base := errors.New("disk full")
	err := &PartialError{Sent: true, Op: "append sent copy", Err: base}
	if !err.Sent {
		t.Error("Sent = false")
	}
	if !errors.Is(err, base) {
		t.Error("errors.Is() = false")
	}
}
