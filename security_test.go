package main

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestIsBlockedRemoteIP(t *testing.T) {
	blocked := []string{
		"127.0.0.1",
		"127.255.255.254",
		"::1",
		"10.0.0.1",
		"172.16.0.1",
		"172.31.255.254",
		"192.168.1.1",
		"fc00::1",
		"fd12:3456:789a::1",
		"169.254.169.254",
		"fe80::1",
		"100.64.0.1",
		"100.127.255.254",
		"0.0.0.0",
		"::",
		"224.0.0.1",
		"ff02::1",
		"255.255.255.255",
		"::ffff:127.0.0.1",
		"::ffff:10.0.0.1",
		"::ffff:169.254.169.254",
		"::ffff:100.64.0.1",
		"::127.0.0.1",
		"64:ff9b::127.0.0.1",
		"2002:7f00:1::1",
		"2001:db8::1",
		"192.0.2.1",
	}
	for _, raw := range blocked {
		ip := net.ParseIP(raw)
		if ip == nil {
			t.Fatalf("failed to parse IP %q", raw)
		}
		if !isBlockedRemoteIP(ip) {
			t.Errorf("isBlockedRemoteIP(%q) = false, want true", raw)
		}
	}
	if !isBlockedRemoteIP(nil) {
		t.Error("isBlockedRemoteIP(nil) = false, want true")
	}

	allowed := []string{
		"8.8.8.8",
		"1.1.1.1",
		"93.184.216.34",
		"100.63.255.255",
		"100.128.0.1",
		"172.32.0.1",
		"2001:4860:4860::8888",
	}
	for _, raw := range allowed {
		ip := net.ParseIP(raw)
		if ip == nil {
			t.Fatalf("failed to parse IP %q", raw)
		}
		if isBlockedRemoteIP(ip) {
			t.Errorf("isBlockedRemoteIP(%q) = true, want false", raw)
		}
	}
}

func TestResolveAllowsLocalProxyFakeIPs(t *testing.T) {
	prev := lookupRemoteHosts
	defer func() { lookupRemoteHosts = prev }()

	cases := []struct {
		name    string
		addrs   []net.IPAddr
		want    []string
		wantErr bool
	}{
		{
			name:  "fake-ip proxy answers every name",
			addrs: []net.IPAddr{{IP: net.ParseIP("198.18.0.241")}, {IP: net.ParseIP("198.18.0.242")}},
			want:  []string{"198.18.0.241", "198.18.0.242"},
		},
		{
			name:  "a real answer wins over a fake one",
			addrs: []net.IPAddr{{IP: net.ParseIP("198.18.0.241")}, {IP: net.ParseIP("93.184.216.34")}},
			want:  []string{"93.184.216.34"},
		},
		{
			name:    "a private answer is still blocked",
			addrs:   []net.IPAddr{{IP: net.ParseIP("192.168.1.10")}},
			wantErr: true,
		},
	}
	for _, c := range cases {
		lookupRemoteHosts = func(context.Context, string) ([]net.IPAddr, error) { return c.addrs, nil }
		ips, err := resolveAndValidateRemoteIPs(context.Background(), "images.example.com")
		if c.wantErr {
			if err == nil {
				t.Errorf("%s: no error, got %v", c.name, ips)
			}
			continue
		}
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}
		var got []string
		for _, ip := range ips {
			got = append(got, ip.String())
		}
		if strings.Join(got, ",") != strings.Join(c.want, ",") {
			t.Errorf("%s: resolved %v, want %v", c.name, got, c.want)
		}
	}

	// A literal fake-ip address in the URL stays blocked: only a DNS answer
	// stands for a name.
	lookupRemoteHosts = prev
	if _, err := resolveAndValidateRemoteIPs(context.Background(), "198.18.0.241"); err == nil {
		t.Error("a literal 198.18 address was allowed")
	}
}

