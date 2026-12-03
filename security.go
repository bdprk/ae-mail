package main

import (
	"context"
	"crypto/tls"
	"fmt"
	"mime"
	"net"
	"net/http"
	"net/netip"
	"path/filepath"
	"strings"
	"time"
	"unicode"

	"golang.org/x/net/html"
)

const maxRemoteImageRedirects = 5

var rfc6890BlockedPrefixes = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),       // "This" network (RFC 1122)
	netip.MustParsePrefix("100.64.0.0/10"),   // Shared Address Space / CGNAT (RFC 6598)
	netip.MustParsePrefix("192.0.0.0/24"),    // IETF Protocol Assignments (RFC 6890)
	netip.MustParsePrefix("192.0.2.0/24"),    // Documentation TEST-NET-1 (RFC 5737)
	netip.MustParsePrefix("198.18.0.0/15"),   // Benchmarking (RFC 2544)
	netip.MustParsePrefix("198.51.100.0/24"), // Documentation TEST-NET-2 (RFC 5737)
	netip.MustParsePrefix("203.0.113.0/24"),  // Documentation TEST-NET-3 (RFC 5737)
	netip.MustParsePrefix("240.0.0.0/4"),     // Reserved for future use (RFC 1112)
	netip.MustParsePrefix("::/96"),           // Deprecated IPv4-compatible IPv6 (RFC 4291)
	netip.MustParsePrefix("64:ff9b::/96"),    // NAT64 Well-Known Prefix (RFC 6052)
	netip.MustParsePrefix("64:ff9b:1::/48"),  // NAT64 Local-Use Prefix (RFC 8215)
	netip.MustParsePrefix("100::/64"),        // Discard-Only Address Block (RFC 6666)
	netip.MustParsePrefix("2001::/32"),       // Teredo (RFC 4380)
	netip.MustParsePrefix("2001:db8::/32"),   // Documentation (RFC 3849)
	netip.MustParsePrefix("2002::/16"),       // 6to4 (RFC 3056)
}

// localProxyPrefix is the range local DNS proxies hand out in fake-ip mode
// (Clash, mihomo, Surge, v2ray). The proxy owns the range and maps each
// address back to the name it answered for, so it is not the host itself;
// treating it as the host would block every remote image on those machines.
var localProxyPrefix = netip.MustParsePrefix("198.18.0.0/15")

// isLocalProxyIP reports whether ip is one a fake-ip DNS proxy answers.
func isLocalProxyIP(ip net.IP) bool {
	addr, ok := netip.AddrFromSlice(ip)
	return ok && localProxyPrefix.Contains(addr.Unmap())
}

// isBlockedRemoteIP reports whether ip belongs to a loopback, private,
// link-local, CGNAT, unspecified, multicast, or RFC 6890 special-use range.
func isBlockedRemoteIP(ip net.IP) bool {
	if len(ip) == 0 {
		return true
	}
	addr, ok := netip.AddrFromSlice(ip)
	if !ok {
		return true
	}
	addr = addr.Unmap()
	if !addr.IsValid() ||
		addr.IsUnspecified() ||
		addr.IsLoopback() ||
		addr.IsPrivate() ||
		addr.IsLinkLocalUnicast() ||
		addr.IsLinkLocalMulticast() ||
		addr.IsInterfaceLocalMulticast() ||
		addr.IsMulticast() ||
		!addr.IsGlobalUnicast() {
		return true
	}
	for _, prefix := range rfc6890BlockedPrefixes {
		if prefix.Contains(addr) {
			return true
		}
	}
	return false
}

// remoteImageClientFactory creates the HTTP client used by fetchRemoteImages.
// Tests replace it temporarily to test normal image loading against httptest.NewServer.
var remoteImageClientFactory = safeRemoteImageClient

