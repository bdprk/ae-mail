package mail

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	netmail "net/mail"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// providerPreset is a well-known provider configuration tried before any
// network request.
type providerPreset struct {
	ID      string
	Name    string
	Domains []string
	IMAP    Server
	SMTP    Server
	Note    string
}

var providerPresets = []providerPreset{
	{
		ID: "gmail", Name: "Gmail", Domains: []string{"gmail.com", "googlemail.com"},
		IMAP: Server{Host: "imap.gmail.com", Port: 993, TLS: TLSSSL},
		SMTP: Server{Host: "smtp.gmail.com", Port: 465, TLS: TLSSSL},
		Note: "Gmail 推荐使用 Google 账号登录；也可以在 Google 账号中生成“应用专用密码”后填写在密码框。",
	},
	{
		ID: "outlook", Name: "Outlook", Domains: []string{"outlook.com", "hotmail.com", "live.com", "msn.com"},
		IMAP: Server{Host: "outlook.office365.com", Port: 993, TLS: TLSSSL},
		SMTP: Server{Host: "smtp.office365.com", Port: 587, TLS: TLSStartTLS},
		Note: "Outlook 必须使用 Microsoft 账号登录；个人账号的普通密码和应用密码都已不可用。",
	},
	{
		ID: "qq", Name: "QQ 邮箱", Domains: []string{"qq.com", "foxmail.com", "vip.qq.com"},
		IMAP: Server{Host: "imap.qq.com", Port: 993, TLS: TLSSSL},
		SMTP: Server{Host: "smtp.qq.com", Port: 465, TLS: TLSSSL},
		Note: "QQ 邮箱需要先在网页版“设置 → 账号 → POP3/IMAP/SMTP 服务”开启服务，生成 16 位授权码，填在密码框里（不是 QQ 登录密码）。",
	},
	{
		ID: "163", Name: "网易 163", Domains: []string{"163.com"},
		IMAP: Server{Host: "imap.163.com", Port: 993, TLS: TLSSSL},
		SMTP: Server{Host: "smtp.163.com", Port: 465, TLS: TLSSSL},
		Note: "163 邮箱需要开启 IMAP/SMTP 并使用“客户端授权码”，填在密码框里。首次连接会自动发送 IMAP ID。",
	},
	{
		ID: "126", Name: "网易 126", Domains: []string{"126.com"},
		IMAP: Server{Host: "imap.126.com", Port: 993, TLS: TLSSSL},
		SMTP: Server{Host: "smtp.126.com", Port: 465, TLS: TLSSSL},
		Note: "126 邮箱需要开启 IMAP/SMTP 并使用“客户端授权码”。",
	},
	{
		ID: "yeah", Name: "网易 yeah", Domains: []string{"yeah.net"},
		IMAP: Server{Host: "imap.yeah.net", Port: 993, TLS: TLSSSL},
		SMTP: Server{Host: "smtp.yeah.net", Port: 465, TLS: TLSSSL},
		Note: "yeah.net 邮箱需要开启 IMAP/SMTP 并使用“客户端授权码”。",
	},
	{
		ID: "icloud", Name: "iCloud", Domains: []string{"icloud.com", "me.com", "mac.com"},
		IMAP: Server{Host: "imap.mail.me.com", Port: 993, TLS: TLSSSL},
		SMTP: Server{Host: "smtp.mail.me.com", Port: 587, TLS: TLSStartTLS},
		Note: "iCloud 邮箱需要 Apple ID 应用专用密码。",
	},
	{
		ID: "yahoo", Name: "Yahoo", Domains: []string{"yahoo.com", "yahoo.co.uk", "ymail.com", "rocketmail.com"},
		IMAP: Server{Host: "imap.mail.yahoo.com", Port: 993, TLS: TLSSSL},
		SMTP: Server{Host: "smtp.mail.yahoo.com", Port: 465, TLS: TLSSSL},
		Note: "Yahoo 邮箱需要生成应用密码。",
	},
	{
		// Yahoo! JAPAN is a separate service with its own hostnames; using
		// imap.mail.yahoo.com for @yahoo.co.jp is a guaranteed failure.
		ID: "yahoo-jp", Name: "Yahoo! JAPAN", Domains: []string{"yahoo.co.jp", "yahoo.ne.jp", "ymail.ne.jp"},
		IMAP: Server{Host: "imap.mail.yahoo.co.jp", Port: 993, TLS: TLSSSL},
		SMTP: Server{Host: "smtp.mail.yahoo.co.jp", Port: 465, TLS: TLSSSL},
		Note: "Yahoo! JAPAN 邮箱需要在网页版允许 IMAP/POP/SMTP；开启两步验证后使用应用密码。",
	},
	{
		ID: "fastmail", Name: "Fastmail", Domains: []string{"fastmail.com", "fastmail.fm", "fastmail.net"},
		IMAP: Server{Host: "imap.fastmail.com", Port: 993, TLS: TLSSSL},
		SMTP: Server{Host: "smtp.fastmail.com", Port: 465, TLS: TLSSSL},
		Note: "Fastmail 需要应用密码。",
	},
	{
		ID: "188", Name: "网易 188", Domains: []string{"188.com"},
		IMAP: Server{Host: "imap.188.com", Port: 993, TLS: TLSSSL},
		SMTP: Server{Host: "smtp.188.com", Port: 465, TLS: TLSSSL},
		Note: "网易 VIP 邮箱需要使用客户端授权码；AE Mail 会在登录后自动发送 IMAP ID。",
	},
	{
		// NetEase VIP mail uses the account domain in the server name:
		// imap.vip.163.com, not imap.163.com. Treating it as ordinary 163 is a
		// common reason Thunderbird-style setup fails.
		ID: "163vip", Name: "网易 VIP 163", Domains: []string{"vip.163.com"},
		IMAP: Server{Host: "imap.vip.163.com", Port: 993, TLS: TLSSSL},
		SMTP: Server{Host: "smtp.vip.163.com", Port: 465, TLS: TLSSSL},
		Note: "网易 VIP 邮箱需要使用客户端授权码；AE Mail 会在登录后自动发送 IMAP ID。",
	},
	{
		ID: "126vip", Name: "网易 VIP 126", Domains: []string{"vip.126.com"},
		IMAP: Server{Host: "imap.vip.126.com", Port: 993, TLS: TLSSSL},
		SMTP: Server{Host: "smtp.vip.126.com", Port: 465, TLS: TLSSSL},
		Note: "网易 VIP 邮箱需要使用客户端授权码；AE Mail 会在登录后自动发送 IMAP ID。",
	},
	{
		ID: "aliyun", Name: "阿里邮箱", Domains: []string{"aliyun.com"},
		IMAP: Server{Host: "imap.aliyun.com", Port: 993, TLS: TLSSSL},
		SMTP: Server{Host: "smtp.aliyun.com", Port: 465, TLS: TLSSSL},
		Note: "阿里邮箱默认禁止第三方客户端，需要先在网页版开启 IMAP/SMTP，并设置「第三方客户端安全密码」。",
	},
	{
		// Alibaba Mail for custom domains; reached through MX records, not a
		// public email domain.
		ID: "aliyun-qiye", Name: "阿里企业邮箱", Domains: nil,
		IMAP: Server{Host: "imap.qiye.aliyun.com", Port: 993, TLS: TLSSSL},
		SMTP: Server{Host: "smtp.qiye.aliyun.com", Port: 465, TLS: TLSSSL},
		Note: "阿里企业邮箱需要管理员开启第三方客户端权限和 IMAP/SMTP，并使用客户端安全密码。",
	},
	{
		ID: "exmail", Name: "腾讯企业邮", Domains: []string{"exmail.qq.com"},
		IMAP: Server{Host: "imap.exmail.qq.com", Port: 993, TLS: TLSSSL},
		SMTP: Server{Host: "smtp.exmail.qq.com", Port: 465, TLS: TLSSSL},
		Note: "腾讯企业邮需要管理员开启 IMAP/SMTP 服务，使用登录密码或客户端专用密码。",
	},
	{
		ID: "139", Name: "139 邮箱", Domains: []string{"139.com", "10086.cn"},
		IMAP: Server{Host: "imap.139.com", Port: 993, TLS: TLSSSL},
		SMTP: Server{Host: "smtp.139.com", Port: 465, TLS: TLSSSL},
		Note: "139 邮箱默认关闭 IMAP，需要先在网页版开启 IMAP/SMTP 服务，部分账号使用授权码。",
	},
	{
		ID: "189", Name: "189 邮箱", Domains: []string{"189.cn"},
		IMAP: Server{Host: "imap.189.cn", Port: 993, TLS: TLSSSL},
		SMTP: Server{Host: "smtp.189.cn", Port: 465, TLS: TLSSSL},
		Note: "189 邮箱需要先在网页版开启 IMAP/SMTP 服务。",
	},
	{
		ID: "zoho", Name: "Zoho Mail", Domains: []string{"zoho.com", "zohomail.com"},
		IMAP: Server{Host: "imap.zoho.com", Port: 993, TLS: TLSSSL},
		SMTP: Server{Host: "smtp.zoho.com", Port: 465, TLS: TLSSSL},
		Note: "Zoho Mail 需要开启 IMAP 并使用应用专用密码。",
	},
	{
		ID: "zoho-cn", Name: "Zoho Mail 中国", Domains: []string{"zoho.com.cn"},
		IMAP: Server{Host: "imap.zoho.com.cn", Port: 993, TLS: TLSSSL},
		SMTP: Server{Host: "smtp.zoho.com.cn", Port: 465, TLS: TLSSSL},
		Note: "Zoho Mail 中国区使用 zoho.com.cn 服务器，需要开启 IMAP 并使用应用专用密码。",
	},
	{
		ID: "zoho-eu", Name: "Zoho Mail 欧洲", Domains: []string{"zoho.eu"},
		IMAP: Server{Host: "imap.zoho.eu", Port: 993, TLS: TLSSSL},
		SMTP: Server{Host: "smtp.zoho.eu", Port: 465, TLS: TLSSSL},
		Note: "Zoho Mail 欧洲区使用 zoho.eu 服务器，需要开启 IMAP 并使用应用专用密码。",
	},
	{
		// Paid Zoho organization accounts hosted on a custom domain use the
		// "pro" hosts; personal/free accounts use imap.zoho.com.
		ID: "zoho-org", Name: "Zoho Mail 企业", Domains: nil,
		IMAP: Server{Host: "imappro.zoho.com", Port: 993, TLS: TLSSSL},
		SMTP: Server{Host: "smtppro.zoho.com", Port: 465, TLS: TLSSSL},
		Note: "Zoho 企业邮箱（自有域名）需要开启 IMAP，并使用应用专用密码。",
	},
	{
		ID: "yandex", Name: "Yandex Mail", Domains: []string{"yandex.com", "yandex.ru", "ya.ru"},
		IMAP: Server{Host: "imap.yandex.com", Port: 993, TLS: TLSSSL},
		SMTP: Server{Host: "smtp.yandex.com", Port: 465, TLS: TLSSSL},
		Note: "Yandex 邮箱需要在账号安全设置中创建应用密码。",
	},
	{
		ID: "aol", Name: "AOL Mail", Domains: []string{"aol.com", "aim.com"},
		IMAP: Server{Host: "imap.aol.com", Port: 993, TLS: TLSSSL},
		SMTP: Server{Host: "smtp.aol.com", Port: 465, TLS: TLSSSL},
		Note: "AOL 邮箱需要生成应用密码。",
	},
	{
		ID: "gmx", Name: "GMX", Domains: []string{"gmx.com", "gmx.net", "gmx.de"},
		IMAP: Server{Host: "imap.gmx.com", Port: 993, TLS: TLSSSL},
		SMTP: Server{Host: "smtp.gmx.com", Port: 465, TLS: TLSSSL},
		Note: "GMX 需要在账号设置中开启 IMAP/POP3 并使用应用密码。",
	},
	{
		ID: "mailru", Name: "Mail.ru", Domains: []string{"mail.ru", "inbox.ru", "list.ru", "bk.ru"},
		IMAP: Server{Host: "imap.mail.ru", Port: 993, TLS: TLSSSL},
		SMTP: Server{Host: "smtp.mail.ru", Port: 465, TLS: TLSSSL},
		Note: "Mail.ru 需要在账号安全设置中创建应用密码。",
	},
}

