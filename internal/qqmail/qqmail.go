// Package qqmail implements QQ Mail's web sign-in and the console calls that
// turn that sign-in into IMAP/SMTP credentials.
//
// The point is to spare the user the usual treasure hunt: QQ Mail refuses the
// normal account password over IMAP; it wants a 16-character "授权码" that is
// only created inside the web console after the POP3/IMAP/SMTP service is
// switched on. Here the sign-in is a QR code (the same one mail.qq.com shows),
// and once Tencent confirms the scan the session cookies are used to switch
// the service on and read or create the authorization code. The caller then
// feeds that code to the ordinary IMAP engine, so nothing else in the client
// changes.
//
// The QR endpoints (ptlogin2.qq.com) are stable and documented by years of use
// in third-party clients. The console calls under mail.qq.com/cgi-bin are the
// same ones the web UI makes; their parameter names differ between console
// builds, so ProvisionAuthCode walks a small list of attempts and only accepts
// a response that actually contains a 16-character code. When every attempt
// comes back without a code the error is ErrNeedsManual and the UI falls back
// to the paste-it-yourself path.
package qqmail

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Client is one QQ Mail web sign-in attempt: it owns the cookie jar, the QR
// code signature and, after a successful scan, the mail.qq.com session id.
type Client struct {
	HTTP *http.Client
	UA   string

	// Endpoints. New sets the public Tencent hosts; tests point them at an
	// httptest server.
	PTQRShow  string
	PTQRLogin string
	// XLoginURL is the login frame that hands out pt_login_sig. Browsers
	// visit it before the QR image; the cookie is optional but harmless.
	XLoginURL    string
	MailLogin    string
	MailHome     string
	MailSettings string
	// MailLoginAPI trades the passport cookies (p_uin/p_skey) for an XMail
	// session. The new webmail (wx.mail.qq.com) signs in that way, so after a
	// QR confirmation the client can land a session even when the legacy
	// /cgi-bin/login redirect no longer carries a sid.
	MailLoginAPI string
	// SettingsPage is the rendered account-settings page. It is read first
	// because the real page links to the console endpoints the current build
	// expects, which lets the client follow console changes instead of
	// hard-coding yet another parameter name.
	SettingsPage string

	mu       sync.Mutex
	qrsig    string
	sid      string
	uin      string
	nickname string
	email    string
	cookies  []*http.Cookie
}

// Default values for the QQ Mail web console.
const (
	// webAppID identifies mail.qq.com to ptlogin2.
	webAppID = "522005705"

	defaultPTQRShow     = "https://ssl.ptlogin2.qq.com/ptqrshow"
	defaultPTQRLogin    = "https://ssl.ptlogin2.qq.com/ptqrlogin"
	defaultXLogin       = "https://xui.ptlogin2.qq.com/cgi-bin/xlogin"
	defaultMailLogin    = "https://mail.qq.com/cgi-bin/login?vt=passport&vm=wpt&ft=login&target=main&email=&sess_type=web"
	defaultMailHome     = "https://mail.qq.com/cgi-bin/frame_html"
	defaultMailLoginAPI = "https://wx.mail.qq.com/login/login"
	defaultSettings     = "https://mail.qq.com/cgi-bin/setting_pwd"
	defaultSettingsPage = "https://mail.qq.com/cgi-bin/readtemplate?t=setting_pwd"

	// DefaultUA is the desktop Chrome string the QQ Mail console expects.
	DefaultUA = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"
)

var (
	// ErrNoQRCode is returned when Poll runs before FetchQRCode.
	ErrNoQRCode = errors.New("qqmail: 还没有获取二维码")
	// ErrExpired is returned when Tencent invalidated the QR code; the caller
	// should fetch a new one.
	ErrExpired = errors.New("qqmail: 二维码已失效")
	// ErrNoSession is returned when a session-bound call runs before the scan
	// was confirmed.
	ErrNoSession = errors.New("qqmail: 尚未扫码登录")
	// ErrNeedsManual means the console never returned an authorization code.
	// The caller shows the manual path instead.
	ErrNeedsManual = errors.New("qqmail: 网页控制台没有返回授权码，请手动生成后粘贴")
)