func TestSafeRemoteImageClientCheckRedirect(t *testing.T) {
	client := safeRemoteImageClient()
	if client.CheckRedirect == nil {
		t.Fatal("CheckRedirect is nil")
	}

	okReq, _ := http.NewRequest(http.MethodGet, "https://example.com/next.png", nil)
	// Up to 5 redirects (via length 1..5) must be allowed.
	via5 := make([]*http.Request, 5)
	if err := client.CheckRedirect(okReq, via5); err != nil {
		t.Fatalf("5 redirects rejected: %v", err)
	}
	// 6th redirect (via length 6) must be blocked.
	via6 := make([]*http.Request, 6)
	if err := client.CheckRedirect(okReq, via6); err == nil {
		t.Fatal("6th redirect was not blocked")
	}

	for _, bad := range []string{"file:///etc/passwd", "ftp://example.com/a.png", "gopher://127.0.0.1:70/", "javascript:alert(1)"} {
		u, err := url.Parse(bad)
		if err != nil {
			t.Fatal(err)
		}
		req := &http.Request{URL: u}
		if err := client.CheckRedirect(req, []*http.Request{okReq}); err == nil {
			t.Errorf("redirect to scheme %q was not blocked", bad)
		}
	}
}

func TestIsAllowedRemoteImageContentType(t *testing.T) {
	allowed := []struct {
		header string
		want   string
	}{
		{"image/png", "image/png"},
		{"IMAGE/JPEG; charset=utf-8", "image/jpeg"},
		{"image/jpg", "image/jpg"},
		{"image/gif", "image/gif"},
		{"image/webp", "image/webp"},
		{"image/bmp", "image/bmp"},
		{"image/avif", "image/avif"},
	}
	for _, tc := range allowed {
		got, ok := isAllowedRemoteImageContentType(tc.header)
		if !ok || got != tc.want {
			t.Errorf("isAllowedRemoteImageContentType(%q) = (%q, %v), want (%q, true)", tc.header, got, ok, tc.want)
		}
	}

	blocked := []string{
		"",
		"image/svg+xml",
		"image/svg+xml; charset=utf-8",
		"text/html",
		"application/javascript",
		"image/png; invalid",
	}
	for _, header := range blocked {
		if got, ok := isAllowedRemoteImageContentType(header); ok {
			t.Errorf("isAllowedRemoteImageContentType(%q) = (%q, true), want blocked", header, got)
		}
	}
}

func TestPersistenceTrustedSendersAndAtomicWrite(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "accounts.json")

	t.Setenv("AE_DEMO", "1")
	a := newApp()
	a.trustedSenders = map[string]bool{
		" Bob@Example.COM ": true,
		"alice@example.com": true,
		"ignored@example":   false,
		"   ":               true,
	}
	if err := a.saveStateToPath(path); err != nil {
		t.Fatalf("saveStateToPath: %v", err)
	}

	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	var saved savedState
	if err := json.Unmarshal(raw, &saved); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	want := []string{"alice@example.com", "bob@example.com"}
	if !reflect.DeepEqual(saved.TrustedSenders, want) {
		t.Fatalf("saved.TrustedSenders = %v, want %v", saved.TrustedSenders, want)
	}

	// Overwrite atomically and verify no leftover temp files remain.
	a.trustedSenders["carol@example.com"] = true
	if err := a.saveStateToPath(path); err != nil {
		t.Fatalf("second saveStateToPath: %v", err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("ReadDir: %v", err)
	}
	for _, entry := range entries {
		if strings.HasSuffix(entry.Name(), ".tmp") {
			t.Errorf("leftover temp file after atomic write: %s", entry.Name())
		}
	}

	// Load back even with no accounts present.
	b := newApp()
	b.accounts = nil
	b.trustedSenders = map[string]bool{}
	b.loadStateFromPath(path)
	for _, addr := range []string{"alice@example.com", "BOB@example.com", "carol@example.com"} {
		if !b.isTrustedSender(addr) {
			t.Errorf("loaded app does not trust %q", addr)
		}
	}
	if b.isTrustedSender("ignored@example") {
		t.Error("false entry should not be trusted")
	}
}