// Provider is a known mail provider as the account wizard presents it. The
// names and notes are user-facing and Chinese, because this package is the one
// place the app keeps provider knowledge.
type Provider struct {
	ID      string
	Name    string
	Domains []string
	Note    string
}

// Providers lists the known providers, in the order the wizard shows them.
func Providers() []Provider {
	out := make([]Provider, 0, len(providerPresets))
	for _, p := range providerPresets {
		if len(p.Domains) == 0 {
			// MX-only presets (for example Alibaba Mail for custom domains)
			// have no public address suffix and do not belong in the wizard's
			// provider list.
			continue
		}
		out = append(out, Provider{
			ID:      p.ID,
			Name:    p.Name,
			Domains: append([]string(nil), p.Domains...),
			Note:    p.Note,
		})
	}
	return out
}

// ProviderForEmail returns the known provider for an address, if its domain is
// one of the provider's.
func ProviderForEmail(email string) (Provider, bool) {
	preset := presetForDomain(domainOfEmail(email))
	if preset == nil {
		return Provider{}, false
	}
	return Provider{
		ID:      preset.ID,
		Name:    preset.Name,
		Domains: append([]string(nil), preset.Domains...),
		Note:    preset.Note,
	}, true
}

// AccountID returns the stable local ID of an account: the lowercased address
// without spaces. Discovery and the account store must agree on it.
func AccountID(email string) string {
	return newAccountID(email)
}