// Session is what a confirmed scan yields.
type Session struct {
	SID      string
	UIN      string
	Email    string
	Nickname string
	Cookies  []*http.Cookie
}

// New returns a Client with its own cookie jar and the default endpoints.
func New() *Client {
	jar, _ := cookiejar.New(nil)
	return &Client{
		HTTP:         &http.Client{Jar: jar, Timeout: 25 * time.Second},
		UA:           DefaultUA,
		PTQRShow:     defaultPTQRShow,
		PTQRLogin:    defaultPTQRLogin,
		XLoginURL:    defaultXLogin,
		MailLogin:    defaultMailLogin,
		MailHome:     defaultMailHome,
		MailLoginAPI: defaultMailLoginAPI,
		MailSettings: defaultSettings,
		SettingsPage: defaultSettingsPage,
	}
}

// Hash33 is the checksum Tencent uses to turn the qrsig cookie into the
// ptqrtoken poll parameter:
//
//	e = 0; for each byte c: e = e + (e << 5) + c; token = e & 0x7fffffff
//
// It is not a hash in the cryptographic sense; it only has to match.
func Hash33(s string) uint32 {
	var e uint32
	for i := 0; i < len(s); i++ {
		e += (e << 5) + uint32(s[i])
	}
	return e & 0x7fffffff
}

// PTQRToken formats Hash33(qrsig) the way the poll query expects it.
func PTQRToken(qrsig string) string {
	return strconv.FormatUint(uint64(Hash33(qrsig)), 10)
}

// FetchQRCode asks ptlogin2 for a fresh QR image and remembers its signature.
// The returned bytes are a PNG the UI can show directly; the code stays valid
// for roughly two minutes.
func (c *Client) FetchQRCode(ctx context.Context) ([]byte, error) {
	c.warmUp(ctx)
	query := url.Values{
		"appid":      {webAppID},
		"e":          {"2"},
		"l":          {"M"},
		"s":          {"3"},
		"d":          {"72"},
		"v":          {"4"},
		"t":          {strconv.FormatInt(time.Now().UnixMilli(), 10)},
		"daid":       {"164"},
		"pt_3rd_aid": {"0"},
		"u1":         {c.MailLogin},
	}
	body, _, err := c.get(ctx, c.PTQRShow+"?"+query.Encode(), "")
	if err != nil {
		return nil, err
	}
	if !isPNG(body) {
		return nil, fmt.Errorf("qqmail: 二维码接口返回的不是图片（%d 字节）", len(body))
	}
	sig := c.cookie("qrsig")
	if sig == "" {
		return nil, errors.New("qqmail: 二维码响应没有带回 qrsig")
	}
	c.mu.Lock()
	c.qrsig = sig
	c.sid = ""
	c.mu.Unlock()
	return body, nil
}

// State is the meaning of one poll response.
type State int

const (
	// StateWaiting means the QR code is displayed but not scanned yet (66).
	StateWaiting State = iota
	// StateScanned means the phone scanned it and waits for confirmation (67).
	StateScanned
	// StateExpired means Tencent invalidated the code (65).
	StateExpired
	// StateConfirmed means the login succeeded (0).
	StateConfirmed
	// StateFailed is any other answer, for example a rejected parameter.
	StateFailed
)

// PollResult is one poll outcome.
type PollResult struct {
	State    State
	Message  string
	Nickname string
	Code     string
	Redirect string
}

// warmUp visits the login frame so the jar holds pt_login_sig and uikey, the
// cookies a browser would have before showing the QR code.
func (c *Client) warmUp(ctx context.Context) {
	if c.XLoginURL == "" {
		return
	}
	query := url.Values{
		"appid":  {webAppID},
		"daid":   {"164"},
		"target": {"self"},
		"s_url":  {c.MailHome},
	}
	_, _, _ = c.get(ctx, c.XLoginURL+"?"+query.Encode(), "https://mail.qq.com/")
}

