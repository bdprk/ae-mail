package qqmail

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestHash33(t *testing.T) {
	cases := map[string]uint32{
		"":   0,
		"A":  65,
		"AB": 2211,
	}
	for input, want := range cases {
		if got := Hash33(input); got != want {
			t.Errorf("Hash33(%q) = %d, want %d", input, got, want)
		}
	}
}

func TestParsePtuiCBCodes(t *testing.T) {
	cases := []struct {
		body  string
		state State
		nick  string
		redir string
	}{
		{`ptuiCB('66','0','','0','','')`, StateWaiting, "", ""},
		{`ptuiCB('67','0','','0','','')`, StateScanned, "", ""},
		{`ptuiCB('65','0','','0','二维码已失效。','')`, StateExpired, "", ""},
		{`ptuiCB('0','0','https://mail.qq.com/cgi-bin/login?sid=abc','0','登录成功！','小酱')`, StateConfirmed, "小酱", "https://mail.qq.com/cgi-bin/login?sid=abc"},
		{`ptuiCB('1','0','','0','参数错误','')`, StateFailed, "", ""},
	}
	for _, c := range cases {
		got := ParsePtuiCB(c.body)
		if got.State != c.state {
			t.Errorf("ParsePtuiCB(%s).State = %v, want %v", c.body, got.State, c.state)
		}
		if got.Nickname != c.nick {
			t.Errorf("ParsePtuiCB(%s).Nickname = %q, want %q", c.body, got.Nickname, c.nick)
		}
		if got.Redirect != c.redir {
			t.Errorf("ParsePtuiCB(%s).Redirect = %q, want %q", c.body, got.Redirect, c.redir)
		}
	}
	if got := ParsePtuiCB("not a login answer"); got.State != StateFailed {
		t.Errorf("garbage body parsed as %v, want StateFailed", got.State)
	}
}

func TestExtractSID(t *testing.T) {
	if got := extractSID("https://mail.qq.com/cgi-bin/frame_html?sid=wxyz9876abcd1234&r=1", nil); got != "wxyz9876abcd1234" {
		t.Errorf("sid from URL = %q", got)
	}
	body := []byte(`<script>var sid = "wxyz9876abcd1234";</script>`)
	if got := extractSID("https://mail.qq.com/cgi-bin/frame_html", body); got != "wxyz9876abcd1234" {
		t.Errorf("sid from script = %q", got)
	}
	if got := extractSID("https://mail.qq.com/", []byte("no session here")); got != "" {
		t.Errorf("sid from empty page = %q, want empty", got)
	}
}

func TestFindAuthCode(t *testing.T) {
	good := []string{
		`{"authcode":"wxyz9876abcd1234"}`,
		`<div>授权码：wxyz9876abcd1234</div>`,
		`<input id="authcode" value="wxyz9876abcd1234">`,
		`{"code":"wxyz9876abcd1234"}`,
	}
	for _, text := range good {
		if got := FindAuthCode(text); got != "wxyz9876abcd1234" {
			t.Errorf("FindAuthCode(%q) = %q", text, got)
		}
	}
	bad := []string{
		`{"code":"1234567890123456"}`,
		`{"msg":"请先绑定手机"}`,
		`授权码：请稍后`,
	}
	for _, text := range bad {
		if got := FindAuthCode(text); got != "" {
			t.Errorf("FindAuthCode(%q) = %q, want empty", text, got)
		}
	}
}

func testPNG(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 4, 4))
	img.Set(0, 0, color.RGBA{R: 0xff, A: 0xff})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode png: %v", err)
	}
	return buf.Bytes()
}