// DisplayName returns the default display name for an address.
func DisplayName(email string) string {
	return displayNameFromEmail(email)
}

// discoveryResult is the cached, email-independent result of discovery.
type discoveryResult struct {
	account          Account
	source           string
	note             string
	usernameTemplate string
}

type discoveryCacheEntry = discoveryResult

var (
	discoveryMu    sync.Mutex
	discoveryCache = make(map[string]discoveryCacheEntry)
)

const (
	discoveryBodyLimit = 512 << 10
	discoveryUserAgent = "AE-Mail/1.0 (Thunderbird-style autoconfig)"
)

var discoveryHTTPClient = &http.Client{
	Timeout: 12 * time.Second,
	CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) >= 3 {
			return errors.New("mail: too many discovery redirects")
		}
		if req.URL.Scheme != "https" {
			return errors.New("mail: discovery redirect must use HTTPS")
		}
		return nil
	},
}

// Discover finds IMAP and SMTP settings for an email address the way
// Thunderbird does: provider presets first, then Mozilla autoconfiguration,
// the Thunderbird ISPDB, Microsoft Autodiscover, DNS SRV records and finally
// common host names. Only the email address and its domain are sent over the
// network; passwords are never part of discovery.
func Discover(ctx context.Context, email string) (*Discovered, error) {
	email = strings.TrimSpace(email)
	if email == "" {
		return nil, fmt.Errorf("%w: empty email address", ErrInvalidAccount)
	}
	parsed, err := netmail.ParseAddress(email)
	if err != nil {
		return nil, fmt.Errorf("%w: invalid email address %q: %v", ErrInvalidAccount, email, err)
	}
	email = strings.TrimSpace(parsed.Address)
	domain := domainOfEmail(email)
	if domain == "" {
		return nil, fmt.Errorf("%w: missing email domain", ErrInvalidAccount)
	}

	if ctx == nil {
		ctx = context.Background()
	}
	if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, 45*time.Second)
		defer cancel()
	}

	discoveryMu.Lock()
	cached, ok := discoveryCache[domain]
	discoveryMu.Unlock()
	if ok {
		return discoveredFromCache(cached, email), nil
	}

	var result *discoveryResult

	if preset := presetForDomain(domain); preset != nil {
		result = resultFromPreset(preset, email)
	}
	if result == nil {
		result, _ = discoverAutoconfig(ctx, domain, email)
	}
	if result == nil {
		result, _ = discoverAutodiscover(ctx, domain, email)
	}
	if result == nil {
		result, _ = discoverMX(ctx, domain, email)
	}
	if result == nil {
		result, _ = discoverSRV(ctx, domain, email)
	}
	if result == nil {
		result, _ = probeCommonHosts(ctx, domain, email)
	}
	if result == nil {
		return nil, ErrNoConfiguration
	}

	discoveryMu.Lock()
	discoveryCache[domain] = *result
	discoveryMu.Unlock()

	return &Discovered{
		Account: result.account,
		Source:  result.source,
		Note:    result.note,
	}, nil
}