// Poll asks Tencent whether the QR code was scanned. Call it about every two
// seconds. On StateConfirmed the session cookies are collected and the
// redirect is followed to obtain the SID, so Session is ready to use.
func (c *Client) Poll(ctx context.Context) (PollResult, error) {
	c.mu.Lock()
	sig := c.qrsig
	c.mu.Unlock()
	if sig == "" {
		return PollResult{}, ErrNoQRCode
	}

	loginSig := c.cookie("pt_login_sig")
	query := url.Values{
		"u1":         {c.MailLogin},
		"ptqrtoken":  {PTQRToken(sig)},
		"ptredirect": {"0"},
		"h":          {"1"},
		"t":          {"1"},
		"g":          {"1"},
		"from_ui":    {"1"},
		"ptlang":     {"2052"},
		"action":     {fmt.Sprintf("0-0-%d", time.Now().UnixMilli())},
		"js_ver":     {"10233"},
		"js_type":    {"1"},
		"login_sig":  {loginSig},
		"pt_uistyle": {"40"},
		"aid":        {webAppID},
		"daid":       {"164"},
		"pt_3rd_aid": {"0"},
		"has_onekey": {"1"},
	}
	body, _, err := c.get(ctx, c.PTQRLogin+"?"+query.Encode(), "")
	if err != nil {
		return PollResult{}, err
	}

	result := ParsePtuiCB(string(body))
	switch result.State {
	case StateConfirmed:
		if err := c.complete(ctx, result.Redirect, result.Nickname); err != nil {
			return result, err
		}
	case StateExpired:
		return result, ErrExpired
	}
	return result, nil
}

// complete follows the post-login redirect so the mail.qq.com cookies and the
// SID land in the jar, then falls back to the frame page if the redirect did
// not carry a SID.
func (c *Client) complete(ctx context.Context, redirect, nickname string) error {
	if redirect == "" {
		return errors.New("qqmail: 登录成功但腾讯没有返回跳转地址")
	}
	body, final, err := c.get(ctx, redirect, c.MailLogin)
	if err != nil {
		return err
	}
	sid := extractSID(final, body)
	if sid == "" {
		sid = c.exchangePassport(ctx)
	}
	if sid == "" {
		// frame_html is the landing page of the web UI and always states the
		// session id in its bootstrap script.
		body, final, err = c.get(ctx, c.MailHome+"?r="+strconv.FormatInt(time.Now().UnixMilli(), 10), redirect)
		if err == nil {
			sid = extractSID(final, body)
		}
	}
	if sid == "" {
		return errors.New("qqmail: 登录成功但没有拿到会话 sid")
	}
	c.mu.Lock()
	c.sid = sid
	c.nickname = nickname
	if uin := c.cookie("uin"); uin != "" {
		c.uin = uin
	} else if uin := c.cookie("pt2gguin"); uin != "" {
		c.uin = uin
	}
	// The passport cookies encode the account as o<number> or 0<number>.
	c.uin = strings.TrimPrefix(strings.TrimPrefix(c.uin, "o"), "0")
	if c.uin != "" {
		c.email = c.uin + "@qq.com"
	} else {
		c.email = ""
	}
	c.cookies = c.jarCookies(c.mailOrigin())
	c.mu.Unlock()
	return nil
}