// newMockServer runs the whole QR handshake: image, two waiting polls, one
// scanned poll, a success redirect carrying the SID, and the console answer
// with the authorization code.
func newMockServer(t *testing.T) (*httptest.Server, *int) {
	t.Helper()
	polls := 0
	mux := http.NewServeMux()
	var srvURL string

	mux.HandleFunc("/ptqrshow", func(w http.ResponseWriter, r *http.Request) {
		http.SetCookie(w, &http.Cookie{Name: "qrsig", Value: "abcwxyz9876abcd1234", Path: "/"})
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(testPNG(t))
	})
	mux.HandleFunc("/ptqrlogin", func(w http.ResponseWriter, r *http.Request) {
		if got, want := r.URL.Query().Get("ptqrtoken"), PTQRToken("abcwxyz9876abcd1234"); got != want {
			t.Errorf("ptqrtoken = %q, want %q", got, want)
		}
		polls++
		switch polls {
		case 1, 2:
			_, _ = w.Write([]byte(`ptuiCB('66','0','','0','','')`))
		case 3:
			_, _ = w.Write([]byte(`ptuiCB('67','0','','0','','')`))
		default:
			_, _ = w.Write([]byte(`ptuiCB('0','0','` + srvURL + `/cgi-bin/login?sid=wxyz9876abcd1234','0','登录成功！','小酱')`))
		}
	})
	mux.HandleFunc("/cgi-bin/login", func(w http.ResponseWriter, r *http.Request) {
		http.SetCookie(w, &http.Cookie{Name: "uin", Value: "o0123456789", Path: "/"})
		_, _ = w.Write([]byte(`<script>var sid = "wxyz9876abcd1234";</script>`))
	})
	mux.HandleFunc("/cgi-bin/readtemplate", func(w http.ResponseWriter, r *http.Request) {
		// The rendered settings page links to the console endpoint without
		// revealing the code itself; ProvisionAuthCode follows the link.
		_, _ = w.Write([]byte(`<html><body>账号设置 <a href="/cgi-bin/newauth?sid=x">生成授权码</a></body></html>`))
	})
	mux.HandleFunc("/cgi-bin/newauth", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			_, _ = w.Write([]byte(`<html>请提交</html>`))
			return
		}
		_, _ = w.Write([]byte(`{"authcode":"wxyz9876abcd1234"}`))
	})
	mux.HandleFunc("/cgi-bin/frame_html", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`<script>var sid = "wxyz9876abcd1234";</script>`))
	})

	srv := httptest.NewServer(mux)
	srvURL = srv.URL
	t.Cleanup(srv.Close)
	return srv, &polls
}

func TestQRLoginFlow(t *testing.T) {
	srv, polls := newMockServer(t)
	c := New()
	c.XLoginURL = ""
	c.PTQRShow = srv.URL + "/ptqrshow"
	c.PTQRLogin = srv.URL + "/ptqrlogin"
	c.MailLogin = srv.URL + "/cgi-bin/login?vt=passport"
	c.MailHome = srv.URL + "/cgi-bin/frame_html"
	c.MailSettings = srv.URL + "/cgi-bin/setting_pwd"
	c.SettingsPage = srv.URL + "/cgi-bin/readtemplate"

	ctx := context.Background()
	if _, err := c.FetchQRCode(ctx); err != nil {
		t.Fatalf("FetchQRCode() error = %v", err)
	}

	wantStates := []State{StateWaiting, StateWaiting, StateScanned, StateConfirmed}
	for i, want := range wantStates {
		got, err := c.Poll(ctx)
		if err != nil {
			t.Fatalf("Poll #%d error = %v", i+1, err)
		}
		if got.State != want {
			t.Fatalf("Poll #%d state = %v, want %v", i+1, got.State, want)
		}
		if want == StateConfirmed && got.Nickname != "小酱" {
			t.Errorf("nickname = %q", got.Nickname)
		}
	}
	if *polls != 4 {
		t.Errorf("polls = %d, want 4", *polls)
	}

	session := c.Session()
	if session.SID != "wxyz9876abcd1234" {
		t.Errorf("SID = %q", session.SID)
	}
	if session.Email != "123456789@qq.com" {
		t.Errorf("Email = %q, want 123456789@qq.com", session.Email)
	}
	if session.Nickname != "小酱" {
		t.Errorf("Nickname = %q", session.Nickname)
	}

	code, err := c.ProvisionAuthCode(ctx)
	if err != nil {
		t.Fatalf("ProvisionAuthCode() error = %v", err)
	}
	if code != "wxyz9876abcd1234" {
		t.Errorf("code = %q", code)
	}
}

func TestPollBeforeFetch(t *testing.T) {
	if _, err := New().Poll(context.Background()); !errors.Is(err, ErrNoQRCode) {
		t.Errorf("Poll() error = %v, want ErrNoQRCode", err)
	}
}

func TestProvisionWithoutSession(t *testing.T) {
	if _, err := New().ProvisionAuthCode(context.Background()); !errors.Is(err, ErrNoSession) {
		t.Errorf("ProvisionAuthCode() error = %v, want ErrNoSession", err)
	}
}