func resultFromPreset(preset *providerPreset, email string) *discoveryResult {
	acc := Account{
		ID:       newAccountID(email),
		Name:     displayNameFromEmail(email),
		Email:    email,
		Username: email,
		Auth:     "password",
		Provider: preset.ID,
		IMAP:     preset.IMAP,
		SMTP:     preset.SMTP,
	}
	return &discoveryResult{
		account:          acc,
		source:           "provider preset",
		note:             preset.Note,
		usernameTemplate: "%EMAILADDRESS%",
	}
}

func discoveredFromCache(entry discoveryCacheEntry, email string) *Discovered {
	acc := entry.account
	acc.ID = newAccountID(email)
	acc.Name = displayNameFromEmail(email)
	acc.Email = email
	acc.Username = renderUsername(entry.usernameTemplate, email)
	return &Discovered{Account: acc, Source: entry.source, Note: entry.note}
}

func domainOfEmail(email string) string {
	email = strings.TrimSpace(email)
	if i := strings.LastIndex(email, "@"); i >= 0 {
		return strings.ToLower(strings.TrimSuffix(strings.TrimSpace(email[i+1:]), "."))
	}
	return ""
}

func presetForDomain(domain string) *providerPreset {
	domain = strings.ToLower(strings.TrimSpace(strings.TrimSuffix(domain, ".")))
	for i := range providerPresets {
		for _, d := range providerPresets[i].Domains {
			if strings.EqualFold(d, domain) {
				return &providerPresets[i]
			}
		}
	}
	return nil
}

func providerForDomain(domain string) string {
	if preset := presetForDomain(domain); preset != nil {
		return preset.ID
	}
	return "custom"
}

func displayNameFromEmail(email string) string {
	local := email
	if i := strings.Index(local, "@"); i > 0 {
		local = local[:i]
	}
	if i := strings.Index(local, "+"); i > 0 {
		local = local[:i]
	}
	local = strings.ReplaceAll(local, ".", " ")
	local = strings.ReplaceAll(local, "_", " ")
	local = strings.TrimSpace(local)
	if local == "" {
		return "邮箱账户"
	}
	words := strings.Fields(local)
	for i, word := range words {
		if len(word) > 0 && word[0] >= 'a' && word[0] <= 'z' {
			words[i] = strings.ToUpper(word[:1]) + word[1:]
		}
	}
	return strings.Join(words, " ")
}

func newAccountID(email string) string {
	return strings.ToLower(strings.ReplaceAll(strings.TrimSpace(email), " ", ""))
}

func renderUsername(template, email string) string {
	template = strings.TrimSpace(template)
	if template == "" {
		return email
	}
	address := email
	local := ""
	domain := ""
	if i := strings.LastIndex(email, "@"); i >= 0 {
		local = email[:i]
		domain = email[i+1:]
	}
	replacer := strings.NewReplacer(
		"%EMAILADDRESS%", address,
		"%EMAILLOCALPART%", local,
		"%EMAILDOMAIN%", domain,
		"%EMAIL%", address,
	)
	return strings.TrimSpace(replacer.Replace(template))
}

func substitutePlaceholders(value, email string) string {
	return renderUsername(value, email)
}

// ---------------------------------------------------------------------------
// Mozilla autoconfiguration

type autoconfigDoc struct {
	XMLName       xml.Name `xml:"clientConfig"`
	EmailProvider struct {
		DisplayName string             `xml:"displayName"`
		Incoming    []autoconfigServer `xml:"incomingServer"`
		Outgoing    []autoconfigServer `xml:"outgoingServer"`
	} `xml:"emailProvider"`
}

type autoconfigServer struct {
	Type           string `xml:"type,attr"`
	Hostname       string `xml:"hostname"`
	Port           int    `xml:"port"`
	SocketType     string `xml:"socketType"`
	Authentication string `xml:"authentication"`
	Username       string `xml:"username"`
}

func discoverAutoconfig(ctx context.Context, domain, email string) (*discoveryResult, error) {
	targets := []struct {
		url    string
		source string
		note   string
	}{
		{
			url:    fmt.Sprintf("https://autoconfig.%s/mail/config-v1.1.xml?emailaddress=%s", domain, url.QueryEscape(email)),
			source: "Mozilla autoconfig",
			note:   "服务器设置来自该域名的 Mozilla 自动配置文件。",
		},
		{
			url:    fmt.Sprintf("https://%s/.well-known/autoconfig/mail/config-v1.1.xml?emailaddress=%s", domain, url.QueryEscape(email)),
			source: "Mozilla autoconfig",
			note:   "服务器设置来自该域名的 well-known 自动配置文件。",
		},
		{
			url:    fmt.Sprintf("https://autoconfig.thunderbird.net/v1.1/%s", url.PathEscape(domain)),
			source: "Thunderbird ISPDB",
			note:   "服务器设置来自 Thunderbird 公开配置库（ISPDB）。",
		},
	}
	var lastErr error
	for _, target := range targets {
		// Autoconfig hosts are often dead or slow. Keep each probe short so a
		// custom domain still reaches the MX and SRV steps.
		probeCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
		acc, usernameTemplate, err := fetchAutoconfigURL(probeCtx, target.url, email)
		cancel()
		if err != nil {
			lastErr = err
			continue
		}
		return &discoveryResult{
			account:          *acc,
			source:           target.source,
			note:             target.note,
			usernameTemplate: usernameTemplate,
		}, nil
	}
	if lastErr == nil {
		lastErr = ErrNoConfiguration
	}
	return nil, lastErr
}