// exchangePassport redeems the passport cookies for an XMail SID. The new
// webmail logs in with auth_type=3 (QQ), p_uin and p_skey, and answers with
// {"head":{"location":"...sid=..."}}.
func (c *Client) exchangePassport(ctx context.Context) string {
	if c.MailLoginAPI == "" {
		return ""
	}
	uin := strings.TrimPrefix(strings.TrimPrefix(c.cookie("uin"), "o"), "0")
	pskey := c.cookie("p_skey")
	if pskey == "" {
		pskey = c.cookie("skey")
	}
	if uin == "" || pskey == "" {
		return ""
	}
	query := url.Values{
		"auth_type": {"3"},
		"p_uin":     {uin},
		"p_skey":    {pskey},
		"r":         {strconv.FormatInt(time.Now().UnixMilli(), 10)},
		"t":         {"1"},
	}
	body, final, err := c.get(ctx, c.MailLoginAPI+"?"+query.Encode(), "https://wx.mail.qq.com/")
	if err != nil && len(body) == 0 {
		return ""
	}
	if uin != "" {
		c.mu.Lock()
		c.uin = uin
		c.mu.Unlock()
	}
	if sid := extractSID(final, body); sid != "" {
		return sid
	}
	// The SPA reads head.location from the JSON answer and follows it.
	var answer struct {
		Head struct {
			Location string `json:"location"`
		} `json:"head"`
	}
	if json.Unmarshal(body, &answer) == nil && answer.Head.Location != "" {
		location := answer.Head.Location
		if base, err := url.Parse(c.MailLoginAPI); err == nil {
			if rel, err := url.Parse(location); err == nil {
				location = base.ResolveReference(rel).String()
			}
		}
		body, final, err = c.get(ctx, location, c.MailLoginAPI)
		if err == nil {
			if sid := extractSID(final, body); sid != "" {
				return sid
			}
		}
	}
	return ""
}

// Session returns the confirmed session. SID is empty until the scan has been
// confirmed.
func (c *Client) Session() Session {
	c.mu.Lock()
	defer c.mu.Unlock()
	return Session{
		SID:      c.sid,
		UIN:      c.uin,
		Email:    c.email,
		Nickname: c.nickname,
		Cookies:  append([]*http.Cookie(nil), c.cookies...),
	}
}

// CookieHeader renders the mail.qq.com cookies as a request header value.
func (c *Client) CookieHeader() string {
	cookies := c.jarCookies(c.mailOrigin())
	parts := make([]string, 0, len(cookies))
	for _, cookie := range cookies {
		parts = append(parts, cookie.Name+"="+cookie.Value)
	}
	return strings.Join(parts, "; ")
}

// mailOrigin returns the scheme and host of the mail console, which is also
// the origin its cookies are stored under.
func (c *Client) mailOrigin() string {
	u, err := url.Parse(c.MailSettings)
	if err != nil {
		return "https://mail.qq.com/"
	}
	return u.Scheme + "://" + u.Host + "/"
}

// originURLs lists every origin whose cookie jar has to be consulted, in both
// schemes so a plain-HTTP test server works the same as the real HTTPS hosts.
func (c *Client) originURLs() []string {
	bases := []string{c.PTQRShow, c.PTQRLogin, c.MailLogin, c.MailSettings, c.MailHome}
	seen := make(map[string]bool, len(bases))
	out := make([]string, 0, len(bases))
	for _, base := range bases {
		u, err := url.Parse(base)
		if err != nil || u.Host == "" {
			continue
		}
		for _, scheme := range []string{"https", "http"} {
			origin := scheme + "://" + u.Host + "/"
			if !seen[origin] {
				seen[origin] = true
				out = append(out, origin)
			}
		}
	}
	return out
}

// jarCookies returns the cookies the jar holds for one origin.
func (c *Client) jarCookies(rawURL string) []*http.Cookie {
	u, err := url.Parse(rawURL)
	if err != nil || c.HTTP.Jar == nil {
		return nil
	}
	return c.HTTP.Jar.Cookies(u)
}

// cookie returns the value of one cookie for the QQ login hosts.
func (c *Client) cookie(name string) string {
	for _, raw := range c.originURLs() {
		for _, cookie := range c.jarCookies(raw) {
			if cookie.Name == name && cookie.Value != "" {
				return cookie.Value
			}
		}
	}
	return ""
}

// get performs a GET with the console headers and returns the body and the
// final URL after redirects.
func (c *Client) get(ctx context.Context, rawURL, referer string) ([]byte, string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, "", fmt.Errorf("qqmail: 构造请求失败: %w", err)
	}
	c.headers(req, referer)
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, "", fmt.Errorf("qqmail: 请求失败: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, "", fmt.Errorf("qqmail: 读取响应失败: %w", err)
	}
	if resp.StatusCode >= 400 {
		if resp.StatusCode == http.StatusForbidden {
			return body, resp.Request.URL.String(), errors.New("腾讯拒绝了这次请求（HTTP 403），常见原因是当前网络或代理被风控拦截；关掉代理或换个网络后点「刷新二维码」再试")
		}
		if resp.StatusCode == http.StatusTooManyRequests {
			return body, resp.Request.URL.String(), errors.New("请求太频繁（HTTP 429），请等一分钟再刷新二维码")
		}
		return body, resp.Request.URL.String(), fmt.Errorf("qqmail: 服务器返回 %d", resp.StatusCode)
	}
	return body, resp.Request.URL.String(), nil
}

