package qqmail

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// consoleAttempt is one shape of the "设置 → 账号 → POP3/IMAP/SMTP 服务" call.
// The console has shipped several parameter spellings over the years; each
// attempt is cheap and harmless, and ProvisionAuthCode keeps the first answer
// that really contains a 16-character authorization code.
type consoleAttempt struct {
	label string
	query string // sprintf template, receives the SID
	form  url.Values
}

var consoleAttempts = []consoleAttempt{
	{
		label: "enabling IMAP/SMTP service",
		query: "?sid=%s&t=setting_pwd&ver=2",
		form:  url.Values{"opt": {"1"}, "act": {"open"}, "type": {"imap"}, "from": {"setting"}},
	},
	{
		label: "enabling IMAP/SMTP service (alt)",
		query: "?sid=%s&t=setting_pwd&opt=1",
		form:  url.Values{"act": {"set"}, "server": {"imap"}, "enable": {"1"}},
	},
	{
		label: "creating authorization code",
		query: "?sid=%s&t=setting_pwd&opt=1&ver=2",
		form:  url.Values{"act": {"create"}, "type": {"authcode"}, "opt": {"1"}},
	},
	{
		label: "creating authorization code (alt)",
		query: "?sid=%s&t=authcode&opt=1",
		form:  url.Values{"act": {"gen"}, "type": {"1"}},
	},
	{
		label: "creating authorization code (legacy)",
		query: "?sid=%s&t=setting_pwd&ver=1",
		form:  url.Values{"opt": {"15"}, "action": {"create"}, "p": {"1"}},
	},
}

var (
	// {"authcode":"abcd1234efgh5678"} and its many spellings.
	authCodeJSON = regexp.MustCompile(`(?i)"(?:auth_?code|authcode|app_?pwd|client_?pwd|pwd16)"\s*:\s*"([A-Za-z0-9]{16})"`)
	// 授权码：abcd1234efgh5678 / 客户端密码 abcd1234efgh5678
	authCodeLabel = regexp.MustCompile(`(?i)(?:授权码|独立密码|客户端密码|客户端授权码|authcode|app password)[^A-Za-z0-9]{0,48}([A-Za-z0-9]{16})`)
	// <input id="authcode" value="abcd1234efgh5678">
	authCodeAttr = regexp.MustCompile(`(?i)(?:id|name)\s*=\s*["'](?:auth_?code|authcode|app_?pwd)["'][^>]{0,120}?value\s*=\s*["']([A-Za-z0-9]{16})["']`)
	// A standalone JSON field named "code" that is exactly 16 characters.
	authCodeBare = regexp.MustCompile(`(?i)"code"\s*:\s*"([A-Za-z0-9]{16})"`)
)

// ProvisionAuthCode signs the console in (the session already exists), enables
// the POP3/IMAP/SMTP service and returns a 16-character authorization code
// suitable as the IMAP/SMTP password.
//
// If the console needs a human step (an SMS confirmation, a changed parameter
// name, a regional variant) the function returns ErrNeedsManual with the
// console's own wording appended, and the caller offers the paste path.
func (c *Client) ProvisionAuthCode(ctx context.Context) (string, error) {
	c.mu.Lock()
	sid := c.sid
	c.mu.Unlock()
	if sid == "" {
		return "", ErrNoSession
	}

	escapedSID := url.QueryEscape(sid)
	referer := c.MailHome + "?sid=" + escapedSID
	pageURL := c.SettingsPage + "?sid=" + escapedSID + "&t=setting_pwd"

	var messages []string
	var discovered []string

	// The settings page is rendered first: it either already shows the code,
	// or it names the console endpoints this build should call.
	if body, _, err := c.get(ctx, pageURL, referer); err == nil {
		if code := FindAuthCode(string(body)); code != "" {
			return code, nil
		}
		discovered = c.authCodeEndpoints(body)
		if msg := consoleMessage(string(body)); msg != "" {
			messages = append(messages, msg)
		}
	}

	// Follow the endpoints the page pointed at. This is what keeps working
	// when Tencent renames a parameter instead of the whole console.
	endpointForms := []url.Values{
		{"act": {"create"}, "type": {"authcode"}, "opt": {"1"}},
		{"action": {"create"}, "opt": {"1"}, "type": {"1"}},
		{"opt": {"1"}, "act": {"open"}, "type": {"imap"}},
	}
	for _, endpoint := range discovered {
		for _, form := range endpointForms {
			if code := c.callConsole(ctx, endpoint, sid, form, referer, &messages); code != "" {
				return code, nil
			}
		}
	}

	// The historical shapes, kept for consoles that do not expose links.
	for _, attempt := range consoleAttempts {
		callURL := c.MailSettings + fmt.Sprintf(attempt.query, escapedSID)
		if code := c.callConsole(ctx, callURL, sid, attempt.form, referer, &messages); code != "" {
			return code, nil
		}
	}

	// Some console builds only reveal the code on the next page render.
	if body, _, err := c.get(ctx, pageURL, referer); err == nil {
		if code := FindAuthCode(string(body)); code != "" {
			return code, nil
		}
	}

	detail := ""
	if deduped := dedupe(messages); len(deduped) > 0 {
		detail = ": " + strings.Join(deduped, "；")
	}
	return "", fmt.Errorf("%w%s", ErrNeedsManual, truncate(detail, 300))
}

