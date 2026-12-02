package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func withTestRemoteClient(t *testing.T, client *http.Client) {
	t.Helper()
	prev := remoteImageClientFactory
	remoteImageClientFactory = func() *http.Client { return client }
	t.Cleanup(func() {
		remoteImageClientFactory = prev
	})
}

func TestAutoLoadImagesByDefault(t *testing.T) {
	t.Setenv("AE_DEMO", "1")
	if !newApp().autoLoadImages {
		t.Fatal("autoLoadImages = false, want true")
	}
}

func TestFetchRemoteImagesReplacesTagWithDataURI(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(logoPNG)
	}))
	defer srv.Close()
	withTestRemoteClient(t, srv.Client())

	html := `<p>before</p><img alt="logo" src="` + srv.URL + `/logo.png" width="40" height="38"><p>after</p>`
	out, any := fetchRemoteImages(context.Background(), html)
	if !any {
		t.Fatal("fetchRemoteImages loaded nothing")
	}
	if strings.Contains(out, srv.URL) {
		t.Fatalf("remote URL kept: %s", out)
	}
	if !strings.Contains(out, "data:image/png;base64,") {
		t.Fatalf("data URI missing: %s", out)
	}
	if !strings.Contains(out, `width="40"`) {
		t.Fatalf("image attributes lost: %s", out)
	}
}

func TestFetchRemoteImagesBlocksSSRFByDefault(t *testing.T) {
	called := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called = true
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(logoPNG)
	}))
	defer srv.Close()

	html := `<img src="` + srv.URL + `/secret.png">`
	out, any := fetchRemoteImages(context.Background(), html)
	if any {
		t.Fatalf("fetchRemoteImages bypassed SSRF protection on %s: %s", srv.URL, out)
	}
	if called {
		t.Fatal("loopback server was contacted despite SSRF protection")
	}
}

func TestFetchRemoteImagesMIMEAllowlist(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/evil.svg":
			w.Header().Set("Content-Type", "image/svg+xml")
			_, _ = w.Write([]byte(`<svg xmlns="http://www.w3.org/2000/svg" onload="alert(1)"/>`))
		case "/page.html":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write([]byte(`<html><script>alert(1)</script></html>`))
		case "/ok.webp":
			w.Header().Set("Content-Type", "image/webp; charset=binary")
			_, _ = w.Write(logoPNG)
		}
	}))
	defer srv.Close()
	withTestRemoteClient(t, srv.Client())

	if _, any := fetchRemoteImages(context.Background(), `<img src="`+srv.URL+`/evil.svg">`); any {
		t.Fatal("image/svg+xml should be rejected")
	}
	if _, any := fetchRemoteImages(context.Background(), `<img src="`+srv.URL+`/page.html">`); any {
		t.Fatal("text/html should be rejected")
	}
	out, any := fetchRemoteImages(context.Background(), `<img src="`+srv.URL+`/ok.webp">`)
	if !any {
		t.Fatal("image/webp should be allowed")
	}
	if !strings.Contains(out, "data:image/webp;base64,") {
		t.Fatalf("expected canonical data:image/webp URI, got %s", out)
	}
}

func TestAutoLoadFetchesRemoteImages(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(logoPNG)
	}))
	defer srv.Close()
	withTestRemoteClient(t, srv.Client())

	t.Setenv("AE_DEMO", "1")
	a := newApp()
	a.messages = []Message{{
		ID: "remote-auto", AccountID: "demo", Folder: "inbox",
		FromName: "GitHub", Subject: "Invitation",
		HTML: `<p>before</p><img src="` + srv.URL + `/logo.png" width="40" height="38"><p>after</p>`,
		Date: time.Now(),
	}}
	a.selected = 0
	_ = ui.NewTester(a.view, 900, 600)
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if a.remoteImages["remote-auto"] {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !a.remoteImages["remote-auto"] {
		t.Fatal("auto-load did not fetch the remote image")
	}
	if !strings.Contains(a.remoteHTML["remote-auto"], "data:image/png;base64,") {
		t.Fatalf("remote HTML = %q", a.remoteHTML["remote-auto"])
	}
}

func TestTrustedSenderAutoLoadAndBanner(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(logoPNG)
	}))
	defer srv.Close()
	withTestRemoteClient(t, srv.Client())

	t.Setenv("AE_DEMO", "1")
	a := newApp()
	a.autoLoadImages = false
	a.messages = []Message{{
		ID: "remote-blocked", AccountID: "demo", Folder: "inbox",
		FromName: "Trusted Org", FromEmail: "News@Example.com", Subject: "Newsletter",
		HTML: `<p>hello</p><img src="` + srv.URL + `/logo.png" width="40" height="38">`,
		Date: time.Now(),
	}}
	a.selected = 0

	tt := ui.NewTester(a.view, 900, 600)
	if a.remoteImages["remote-blocked"] || a.loadingRemote["remote-blocked"] {
		t.Fatal("untrusted sender images should not load when autoLoadImages is false")
	}
	if _, ok := tt.Find("始终信任此发件人"); !ok {
		t.Fatalf("banner missing trust sender button; texts = %q", tt.Texts())
	}
	if _, ok := tt.Find("显示图片"); !ok {
		t.Fatalf("banner missing show images button; texts = %q", tt.Texts())
	}

	// Click "始终信任此发件人" -> adds to trustedSenders and triggers load.
	tt.Click("始终信任此发件人")
	if !a.isTrustedSender("news@example.com") {
		t.Fatal("clicking trust button did not record trusted sender")
	}
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if a.remoteImages["remote-blocked"] {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !a.remoteImages["remote-blocked"] {
		t.Fatal("trusting sender did not trigger remote image load")
	}

	// A new message from the trusted sender auto-loads even when autoLoadImages is false.
	a.messages = []Message{{
		ID: "remote-trusted-next", AccountID: "demo", Folder: "inbox",
		FromName: "Trusted Org", FromEmail: "news@example.com", Subject: "Follow-up",
		HTML: `<p>next</p><img src="` + srv.URL + `/logo.png">`,
		Date: time.Now(),
	}}
	a.selected = 0
	_ = ui.NewTester(a.view, 900, 600)
	deadline = time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if a.remoteImages["remote-trusted-next"] {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !a.remoteImages["remote-trusted-next"] {
		t.Fatal("trusted sender message did not auto-load remote images")
	}
}