func fetchAutoconfigURL(ctx context.Context, rawURL, email string) (*Account, string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, "", err
	}
	req.Header.Set("User-Agent", discoveryUserAgent)
	req.Header.Set("Accept", "application/xml,text/xml;q=0.9,*/*;q=0.5")

	resp, err := discoveryHTTPClient.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, "", fmt.Errorf("mail: autoconfig returned HTTP %d", resp.StatusCode)
	}
	data, err := readLimitedBody(resp.Body)
	if err != nil {
		return nil, "", err
	}
	return parseAutoconfig(data, email)
}

// parseAutoconfig parses a Mozilla clientConfig document. It returns the
// account plus the raw username template so the result can be cached by domain
// and reused for other addresses.
func parseAutoconfig(data []byte, email string) (*Account, string, error) {
	var doc autoconfigDoc
	if err := xml.Unmarshal(data, &doc); err != nil {
		return nil, "", fmt.Errorf("mail: parse autoconfig XML: %w", err)
	}
	if len(doc.EmailProvider.Incoming) == 0 && len(doc.EmailProvider.Outgoing) == 0 {
		return nil, "", errors.New("mail: document is not a Mozilla autoconfig response")
	}

	var incoming, outgoing *autoconfigServer
	for i := range doc.EmailProvider.Incoming {
		if strings.EqualFold(strings.TrimSpace(doc.EmailProvider.Incoming[i].Type), "imap") {
			incoming = &doc.EmailProvider.Incoming[i]
			break
		}
	}
	for i := range doc.EmailProvider.Outgoing {
		if strings.EqualFold(strings.TrimSpace(doc.EmailProvider.Outgoing[i].Type), "smtp") {
			outgoing = &doc.EmailProvider.Outgoing[i]
			break
		}
	}
	if incoming == nil {
		return nil, "", errors.New("mail: autoconfig has no IMAP server")
	}
	if outgoing == nil {
		return nil, "", errors.New("mail: autoconfig has no SMTP server")
	}

	imapServer := autoconfigToServer(*incoming, email, true)
	smtpServer := autoconfigToServer(*outgoing, email, false)
	if imapServer.Host == "" || smtpServer.Host == "" {
		return nil, "", errors.New("mail: autoconfig has an empty server hostname")
	}

	usernameTemplate := strings.TrimSpace(incoming.Username)
	if usernameTemplate == "" {
		usernameTemplate = "%EMAILADDRESS%"
	}
	auth := "password"
	if autoconfigUsesOAuth(*incoming) || autoconfigUsesOAuth(*outgoing) {
		auth = "oauth2"
	}
	domain := domainOfEmail(email)
	acc := Account{
		ID:       newAccountID(email),
		Name:     displayNameFromEmail(email),
		Email:    email,
		Username: renderUsername(usernameTemplate, email),
		Auth:     auth,
		Provider: providerForDomain(domain),
		IMAP:     imapServer,
		SMTP:     smtpServer,
	}
	return &acc, usernameTemplate, nil
}

func autoconfigToServer(server autoconfigServer, email string, imapServer bool) Server {
	host := substitutePlaceholders(strings.TrimSpace(server.Hostname), email)
	tlsMode := tlsModeFromAutoconfig(server.SocketType, server.Port, imapServer)
	port := server.Port
	if port == 0 {
		if imapServer {
			if tlsMode == TLSSSL {
				port = 993
			} else {
				port = 143
			}
		} else {
			if tlsMode == TLSSSL {
				port = 465
			} else {
				port = 587
			}
		}
	}
	return Server{Host: host, Port: port, TLS: tlsMode}
}

func autoconfigUsesOAuth(server autoconfigServer) bool {
	return strings.Contains(strings.ToLower(server.Authentication), "oauth")
}

func tlsModeFromAutoconfig(socketType string, port int, imapServer bool) TLSMode {
	switch strings.ToLower(strings.TrimSpace(socketType)) {
	case "ssl", "tls", "implicit":
		return TLSSSL
	case "starttls", "start-tls":
		return TLSStartTLS
	case "plain", "none", "cleartext":
		return TLSNone
	}
	if port == 993 || port == 465 {
		return TLSSSL
	}
	if port == 143 || port == 587 || port == 25 {
		return TLSStartTLS
	}
	if imapServer {
		return TLSSSL
	}
	return TLSStartTLS
}

// ---------------------------------------------------------------------------
// Microsoft Autodiscover

const (
	autodiscoverRequestNamespace  = "http://schemas.microsoft.com/exchange/autodiscover/outlook/requestschema/2006"
	autodiscoverResponseNamespace = "http://schemas.microsoft.com/exchange/autodiscover/outlook/responseschema/2006a"
)

type autodiscoverRequestEnvelope struct {
	XMLName xml.Name `xml:"Autodiscover"`
	Xmlns   string   `xml:"xmlns,attr"`
	Request struct {
		EmailAddress             string `xml:"EMailAddress"`
		AcceptableResponseSchema string `xml:"AcceptableResponseSchema"`
	} `xml:"Request"`
}

type autodiscoverResponseEnvelope struct {
	XMLName  xml.Name `xml:"Autodiscover"`
	Response struct {
		Account struct {
			Action      string                 `xml:"Action"`
			RedirectURL string                 `xml:"RedirectURL"`
			Protocols   []autodiscoverProtocol `xml:"Protocol"`
		} `xml:"Account"`
	} `xml:"Response"`
}

type autodiscoverProtocol struct {
	Type         string `xml:"Type"`
	Server       string `xml:"Server"`
	Port         int    `xml:"Port"`
	SSL          string `xml:"SSL"`
	Encryption   string `xml:"Encryption"`
	LoginName    string `xml:"LoginName"`
	AuthRequired string `xml:"AuthRequired"`
}