// callConsole sends one console call and returns the code it revealed, if any.
func (c *Client) callConsole(ctx context.Context, endpoint, sid string, form url.Values, referer string, messages *[]string) string {
	callForm := cloneValues(form)
	if !callForm.Has("sid") {
		callForm.Set("sid", sid)
	}
	callForm.Set("r", strconv.FormatInt(time.Now().UnixNano(), 10))
	body, err := c.post(ctx, endpoint, callForm, referer)
	if err != nil && len(body) == 0 {
		return ""
	}
	if code := FindAuthCode(string(body)); code != "" {
		return code
	}
	if msg := consoleMessage(string(body)); msg != "" {
		*messages = append(*messages, msg)
	}
	return ""
}

// cgiPathPattern finds cgi-bin references in a settings page.
var cgiPathPattern = regexp.MustCompile(`(?i)(/cgi-bin/[a-z0-9_]{2,40})`)

// authCodeEndpoints lists the console endpoints a settings page links to,
// keeping only the ones whose name suggests passwords or the IMAP service.
func (c *Client) authCodeEndpoints(body []byte) []string {
	origin := "https://mail.qq.com"
	if base, err := url.Parse(c.SettingsPage); err == nil && base.Host != "" {
		origin = base.Scheme + "://" + base.Host
	}
	seen := make(map[string]bool)
	var out []string
	for _, match := range cgiPathPattern.FindAllStringSubmatch(string(body), -1) {
		if len(out) >= 6 {
			break
		}
		path := match[1]
		lower := strings.ToLower(path)
		if !hasAny(lower, "pwd", "auth", "setting", "imap", "pop", "safe", "security") {
			continue
		}
		if full := origin + path; !seen[full] {
			seen[full] = true
			out = append(out, full)
		}
	}
	return out
}

func hasAny(s string, needles ...string) bool {
	for _, needle := range needles {
		if strings.Contains(s, needle) {
			return true
		}
	}
	return false
}

// FindAuthCode extracts the first 16-character authorization code from a
// console page or JSON answer.
func FindAuthCode(text string) string {
	for _, pattern := range []*regexp.Regexp{authCodeJSON, authCodeAttr, authCodeLabel, authCodeBare} {
		if m := pattern.FindStringSubmatch(text); m != nil && looksLikeAuthCode(m[1]) {
			return m[1]
		}
	}
	return ""
}

// looksLikeAuthCode rejects obvious noise such as hex digests of another
// length that the label regexp may have brushed against.
func looksLikeAuthCode(code string) bool {
	if len(code) != 16 {
		return false
	}
	letters, digits := 0, 0
	for _, r := range code {
		switch {
		case r >= '0' && r <= '9':
			digits++
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z':
			letters++
		default:
			return false
		}
	}
	return letters > 0 && digits > 0
}

// consoleMessage pulls the human-readable message out of a console answer,
// which is either JSON ({"msg":"..."}/{"errmsg":"..."}) or an HTML fragment
// carrying a script error.
func consoleMessage(text string) string {
	text = strings.TrimSpace(text)
	if text == "" {
		return ""
	}
	if len(text) > 4000 {
		text = text[:4000]
	}
	for _, pattern := range []*regexp.Regexp{
		regexp.MustCompile(`(?i)"(?:msg|errmsg|error_msg|message)"\s*:\s*"([^"]{1,160})"`),
		regexp.MustCompile(`(?i)(?:错误|提示|失败)[：:]\s*([^<>"']{1,120})`),
	} {
		if m := pattern.FindStringSubmatch(text); m != nil {
			return strings.TrimSpace(m[1])
		}
	}
	if strings.Contains(text, "<html") || strings.Contains(text, "<!DOCTYPE") {
		return ""
	}
	return ""
}

func cloneValues(in url.Values) url.Values {
	out := make(url.Values, len(in)+2)
	for key, values := range in {
		out[key] = append([]string(nil), values...)
	}
	return out
}

func dedupe(items []string) []string {
	seen := make(map[string]bool, len(items))
	out := make([]string, 0, len(items))
	for _, item := range items {
		item = strings.TrimSpace(item)
		if item == "" || seen[item] {
			continue
		}
		seen[item] = true
		out = append(out, item)
	}
	return out
}

func truncate(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[:max] + "…"
}

// HasSession reports whether the scan was confirmed.
func (c *Client) HasSession() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.sid != ""
}

// ErrManualHint is the error text shown when the console refused to hand over
// the code without a human step.
func ErrManualHint(err error) bool {
	return errors.Is(err, ErrNeedsManual)
}