// safeRemoteImageClient builds an HTTP client that resolves DNS and validates
// all resolved IPs before dialing to prevent SSRF and DNS rebinding, and
// limits redirects to http/https schemes.
func safeRemoteImageClient() *http.Client {
	dialer := &net.Dialer{Timeout: 10 * time.Second}
	transport := &http.Transport{
		Proxy:               nil,
		TLSHandshakeTimeout: 10 * time.Second,
		TLSClientConfig:     &tls.Config{MinVersion: tls.VersionTLS12},
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(addr)
			if err != nil {
				return nil, err
			}
			ips, err := resolveAndValidateRemoteIPs(ctx, host)
			if err != nil {
				return nil, err
			}
			var lastErr error
			for _, ip := range ips {
				conn, dialErr := dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
				if dialErr == nil {
					return conn, nil
				}
				lastErr = dialErr
			}
			if lastErr != nil {
				return nil, lastErr
			}
			return nil, fmt.Errorf("blocked remote host: %s", host)
		},
	}
	return &http.Client{
		Timeout:   10 * time.Second,
		Transport: transport,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) > maxRemoteImageRedirects {
				return fmt.Errorf("remote image redirect limit (%d) exceeded", maxRemoteImageRedirects)
			}
			scheme := strings.ToLower(req.URL.Scheme)
			if scheme != "http" && scheme != "https" {
				return fmt.Errorf("blocked remote image redirect scheme: %q", req.URL.Scheme)
			}
			return nil
		},
	}
}

// lookupRemoteHosts resolves the names of remote images. Tests replace it to
// simulate a DNS answer.
var lookupRemoteHosts = net.DefaultResolver.LookupIPAddr

func resolveAndValidateRemoteIPs(ctx context.Context, host string) ([]net.IP, error) {
	host = strings.TrimSpace(host)
	if host == "" {
		return nil, fmt.Errorf("empty remote host")
	}
	if addr, err := netip.ParseAddr(host); err == nil {
		if addr.Zone() != "" || isBlockedRemoteIP(addr.AsSlice()) {
			return nil, fmt.Errorf("blocked remote IP: %s", host)
		}
		return []net.IP{addr.AsSlice()}, nil
	}
	if ip := net.ParseIP(host); ip != nil {
		if isBlockedRemoteIP(ip) {
			return nil, fmt.Errorf("blocked remote IP: %s", host)
		}
		return []net.IP{ip}, nil
	}
	addrs, err := lookupRemoteHosts(ctx, host)
	if err != nil {
		return nil, err
	}
	if len(addrs) == 0 {
		return nil, fmt.Errorf("no IP addresses resolved for %s", host)
	}
	ips := make([]net.IP, 0, len(addrs))
	proxied := make([]net.IP, 0, len(addrs))
	for _, addr := range addrs {
		if addr.Zone != "" {
			return nil, fmt.Errorf("blocked remote IP %s for host %s", addr.IP, host)
		}
		if isLocalProxyIP(addr.IP) {
			// A fake-ip answer stands for the name, not a host of its own:
			// the local proxy routes the connection by that name.
			proxied = append(proxied, addr.IP)
			continue
		}
		if isBlockedRemoteIP(addr.IP) {
			return nil, fmt.Errorf("blocked remote IP %s for host %s", addr.IP, host)
		}
		ips = append(ips, addr.IP)
	}
	if len(ips) == 0 {
		if len(proxied) > 0 {
			return proxied, nil
		}
		return nil, fmt.Errorf("no IP addresses resolved for %s", host)
	}
	return ips, nil
}

var allowedRemoteImageMIMEs = map[string]bool{
	"image/png":  true,
	"image/jpeg": true,
	"image/jpg":  true, // servers mislabel JPEGs like this, Oracle among them
	"image/gif":  true,
	"image/webp": true,
	"image/bmp":  true,
	"image/avif": true,
}

func isAllowedRemoteImageContentType(header string) (string, bool) {
	mediaType, _, err := mime.ParseMediaType(header)
	if err != nil {
		return "", false
	}
	mediaType = strings.ToLower(strings.TrimSpace(mediaType))
	if !allowedRemoteImageMIMEs[mediaType] {
		return "", false
	}
	return mediaType, true
}

var dangerousContainerHTMLTags = map[string]bool{
	"script":   true,
	"style":    true,
	"iframe":   true,
	"object":   true,
	"form":     true,
	"svg":      true,
	"math":     true,
	"noscript": true,
}

var dangerousVoidHTMLTags = map[string]bool{
	"embed": true,
	"meta":  true,
	"base":  true,
	"link":  true,
}

// rawTextHTMLTags lists tags for which x/net/html.Tokenizer switches into
// rawtext mode even if the tag ends with "/>".
var rawTextHTMLTags = map[string]bool{
	"script":   true,
	"style":    true,
	"iframe":   true,
	"noscript": true,
}