func discoverAutodiscover(ctx context.Context, domain, email string) (*discoveryResult, error) {
	urls := []string{
		fmt.Sprintf("https://autodiscover.%s/autodiscover/autodiscover.xml", domain),
		fmt.Sprintf("https://%s/autodiscover/autodiscover.xml", domain),
	}
	var lastErr error
	for _, rawURL := range urls {
		acc, usernameTemplate, redirectURL, err := fetchAutodiscoverURL(ctx, rawURL, email)
		if err != nil {
			lastErr = err
			continue
		}
		if acc == nil && redirectURL != "" {
			acc, usernameTemplate, _, err = fetchAutodiscoverURL(ctx, redirectURL, email)
			if err != nil {
				lastErr = err
				continue
			}
		}
		if acc == nil {
			continue
		}
		return &discoveryResult{
			account:          *acc,
			source:           "Microsoft Autodiscover",
			note:             "服务器设置来自 Microsoft Autodiscover。",
			usernameTemplate: usernameTemplate,
		}, nil
	}
	if lastErr == nil {
		lastErr = ErrNoConfiguration
	}
	return nil, lastErr
}

func fetchAutodiscoverURL(ctx context.Context, rawURL, email string) (*Account, string, string, error) {
	body, err := buildAutodiscoverRequest(email)
	if err != nil {
		return nil, "", "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, rawURL, bytes.NewReader(body))
	if err != nil {
		return nil, "", "", err
	}
	req.Header.Set("Content-Type", "text/xml; charset=utf-8")
	req.Header.Set("User-Agent", discoveryUserAgent)
	req.Header.Set("Accept", "text/xml,application/xml,*/*")

	resp, err := discoveryHTTPClient.Do(req)
	if err != nil {
		return nil, "", "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, "", "", fmt.Errorf("mail: autodiscover returned HTTP %d", resp.StatusCode)
	}
	data, err := readLimitedBody(resp.Body)
	if err != nil {
		return nil, "", "", err
	}
	return parseAutodiscover(data, email)
}

func buildAutodiscoverRequest(email string) ([]byte, error) {
	var doc autodiscoverRequestEnvelope
	doc.Xmlns = autodiscoverRequestNamespace
	doc.Request.EmailAddress = email
	doc.Request.AcceptableResponseSchema = autodiscoverResponseNamespace
	data, err := xml.Marshal(doc)
	if err != nil {
		return nil, err
	}
	return append([]byte(xml.Header), data...), nil
}

// parseAutodiscover parses an Outlook Autodiscover response. A redirect URL is
// returned separately when the server asks the client to follow one.
func parseAutodiscover(data []byte, email string) (*Account, string, string, error) {
	var doc autodiscoverResponseEnvelope
	if err := xml.Unmarshal(data, &doc); err != nil {
		return nil, "", "", fmt.Errorf("mail: parse autodiscover XML: %w", err)
	}
	account := doc.Response.Account
	if strings.EqualFold(strings.TrimSpace(account.Action), "redirect") && strings.TrimSpace(account.RedirectURL) != "" {
		return nil, "", strings.TrimSpace(account.RedirectURL), nil
	}

	var incoming, outgoing *autodiscoverProtocol
	for i := range account.Protocols {
		typ := strings.ToUpper(strings.TrimSpace(account.Protocols[i].Type))
		switch typ {
		case "IMAP", "IMAP4":
			if incoming == nil {
				incoming = &account.Protocols[i]
			}
		case "SMTP":
			if outgoing == nil {
				outgoing = &account.Protocols[i]
			}
		}
	}
	if incoming == nil || outgoing == nil {
		return nil, "", "", errors.New("mail: autodiscover response has no IMAP/SMTP protocols")
	}

	imapServer := autodiscoverToServer(*incoming, true)
	smtpServer := autodiscoverToServer(*outgoing, false)
	if imapServer.Host == "" || smtpServer.Host == "" {
		return nil, "", "", errors.New("mail: autodiscover has an empty server hostname")
	}
	loginName := strings.TrimSpace(incoming.LoginName)
	if loginName == "" {
		loginName = strings.TrimSpace(outgoing.LoginName)
	}
	usernameTemplate := loginName
	if usernameTemplate == "" || strings.EqualFold(usernameTemplate, email) {
		usernameTemplate = "%EMAILADDRESS%"
	}
	domain := domainOfEmail(email)
	acc := Account{
		ID:       newAccountID(email),
		Name:     displayNameFromEmail(email),
		Email:    email,
		Username: renderUsername(usernameTemplate, email),
		Auth:     "password",
		Provider: providerForDomain(domain),
		IMAP:     imapServer,
		SMTP:     smtpServer,
	}
	return &acc, usernameTemplate, "", nil
}

func autodiscoverToServer(protocol autodiscoverProtocol, imapServer bool) Server {
	host := strings.TrimSpace(protocol.Server)
	tlsMode := autodiscoverTLS(protocol, imapServer)
	port := protocol.Port
	if port == 0 {
		if imapServer {
			if tlsMode == TLSSSL {
				port = 993
			} else {
				port = 143
			}
		} else {
			if tlsMode == TLSSSL {
				port = 465
			} else {
				port = 587
			}
		}
	}
	return Server{Host: host, Port: port, TLS: tlsMode}
}

func autodiscoverTLS(protocol autodiscoverProtocol, imapServer bool) TLSMode {
	switch strings.ToLower(strings.TrimSpace(protocol.Encryption)) {
	case "ssl", "tls":
		return TLSSSL
	case "starttls", "start-tls":
		return TLSStartTLS
	case "none", "plain":
		return TLSNone
	}
	switch strings.ToLower(strings.TrimSpace(protocol.SSL)) {
	case "on", "true", "1", "yes":
		return TLSSSL
	case "off", "false", "0", "no":
		if protocol.Port == 993 || protocol.Port == 465 {
			return TLSSSL
		}
		return TLSStartTLS
	}
	if protocol.Port == 993 || protocol.Port == 465 {
		return TLSSSL
	}
	if imapServer {
		return TLSStartTLS
	}
	return TLSStartTLS
}

// ---------------------------------------------------------------------------
// MX records: find the hosting provider for custom domains

// discoverMX is Thunderbird's MX fallback: a company may not publish an
// autoconfig file for its own domain, but its MX record names the hoster, and
// the hoster's domain has a configuration. It also recognises the big mailbox
// hosters directly, which is what makes a custom Gmail or Microsoft 365 domain
// work without any autoconfig file at all.
func discoverMX(ctx context.Context, domain, email string) (*discoveryResult, error) {
	records, err := net.DefaultResolver.LookupMX(ctx, domain)
	if err != nil || len(records) == 0 {
		return nil, ErrNoConfiguration
	}
	sort.Slice(records, func(i, j int) bool { return records[i].Pref < records[j].Pref })

	var hosts []string
	for _, record := range records {
		if len(hosts) >= 3 {
			break
		}
		host := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(record.Host), "."))
		if host != "" {
			hosts = append(hosts, host)
		}
	}

	for _, host := range hosts {
		preset := presetForMXHost(host)
		if preset == nil {
			continue
		}
		result := resultFromPreset(preset, email)
		result.source = "MX 记录推断"
		result.note = fmt.Sprintf("根据 MX 记录 %s 判断邮箱由 %s 托管。%s", host, preset.Name, preset.Note)
		return result, nil
	}

	// The hoster may publish autoconfig for its own domain rather than the
	// customer's domain. Only the preferred MX host is probed: the others are
	// usually backups and would multiply the request count.
	if len(hosts) > 0 {
		host := hosts[0]
		for _, mxDomain := range mxDomains(host) {
			if mxDomain == domain {
				continue
			}
			probeCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
			acc, usernameTemplate, fetchErr := fetchAutoconfigURL(probeCtx,
				fmt.Sprintf("https://autoconfig.%s/mail/config-v1.1.xml?emailaddress=%s", mxDomain, url.QueryEscape(email)), email)
			if fetchErr == nil {
				cancel()
				return &discoveryResult{
					account:          *acc,
					source:           "MX 自动配置",
					note:             fmt.Sprintf("服务器设置来自 MX 主机 %s 所属域名的自动配置。", host),
					usernameTemplate: usernameTemplate,
				}, nil
			}
			acc, usernameTemplate, fetchErr = fetchAutoconfigURL(probeCtx,
				fmt.Sprintf("https://autoconfig.thunderbird.net/v1.1/%s", url.PathEscape(mxDomain)), email)
			cancel()
			if fetchErr == nil {
				return &discoveryResult{
					account:          *acc,
					source:           "MX 配置库",
					note:             fmt.Sprintf("服务器设置来自 MX 主机 %s 所属域名的 Thunderbird 配置库条目。", host),
					usernameTemplate: usernameTemplate,
				}, nil
			}
		}
	}
	return nil, ErrNoConfiguration
}