// post sends a form-encoded console call.
func (c *Client) post(ctx context.Context, rawURL string, form url.Values, referer string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, rawURL, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, fmt.Errorf("qqmail: 构造请求失败: %w", err)
	}
	c.headers(req, referer)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded; charset=UTF-8")
	req.Header.Set("Origin", "https://mail.qq.com")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, fmt.Errorf("qqmail: 请求失败: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, fmt.Errorf("qqmail: 读取响应失败: %w", err)
	}
	if resp.StatusCode >= 400 {
		if resp.StatusCode == http.StatusForbidden {
			return body, errors.New("腾讯拒绝了这次请求（HTTP 403），常见原因是当前网络或代理被风控拦截")
		}
		return body, fmt.Errorf("qqmail: 服务器返回 %d", resp.StatusCode)
	}
	return body, nil
}

func (c *Client) headers(req *http.Request, referer string) {
	ua := c.UA
	if ua == "" {
		ua = DefaultUA
	}
	req.Header.Set("User-Agent", ua)
	req.Header.Set("Accept", "text/html,application/json,image/png,*/*;q=0.8")
	req.Header.Set("Accept-Language", "zh-CN,zh;q=0.9,en;q=0.8")
	if referer != "" {
		req.Header.Set("Referer", referer)
	}
}

func isPNG(b []byte) bool {
	return len(b) > 8 && b[0] == 0x89 && b[1] == 'P' && b[2] == 'N' && b[3] == 'G'
}

// ptuiCBPattern matches the JSONP-ish answer of ptlogin2:
//
//	ptuiCB('65','0','','0','二维码已失效。','')
var ptuiCBPattern = regexp.MustCompile(`ptuiCB\('([^']*)','([^']*)','([^']*)','([^']*)','([^']*)'(?:,'([^']*)')?\)`)

// ParsePtuiCB converts one poll answer into a PollResult.
func ParsePtuiCB(body string) PollResult {
	m := ptuiCBPattern.FindStringSubmatch(strings.TrimSpace(body))
	if m == nil {
		return PollResult{State: StateFailed, Message: "无法识别的登录响应"}
	}
	result := PollResult{
		Code:     m[1],
		Redirect: m[3],
		Message:  m[5],
	}
	if len(m) > 6 {
		result.Nickname = m[6]
	}
	switch m[1] {
	case "0":
		result.State = StateConfirmed
	case "65":
		result.State = StateExpired
	case "66":
		result.State = StateWaiting
	case "67":
		result.State = StateScanned
	default:
		result.State = StateFailed
	}
	return result
}

var (
	sidQueryPattern  = regexp.MustCompile(`sid=([A-Za-z0-9._~+/-]{8,})`)
	sidScriptPattern = regexp.MustCompile(`(?i)\b(?:g_)?sid\s*[:=]\s*["']([A-Za-z0-9._~+/-]{8,})["']`)
)

// extractSID finds the session id in the redirect URL or in the bootstrap
// script of the page it lands on.
func extractSID(finalURL string, body []byte) string {
	if u, err := url.Parse(finalURL); err == nil {
		if sid := u.Query().Get("sid"); sid != "" {
			return sid
		}
		if m := sidQueryPattern.FindStringSubmatch(u.String()); m != nil {
			return m[1]
		}
	}
	text := string(body)
	if m := sidScriptPattern.FindStringSubmatch(text); m != nil {
		return m[1]
	}
	if m := sidQueryPattern.FindStringSubmatch(text); m != nil {
		return m[1]
	}
	return ""
}