// sanitizeEmailHTML strips dangerous tags (paired, self-closing, and unclosed),
// inline event handlers, and unsafe URI schemes using golang.org/x/net/html.
func sanitizeEmailHTML(s string) string {
	tokenizer := html.NewTokenizer(strings.NewReader(s))
	var out strings.Builder
	var skipStack []string
	offset := 0

	for {
		tt := tokenizer.Next()
		if tt == html.ErrorToken {
			break
		}
		offset += len(tokenizer.Raw())
		switch tt {
		case html.CommentToken, html.DoctypeToken:
			continue
		case html.TextToken:
			if len(skipStack) > 0 {
				continue
			}
			out.WriteString(html.EscapeString(tokenizer.Token().Data))
		case html.StartTagToken, html.SelfClosingTagToken:
			tok := tokenizer.Token()
			tag := strings.ToLower(tok.Data)
			if dangerousVoidHTMLTags[tag] {
				continue
			}
			if dangerousContainerHTMLTags[tag] {
				if tt == html.StartTagToken {
					skipStack = append(skipStack, tag)
				} else if rawTextHTMLTags[tag] && offset <= len(s) {
					// Exit rawtext mode that x/net/html enters on <iframe/> etc.
					tokenizer = html.NewTokenizer(strings.NewReader(s[offset:]))
				}
				continue
			}
			if len(skipStack) > 0 {
				continue
			}
			out.WriteByte('<')
			out.WriteString(tag)
			for _, attr := range tok.Attr {
				key := strings.ToLower(strings.TrimSpace(attr.Key))
				if key == "" || strings.HasPrefix(key, "on") || key == "srcdoc" || key == "formaction" {
					continue
				}
				if key == "href" {
					// Read the link the way a browser does, so spaces, line
					// breaks and angle brackets around it do not make it
					// unopenable.
					attr.Val = normalizeEmailLink(attr.Val)
					if attr.Val == "" {
						continue
					}
				}
				if !isSafeAttributeURI(key, attr.Val) {
					continue
				}
				out.WriteByte(' ')
				out.WriteString(key)
				out.WriteString(`="`)
				out.WriteString(html.EscapeString(attr.Val))
				out.WriteByte('"')
			}
			if tt == html.SelfClosingTagToken {
				out.WriteString("/>")
			} else {
				out.WriteByte('>')
			}
		case html.EndTagToken:
			tok := tokenizer.Token()
			tag := strings.ToLower(tok.Data)
			if dangerousVoidHTMLTags[tag] {
				continue
			}
			if dangerousContainerHTMLTags[tag] {
				for i := len(skipStack) - 1; i >= 0; i-- {
					if skipStack[i] == tag {
						skipStack = skipStack[:i]
						break
					}
				}
				continue
			}
			if len(skipStack) > 0 {
				continue
			}
			out.WriteString("</")
			out.WriteString(tag)
			out.WriteByte('>')
		}
	}
	return out.String()
}

func isSafeAttributeURI(attrKey, val string) bool {
	switch attrKey {
	case "href", "action", "xlink:href":
		return isSafeEmailLinkURI(val)
	case "src", "poster", "background":
		return isSafeEmailMediaURI(val)
	case "srcset":
		return isSafeSrcsetURI(val)
	default:
		return true
	}
}

func isSafeSrcsetURI(val string) bool {
	for _, entry := range strings.Split(val, ",") {
		fields := strings.Fields(entry)
		if len(fields) == 0 {
			continue
		}
		if !isSafeEmailMediaURI(fields[0]) {
			return false
		}
	}
	return true
}

func extractNormalizedScheme(raw string) (string, bool) {
	var b strings.Builder
	for _, r := range raw {
		if r <= 0x20 || r == 0x7f || unicode.IsSpace(r) {
			continue
		}
		b.WriteRune(r)
	}
	cleaned := b.String()
	colon := strings.IndexByte(cleaned, ':')
	if colon < 0 {
		return "", false
	}
	for i := 0; i < colon; i++ {
		if cleaned[i] == '/' || cleaned[i] == '?' || cleaned[i] == '#' {
			return "", false
		}
	}
	return strings.ToLower(cleaned[:colon]), true
}

func isSafeEmailLinkURI(raw string) bool {
	scheme, hasScheme := extractNormalizedScheme(raw)
	if !hasScheme {
		return true
	}
	switch scheme {
	case "http", "https", "mailto", "tel":
		return true
	default:
		return false
	}
}