func presetByID(id string) *providerPreset {
	for i := range providerPresets {
		if providerPresets[i].ID == id {
			return &providerPresets[i]
		}
	}
	return nil
}

func presetForMXHost(host string) *providerPreset {
	host = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(host), "."))
	matches := func(suffix string) bool {
		return host == suffix || strings.HasSuffix(host, "."+suffix)
	}
	switch {
	case matches("google.com"), matches("googlemail.com"):
		return presetByID("gmail")
	case matches("outlook.com"), matches("protection.outlook.com"):
		return presetByID("outlook")
	case matches("vip.163.com"):
		return presetByID("163vip")
	case matches("vip.126.com"):
		return presetByID("126vip")
	case strings.HasPrefix(host, "mxbiz") && matches("qq.com"):
		return presetByID("exmail")
	case matches("aliyun.com"), matches("mxhichina.com"):
		return presetByID("aliyun-qiye")
	case matches("zoho.com"):
		return presetByID("zoho-org")
	case matches("yandex.net"), matches("yandex.ru"):
		return presetByID("yandex")
	case matches("mail.ru"):
		return presetByID("mailru")
	case matches("gmx.net"):
		return presetByID("gmx")
	case matches("aol.com"):
		return presetByID("aol")
	}
	return nil
}

// mxDomains returns the full domain below the first label and the registrable
// domain of an MX host, as specified by the mail autoconfig draft:
// mx.premium.europe.example.com -> premium.europe.example.com and example.com.
func mxDomains(host string) []string {
	host = strings.Trim(strings.ToLower(strings.TrimSpace(host)), ".")
	parts := strings.Split(host, ".")
	var out []string
	if len(parts) > 2 {
		out = append(out, strings.Join(parts[1:], "."))
	}
	if base := registrableDomain(parts); base != "" && base != host {
		duplicate := false
		for _, existing := range out {
			if existing == base {
				duplicate = true
				break
			}
		}
		if !duplicate {
			out = append(out, base)
		}
	}
	return out
}

// publicSuffixes covers the common multi-label suffixes so the registrable
// domain is right for domains such as example.co.uk and example.com.cn.
var publicSuffixes = map[string]bool{
	"co.uk": true, "org.uk": true, "me.uk": true, "ltd.uk": true, "plc.uk": true,
	"com.cn": true, "net.cn": true, "org.cn": true, "gov.cn": true, "edu.cn": true,
	"com.au": true, "net.au": true, "org.au": true,
	"co.jp": true, "ne.jp": true, "or.jp": true,
	"co.kr": true, "or.kr": true,
	"com.br": true, "com.mx": true, "com.ar": true, "com.tr": true,
	"co.nz": true, "co.za": true, "co.in": true, "co.il": true,
	"com.sg": true, "com.hk": true, "com.tw": true,
}

