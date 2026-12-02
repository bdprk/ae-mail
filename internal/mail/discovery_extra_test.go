package mail

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestMXDomains(t *testing.T) {
	cases := map[string][]string{
		"mx1.example.com":               {"example.com"},
		"mx.premium.europe.example.com": {"premium.europe.example.com", "example.com"},
		"aspmx.l.google.com":            {"l.google.com", "google.com"},
		"mail.example.co.uk":            {"example.co.uk"},
		"mxbiz1.qq.com":                 {"qq.com"},
	}
	for host, want := range cases {
		got := mxDomains(host)
		if strings.Join(got, ",") != strings.Join(want, ",") {
			t.Errorf("mxDomains(%q) = %v, want %v", host, got, want)
		}
	}
}

func TestPresetForMXHost(t *testing.T) {
	cases := map[string]string{
		"aspmx.l.google.com":                      "gmail",
		"example-com.mail.protection.outlook.com": "outlook",
		"mxbiz1.qq.com":                           "exmail",
		"mx1.qiye.aliyun.com":                     "aliyun-qiye",
		"mx.vip.163.com":                          "163vip",
		"mx.vip.126.com":                          "126vip",
		"mx.zoho.com":                             "zoho-org",
		"mx.yandex.net":                           "yandex",
		"mx01.mail.ru":                            "mailru",
		"mx.gmx.net":                              "gmx",
		"mailin-01.mx.aol.com":                    "aol",
		"mail.example.com":                        "",
	}
	for host, want := range cases {
		preset := presetForMXHost(host)
		got := ""
		if preset != nil {
			got = preset.ID
		}
		if got != want {
			t.Errorf("presetForMXHost(%q) = %q, want %q", host, got, want)
		}
	}
}

func TestVIPPresetsUseDomainSpecificHost(t *testing.T) {
	cases := map[string]string{
		"vip.163.com": "imap.vip.163.com",
		"vip.126.com": "imap.vip.126.com",
		"zoho.com.cn": "imap.zoho.com.cn",
		"yahoo.co.jp": "imap.mail.yahoo.co.jp",
	}
	for domain, wantHost := range cases {
		preset := presetForDomain(domain)
		if preset == nil {
			t.Fatalf("presetForDomain(%q) = nil", domain)
		}
		if preset.IMAP.Host != wantHost {
			t.Errorf("presetForDomain(%q).IMAP.Host = %q, want %q", domain, preset.IMAP.Host, wantHost)
		}
	}
}

func TestProvidersSkipMXOnlyPresets(t *testing.T) {
	for _, provider := range Providers() {
		if len(provider.Domains) == 0 {
			t.Fatalf("Providers() returned MX-only provider %q", provider.ID)
		}
	}
}

func TestDiscoverRejectsEmptyEmail(t *testing.T) {
	_, err := Discover(context.Background(), "  ")
	if !errors.Is(err, ErrInvalidAccount) {
		t.Fatalf("Discover(empty) error = %v, want ErrInvalidAccount", err)
	}
}