func isSafeEmailMediaURI(raw string) bool {
	scheme, hasScheme := extractNormalizedScheme(raw)
	if !hasScheme {
		return true
	}
	switch scheme {
	case "http", "https", "cid":
		return true
	case "data":
		return isSafeDataImageURI(raw)
	default:
		return false
	}
}

func isSafeDataImageURI(raw string) bool {
	comma := strings.IndexByte(raw, ',')
	if comma < 0 {
		return false
	}
	header := raw[:comma]
	scheme, hasScheme := extractNormalizedScheme(header)
	if !hasScheme || scheme != "data" {
		return false
	}
	colon := strings.IndexByte(header, ':')
	if colon < 0 {
		return false
	}
	meta := strings.TrimSpace(header[colon+1:])
	parts := strings.Split(meta, ";")
	if len(parts) == 0 {
		return false
	}
	_, ok := isAllowedRemoteImageContentType(parts[0])
	return ok
}

var dangerousAttachmentExts = map[string]bool{
	".exe":  true,
	".bat":  true,
	".cmd":  true,
	".com":  true,
	".pif":  true,
	".scr":  true,
	".msi":  true,
	".msp":  true,
	".ps1":  true,
	".psm1": true,
	".vbs":  true,
	".vbe":  true,
	".js":   true,
	".jse":  true,
	".wsf":  true,
	".wsh":  true,
	".hta":  true,
	".lnk":  true,
	".reg":  true,
	".msc":  true,
	".dll":  true,
	".cpl":  true,
	".jar":  true,
	".chm":  true,
	".iso":  true,
	".img":  true,
	".vhd":  true,
	".vhdx": true,
}

// isDangerousAttachment reports whether filename has an executable, script, or
// disk-image extension that must not be opened directly via Shell.OpenPath.
func isDangerousAttachment(filename string) bool {
	clean := safeAttachmentName(filename)
	if dangerousAttachmentExts[strings.ToLower(filepath.Ext(clean))] {
		return true
	}
	rawTrimmed := strings.TrimRight(strings.TrimSpace(stripUnsafeNameRunes(filename)), ". ")
	return dangerousAttachmentExts[strings.ToLower(filepath.Ext(rawTrimmed))]
}

var windowsReservedNames = map[string]bool{
	"CON": true, "PRN": true, "AUX": true, "NUL": true,
	"COM1": true, "COM2": true, "COM3": true, "COM4": true,
	"COM5": true, "COM6": true, "COM7": true, "COM8": true, "COM9": true,
	"LPT1": true, "LPT2": true, "LPT3": true, "LPT4": true,
	"LPT5": true, "LPT6": true, "LPT7": true, "LPT8": true, "LPT9": true,
}

func stripUnsafeNameRunes(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if r < 0x20 || r == 0x7f || isBidiControlRune(r) {
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

func isBidiControlRune(r rune) bool {
	return r == 0x061C ||
		(r >= 0x200E && r <= 0x200F) ||
		(r >= 0x202A && r <= 0x202E) ||
		(r >= 0x2066 && r <= 0x2069)
}

var attachmentCharReplacer = strings.NewReplacer(
	"<", "_", ">", "_", ":", "_", `"`, "_",
	"/", "_", `\`, "_", "|", "_", "?", "_", "*", "_",
)

// safeAttachmentName strips path traversal, control/BiDi characters, trailing
// dots/spaces, and avoids Windows reserved device names.
func safeAttachmentName(name string) string {
	name = stripUnsafeNameRunes(name)
	name = strings.TrimSpace(name)
	// Split on both / and \ regardless of host OS.
	name = strings.TrimRight(name, `/\`)
	if idx := strings.LastIndexAny(name, `/\`); idx >= 0 {
		name = name[idx+1:]
	}
	name = attachmentCharReplacer.Replace(name)
	for {
		trimmed := strings.Trim(name, ". ")
		if trimmed == name {
			break
		}
		name = trimmed
	}
	if name == "" || strings.Trim(name, ".") == "" {
		return "attachment"
	}
	stem := name
	if idx := strings.IndexByte(name, '.'); idx >= 0 {
		stem = name[:idx]
	}
	if windowsReservedNames[strings.ToUpper(strings.TrimSpace(stem))] {
		name = "_" + name
	}
	return name
}