func registrableDomain(parts []string) string {
	if len(parts) < 2 {
		return strings.Join(parts, ".")
	}
	lastTwo := strings.Join(parts[len(parts)-2:], ".")
	if publicSuffixes[lastTwo] && len(parts) >= 3 {
		return strings.Join(parts[len(parts)-3:], ".")
	}
	return lastTwo
}

// ---------------------------------------------------------------------------
// DNS SRV (RFC 6186)

func discoverSRV(ctx context.Context, domain, email string) (*discoveryResult, error) {
	imapServer, imapOK := lookupSRVServer(ctx, "imaps", domain, TLSSSL, 993)
	if !imapOK {
		imapServer, imapOK = lookupSRVServer(ctx, "imap", domain, TLSStartTLS, 143)
	}
	smtpServer, smtpOK := lookupSRVServer(ctx, "submissions", domain, TLSSSL, 465)
	if !smtpOK {
		smtpServer, smtpOK = lookupSRVServer(ctx, "submission", domain, TLSStartTLS, 587)
	}
	if !imapOK || !smtpOK {
		return nil, ErrNoConfiguration
	}
	acc := Account{
		ID:       newAccountID(email),
		Name:     displayNameFromEmail(email),
		Email:    email,
		Username: email,
		Auth:     "password",
		Provider: providerForDomain(domain),
		IMAP:     imapServer,
		SMTP:     smtpServer,
	}
	return &discoveryResult{
		account:          acc,
		source:           "DNS SRV",
		note:             "服务器设置来自该域名的 RFC 6186 SRV 记录。",
		usernameTemplate: "%EMAILADDRESS%",
	}, nil
}

func lookupSRVServer(ctx context.Context, service, domain string, tlsMode TLSMode, defaultPort int) (Server, bool) {
	_, records, err := net.DefaultResolver.LookupSRV(ctx, service, "tcp", domain)
	if err != nil || len(records) == 0 {
		return Server{}, false
	}
	for _, record := range records {
		host := strings.TrimSuffix(strings.TrimSpace(record.Target), ".")
		if host == "" || host == "." {
			continue
		}
		port := int(record.Port)
		if port == 0 {
			port = defaultPort
		}
		return Server{Host: host, Port: port, TLS: tlsMode}, true
	}
	return Server{}, false
}

// ---------------------------------------------------------------------------
// Common host probes

func probeCommonHosts(ctx context.Context, domain, email string) (*discoveryResult, error) {
	imapCandidates := []Server{
		{Host: "imap." + domain, Port: 993, TLS: TLSSSL},
		{Host: "mail." + domain, Port: 993, TLS: TLSSSL},
		{Host: domain, Port: 993, TLS: TLSSSL},
		{Host: "imap." + domain, Port: 143, TLS: TLSStartTLS},
		{Host: "mail." + domain, Port: 143, TLS: TLSStartTLS},
	}
	smtpCandidates := []Server{
		{Host: "smtp." + domain, Port: 465, TLS: TLSSSL},
		{Host: "mail." + domain, Port: 465, TLS: TLSSSL},
		{Host: "smtp." + domain, Port: 587, TLS: TLSStartTLS},
		{Host: "mail." + domain, Port: 587, TLS: TLSStartTLS},
		{Host: "smtp." + domain, Port: 25, TLS: TLSStartTLS},
	}
	imapServer, imapOK := probeAnyServer(ctx, imapCandidates)
	smtpServer, smtpOK := probeAnyServer(ctx, smtpCandidates)
	if !imapOK || !smtpOK {
		return nil, ErrNoConfiguration
	}
	acc := Account{
		ID:       newAccountID(email),
		Name:     displayNameFromEmail(email),
		Email:    email,
		Username: email,
		Auth:     "password",
		Provider: providerForDomain(domain),
		IMAP:     imapServer,
		SMTP:     smtpServer,
	}
	return &discoveryResult{
		account:          acc,
		source:           "common host names",
		note:             "没有找到公开配置，下面的服务器地址是常见主机名探测结果，请确认后继续。",
		usernameTemplate: "%EMAILADDRESS%",
	}, nil
}

func probeAnyServer(ctx context.Context, candidates []Server) (Server, bool) {
	type probeResult struct {
		index int
		ok    bool
	}
	results := make(chan probeResult, len(candidates))
	for i := range candidates {
		candidate := candidates[i]
		index := i
		go func() {
			results <- probeResult{index: index, ok: probeTCPServer(ctx, candidate)}
		}()
	}
	reachable := make([]bool, len(candidates))
	received := 0
	for received < len(candidates) {
		select {
		case result := <-results:
			reachable[result.index] = result.ok
			received++
		case <-ctx.Done():
			return Server{}, false
		}
	}
	for i, ok := range reachable {
		if ok {
			return candidates[i], true
		}
	}
	return Server{}, false
}

func probeTCPServer(ctx context.Context, server Server) bool {
	probeCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	dialer := net.Dialer{}
	conn, err := dialer.DialContext(probeCtx, "tcp", net.JoinHostPort(server.Host, strconv.Itoa(server.Port)))
	if err != nil {
		return false
	}
	_ = conn.Close()
	return true
}

// ---------------------------------------------------------------------------
// HTTP helpers

func readLimitedBody(reader io.Reader) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(reader, discoveryBodyLimit+1))
	if err != nil {
		return nil, err
	}
	if len(data) > discoveryBodyLimit {
		return nil, errors.New("mail: discovery response is too large")
	}
	return data, nil
}
