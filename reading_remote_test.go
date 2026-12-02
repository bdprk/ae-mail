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

func TestAutoLoadFetchesRemoteImages(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(logoPNG)
	}))
	defer srv.Close()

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