func TestProvisionNeedsManual(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/settings", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"msg":"请先在安全中心完成手机验证"}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	c := New()
	c.MailSettings = srv.URL + "/settings"
	c.SettingsPage = srv.URL + "/settings"
	state := Client{sid: "wxyz9876abcd1234"}
	c.mu.Lock()
	c.sid = state.sid
	c.mu.Unlock()

	_, err := c.ProvisionAuthCode(context.Background())
	if !errors.Is(err, ErrNeedsManual) {
		t.Fatalf("error = %v, want ErrNeedsManual", err)
	}
	if !ErrManualHint(err) {
		t.Errorf("ErrManualHint() = false")
	}
}

func TestExpiredCode(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/ptqrshow", func(w http.ResponseWriter, r *http.Request) {
		http.SetCookie(w, &http.Cookie{Name: "qrsig", Value: "sig", Path: "/"})
		_, _ = w.Write(testPNG(t))
	})
	mux.HandleFunc("/ptqrlogin", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`ptuiCB('65','0','','0','二维码已失效。','')`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	c := New()
	c.XLoginURL = ""
	c.PTQRShow = srv.URL + "/ptqrshow"
	c.PTQRLogin = srv.URL + "/ptqrlogin"
	ctx := context.Background()
	if _, err := c.FetchQRCode(ctx); err != nil {
		t.Fatalf("FetchQRCode() error = %v", err)
	}
	if _, err := c.Poll(ctx); !errors.Is(err, ErrExpired) {
		t.Errorf("Poll() error = %v, want ErrExpired", err)
	}
}

// TestPassportExchange covers the new webmail: the legacy redirect carries no
// sid, so the p_uin/p_skey cookies are redeemed at wx.mail.qq.com/login/login
// and the JSON location points at the session.
func TestPassportExchange(t *testing.T) {
	mux := http.NewServeMux()
	var srvURL string
	mux.HandleFunc("/ptqrshow", func(w http.ResponseWriter, r *http.Request) {
		http.SetCookie(w, &http.Cookie{Name: "qrsig", Value: "sig-only", Path: "/"})
		_, _ = w.Write(testPNG(t))
	})
	mux.HandleFunc("/ptqrlogin", func(w http.ResponseWriter, r *http.Request) {
		http.SetCookie(w, &http.Cookie{Name: "uin", Value: "o0123456789", Path: "/"})
		http.SetCookie(w, &http.Cookie{Name: "p_skey", Value: "pskey-value", Path: "/"})
		_, _ = w.Write([]byte(`ptuiCB('0','0','` + srvURL + `/cgi-bin/login','0','登录成功！','小酱')`))
	})
	mux.HandleFunc("/cgi-bin/login", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`<html>no session here</html>`))
	})
	mux.HandleFunc("/login/login", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Get("auth_type") != "3" || q.Get("p_uin") != "123456789" || q.Get("p_skey") != "pskey-value" {
			t.Errorf("passport exchange query = %v", q)
		}
		_, _ = w.Write([]byte(`{"head":{"location":"/home/index?sid=SID0123456789abcdef"},"body":{}}`))
	})
	mux.HandleFunc("/home/index", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`<html xmail_uin="123456789"></html>`))
	})
	mux.HandleFunc("/cgi-bin/frame_html", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`<html>fallback</html>`))
	})

	srv := httptest.NewServer(mux)
	defer srv.Close()
	srvURL = srv.URL

	c := New()
	c.XLoginURL = ""
	c.PTQRShow = srv.URL + "/ptqrshow"
	c.PTQRLogin = srv.URL + "/ptqrlogin"
	c.MailLogin = srv.URL + "/cgi-bin/login"
	c.MailHome = srv.URL + "/cgi-bin/frame_html"
	c.MailLoginAPI = srv.URL + "/login/login"

	ctx := context.Background()
	if _, err := c.FetchQRCode(ctx); err != nil {
		t.Fatalf("FetchQRCode() error = %v", err)
	}
	if _, err := c.Poll(ctx); err != nil {
		t.Fatalf("Poll() error = %v", err)
	}
	if got := c.Session(); got.SID != "SID0123456789abcdef" {
		t.Errorf("SID = %q, want the exchanged session", got.SID)
	}
	if got := c.Session().Email; got != "123456789@qq.com" {
		t.Errorf("Email = %q", got)
	}
}
