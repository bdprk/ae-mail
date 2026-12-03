package mail

import (
	"context"
	"crypto/hmac"
	"crypto/md5"
	"encoding/hex"
	"errors"
	"fmt"
	"mime"
	"net"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"
	"github.com/emersion/go-message/charset"
	"github.com/emersion/go-sasl"
)

// AuthMechanism is one way of proving a password to an IMAP server. Thunderbird
// calls the automatic choice "Normal password"; the individual SASL mechanisms
// are what actually travel over the wire.
type AuthMechanism string

const (
	// AuthMechanismAuto picks the best mechanism the server advertises.
	AuthMechanismAuto AuthMechanism = ""
	// AuthMechanismLoginCommand sends the IMAP LOGIN command.
	AuthMechanismLoginCommand AuthMechanism = "login"
	// AuthMechanismPlain sends AUTHENTICATE PLAIN (RFC 4616).
	AuthMechanismPlain AuthMechanism = "plain"
	// AuthMechanismLoginSASL sends AUTHENTICATE LOGIN.
	AuthMechanismLoginSASL AuthMechanism = "auth-login"
	// AuthMechanismCRAMMD5 sends AUTHENTICATE CRAM-MD5 (RFC 2195).
	AuthMechanismCRAMMD5 AuthMechanism = "cram-md5"
	// AuthMechanismXOAUTH2 sends AUTHENTICATE XOAUTH2.
	AuthMechanismXOAUTH2 AuthMechanism = "xoauth2"
	// AuthMechanismOAuthBearer sends AUTHENTICATE OAUTHBEARER (RFC 7628).
	AuthMechanismOAuthBearer AuthMechanism = "oauthbearer"
)

// LoginOptions controls how Login falls back when a mailbox rejects the first
// combination of server, username and authentication mechanism.
type LoginOptions struct {
	// TryUsernames also tries the local part of the address and the full
	// address. Corporate servers often accept "user" where "user@example.com"
	// is rejected, and the other way round.
	TryUsernames bool
	// TryServerVariants also tries the other common TLS/port pair for the same
	// host (993 SSL vs 143 STARTTLS).
	TryServerVariants bool
	// MaxAttempts caps how many authentication attempts Login makes. Zero uses
	// the default, which is deliberately small so a wrong password does not
	// lock the account.
	MaxAttempts int
}

// DefaultLoginOptions is the Thunderbird-like behaviour used by the account
// wizard: try the configured server, both username forms, and the alternate
// TLS port, but stop well before providers start rate-limiting.
func DefaultLoginOptions() LoginOptions {
	return LoginOptions{TryUsernames: true, TryServerVariants: true, MaxAttempts: 8}
}

// LoginAttempt records one failed combination, for diagnostics and tests.
type LoginAttempt struct {
	Server    Server
	Username  string
	Mechanism AuthMechanism
	Err       error
}

// LoginResult is a working connection plus the account settings that worked.
// Callers should persist the returned account so later syncs skip the search.
type LoginResult struct {
	Client    *Client
	Account   Account
	Mechanism AuthMechanism
	Attempts  []LoginAttempt
}

type loginCandidate struct {
	server   Server
	username string
	mech     AuthMechanism
	kind     string // primary, username, mechanism, server
}

const defaultLoginAttempts = 8

// Login connects to IMAP and authenticates, trying the combinations
// Thunderbird tries when "Normal password" login fails: the configured server,
// AUTHENTICATE PLAIN/LOGIN/CRAM-MD5, the local part of the address, and the
// alternate SSL/STARTTLS port. The returned Account contains the combination
// that worked.
func Login(ctx context.Context, account Account, secret string, opts LoginOptions) (*LoginResult, error) {
	if strings.TrimSpace(account.IMAP.Host) == "" {
		return nil, fmt.Errorf("%w: IMAP host is empty", ErrInvalidAccount)
	}
	account.IMAP = normalizedServer(account.IMAP, true)
	if strings.TrimSpace(account.Username) == "" {
		account.Username = account.Email
	}
	if strings.TrimSpace(account.Auth) == "" {
		account.Auth = "password"
	}
	if strings.EqualFold(account.Auth, "oauth2") && strings.TrimSpace(secret) == "" {
		return nil, fmt.Errorf("%w: OAuth2 access token is empty", ErrInvalidAccount)
	}
	if ctx == nil {
		ctx = context.Background()
	}
	maxAttempts := opts.MaxAttempts
	if maxAttempts <= 0 {
		maxAttempts = defaultLoginAttempts
	}

	candidates := loginCandidates(account, opts)
	var attempts []LoginAttempt
	var firstAuthErr error
	var lastErr error
	allowUsername := true
	allowMechanism := true
	allowServer := opts.TryServerVariants

	for _, candidate := range candidates {
		if len(attempts) >= maxAttempts {
			break
		}
		switch candidate.kind {
		case "username":
			if !allowUsername {
				continue
			}
		case "mechanism":
			if !allowMechanism {
				continue
			}
		case "server":
			if !allowServer {
				continue
			}
		}
		client, mechanism, err := connectIMAP(ctx, account, candidate, secret)
		if err == nil {
			working := account
			working.Username = candidate.username
			working.IMAP = candidate.server
			if !sameServer(candidate.server, account.IMAP) {
				// Only a fallback endpoint needs SMTP realigned; a working
				// primary may deliberately use IMAPS + submission (993 + 587).
				working.SMTP = alignedSMTP(account, candidate.server)
			}
			return &LoginResult{Client: client, Account: working, Mechanism: mechanism, Attempts: attempts}, nil
		}
		attempts = append(attempts, LoginAttempt{
			Server: candidate.server, Username: candidate.username,
			Mechanism: candidate.mech, Err: err,
		})
		if isAuthError(err) {
			if firstAuthErr == nil {
				firstAuthErr = err
			}
			if isFatalAuthError(err) {
				break
			}
			if looksLikeMechanismError(err) {
				// The credential may be fine but this server rejects the
				// mechanism. Spend the rest of the budget on mechanism
				// variants; changing the username cannot fix this.
				allowUsername = false
			}
			if looksLikeCredentialError(err) {
				// A wrong password will stay wrong on every mechanism. Spend
				// the remaining attempts on the username and port instead.
				allowMechanism = false
			}
		} else {
			lastErr = err
			// A TLS or network failure is tied to the endpoint, not to the
			// username or mechanism.
			allowUsername = false
			allowMechanism = false
		}
	}

	if firstAuthErr != nil {
		return nil, fmt.Errorf("%w: %v", ErrAuth, firstAuthErr)
	}
	if lastErr != nil {
		return nil, lastErr
	}
	return nil, fmt.Errorf("%w: no login attempt succeeded", ErrAuth)
}

// Connect establishes and authenticates one IMAP connection with the account's
// stored settings. It still chooses the right authentication mechanism, but it
// does not search for a different username or port; Login does that. A
// connection the network drops before the server answers is tried again a
// couple of times: mail servers and the proxies in front of them close a
// connection now and then, and the next one works.
func Connect(ctx context.Context, account Account, secret string) (*Client, error) {
	const attempts = 3
	var last error
	for attempt := 0; attempt < attempts; attempt++ {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(time.Duration(attempt) * 400 * time.Millisecond):
			}
		}
		result, err := Login(ctx, account, secret, LoginOptions{MaxAttempts: 4})
		if err == nil {
			return result.Client, nil
		}
		last = err
		if !isTransientConnectError(err) {
			return nil, err
		}
	}
	return nil, last
}

// isTransientConnectError reports whether a connection may be tried again:
// the network dropped it before the account could be refused. An auth
// failure is never retried, so a wrong password cannot lock the account.
func isTransientConnectError(err error) bool {
	if err == nil || errors.Is(err, ErrAuth) {
		return false
	}
	s := strings.ToLower(err.Error())
	for _, needle := range []string{
		"eof", "connection reset", "connection closed", "broken pipe",
		"connection refused", "timeout", "deadline exceeded",
		"network is unreachable",
	} {
		if strings.Contains(s, needle) {
			return true
		}
	}
	return false
}

// loginCandidates lists the combinations in the order they are tried. The
// first entry always reflects the account as configured, so a working account
// costs exactly one connection.
func loginCandidates(account Account, opts LoginOptions) []loginCandidate {
	primary := loginCandidate{
		server: account.IMAP, username: account.Username,
		mech: AuthMechanismAuto, kind: "primary",
	}
	out := []loginCandidate{primary}
	seen := map[string]bool{candidateKey(primary): true}
	add := func(c loginCandidate) {
		key := candidateKey(c)
		if key == "" || seen[key] {
			return
		}
		seen[key] = true
		out = append(out, c)
	}

	if opts.TryUsernames && !strings.EqualFold(account.Auth, "oauth2") {
		for _, username := range usernameVariants(account) {
			add(loginCandidate{server: account.IMAP, username: username, mech: AuthMechanismAuto, kind: "username"})
		}
	}

	// Explicit mechanisms come after the automatic attempt. They only run when
	// the failure looks like a mechanism problem; Login filters them. OAuth2
	// tokens must never be replayed through a password mechanism.
	if strings.EqualFold(account.Auth, "oauth2") {
		add(loginCandidate{server: account.IMAP, username: account.Username, mech: AuthMechanismXOAUTH2, kind: "mechanism"})
		add(loginCandidate{server: account.IMAP, username: account.Username, mech: AuthMechanismOAuthBearer, kind: "mechanism"})
	} else {
		add(loginCandidate{server: account.IMAP, username: account.Username, mech: AuthMechanismPlain, kind: "mechanism"})
		add(loginCandidate{server: account.IMAP, username: account.Username, mech: AuthMechanismLoginSASL, kind: "mechanism"})
		add(loginCandidate{server: account.IMAP, username: account.Username, mech: AuthMechanismLoginCommand, kind: "mechanism"})
		add(loginCandidate{server: account.IMAP, username: account.Username, mech: AuthMechanismCRAMMD5, kind: "mechanism"})
	}

	if alt, ok := alternateIMAPServer(account.IMAP); ok {
		add(loginCandidate{server: alt, username: account.Username, mech: AuthMechanismAuto, kind: "server"})
		for _, username := range usernameVariants(account) {
			add(loginCandidate{server: alt, username: username, mech: AuthMechanismAuto, kind: "server"})
		}
	}
	return out
}

func candidateKey(c loginCandidate) string {
	if strings.TrimSpace(c.server.Host) == "" {
		return ""
	}
	return fmt.Sprintf("%s|%d|%s|%s|%s", strings.ToLower(c.server.Host), c.server.Port, c.server.TLS, strings.ToLower(c.username), c.mech)
}

// usernameVariants returns the address forms Thunderbird tries: the local part
// first (many corporate servers key on it), then the full address.
func usernameVariants(account Account) []string {
	full := strings.TrimSpace(account.Email)
	if full == "" {
		full = strings.TrimSpace(account.Username)
	}
	local := ""
	if at := strings.LastIndex(full, "@"); at > 0 {
		local = full[:at]
	}
	var out []string
	if local != "" {
		out = append(out, local)
	}
	if full != "" && !strings.EqualFold(full, account.Username) {
		out = append(out, full)
	}
	return out
}

// alternateIMAPServer returns the other conventional TLS/port pair for the same
// host, never downgrading to an unencrypted connection.
func alternateIMAPServer(server Server) (Server, bool) {
	switch {
	case server.TLS == TLSSSL && server.Port == 993:
		return Server{Host: server.Host, Port: 143, TLS: TLSStartTLS}, true
	case server.TLS == TLSStartTLS && server.Port == 143:
		return Server{Host: server.Host, Port: 993, TLS: TLSSSL}, true
	case server.TLS == TLSNone && server.Port == 143:
		return Server{Host: server.Host, Port: 993, TLS: TLSSSL}, true
	}
	return Server{}, false
}

// sameServer reports whether two endpoints are the same host, port and TLS
// mode, so callers can tell a primary login from a fallback one.
func sameServer(a, b Server) bool {
	return strings.EqualFold(strings.TrimSpace(a.Host), strings.TrimSpace(b.Host)) &&
		a.Port == b.Port && a.TLS == b.TLS
}

// alignedSMTP keeps SMTP on the same TLS family as the IMAP endpoint when both
// point at the same host. A manual account that works on 143/STARTTLS usually
// wants 587/STARTTLS, not the default 465.
func alignedSMTP(account Account, imap Server) Server {
	smtp := account.SMTP
	if !strings.EqualFold(strings.TrimSpace(smtp.Host), strings.TrimSpace(imap.Host)) {
		return smtp
	}
	if smtp.TLS == imap.TLS && smtp.Port != 0 {
		return smtp
	}
	if imap.TLS == TLSStartTLS {
		return Server{Host: smtp.Host, Port: 587, TLS: TLSStartTLS}
	}
	return Server{Host: smtp.Host, Port: 465, TLS: TLSSSL}
}

func connectIMAP(ctx context.Context, account Account, candidate loginCandidate, secret string) (*Client, AuthMechanism, error) {
	options := &imapclient.Options{
		TLSConfig:   tlsConfigForHost(candidate.server.Host),
		WordDecoder: &mime.WordDecoder{CharsetReader: charset.Reader},
		Dialer:      &net.Dialer{Timeout: dialTimeoutForContext(ctx)},
	}
	conn, err := dialIMAP(ctx, candidate.server, options)
	if err != nil {
		return nil, "", err
	}
	if err := conn.WaitGreeting(); err != nil {
		_ = conn.Close()
		return nil, "", fmt.Errorf("mail: IMAP greeting from %s: %w", candidate.server.Address(), err)
	}

	mech := candidate.mech
	if mech == AuthMechanismAuto {
		mech = chooseAuthMechanism(account, conn.Caps())
	}
	if err := waitIMAPCommand(ctx, conn, func() error {
		return authenticateIMAP(conn, account.IMAP, candidate.username, secret, mech)
	}); err != nil {
		_ = conn.Close()
		return nil, mech, fmt.Errorf("mail: IMAP authentication for %s failed: %w", candidate.username, err)
	}

	if shouldSendIMAPID(account) {
		// NetEase servers reject SELECT with "Unsafe Login" until the client
		// identifies itself. The ID command is harmless on servers that
		// support it, and errors are deliberately ignored.
		_, _ = conn.ID(&imap.IDData{
			Name:    "AE Mail",
			Version: "1.0.0",
			OS:      runtime.GOOS,
			Vendor:  "AE Mail",
		}).Wait()
	}

	working := account
	working.Username = candidate.username
	working.IMAP = candidate.server
	return &Client{account: working, conn: conn, caps: conn.Caps()}, mech, nil
}

func dialIMAP(ctx context.Context, server Server, options *imapclient.Options) (*imapclient.Client, error) {
	address := net.JoinHostPort(server.Host, strconv.Itoa(server.Port))
	resultCh := make(chan dialIMAPResult, 1)
	go func() {
		var client *imapclient.Client
		var err error
		switch server.TLS {
		case TLSSSL:
			client, err = imapclient.DialTLS(address, options)
		case TLSStartTLS:
			client, err = imapclient.DialStartTLS(address, options)
		default:
			client, err = imapclient.DialInsecure(address, options)
		}
		resultCh <- dialIMAPResult{client: client, err: err}
	}()

	select {
	case result := <-resultCh:
		if result.err != nil {
			return nil, fmt.Errorf("mail: connect to IMAP %s: %w", address, result.err)
		}
		return result.client, nil
	case <-ctx.Done():
		go func() {
			if result := <-resultCh; result.client != nil {
				_ = result.client.Close()
			}
		}()
		return nil, ctx.Err()
	}
}

type dialIMAPResult struct {
	client *imapclient.Client
	err    error
}

// chooseAuthMechanism follows Thunderbird's "Normal password" autodetection:
// use the LOGIN command while the server allows it, because every such server
// implements it, and fall back to SASL PLAIN/LOGIN/CRAM-MD5 when the server
// advertises LOGINDISABLED. Challenge-response is preferred when LOGIN is not
// available and the server offers it.
func chooseAuthMechanism(account Account, caps imap.CapSet) AuthMechanism {
	if strings.EqualFold(account.Auth, "oauth2") {
		if caps.Has(imap.AuthCap("OAUTHBEARER")) && !caps.Has(imap.AuthCap("XOAUTH2")) {
			return AuthMechanismOAuthBearer
		}
		return AuthMechanismXOAUTH2
	}
	loginDisabled := caps.Has(imap.CapLoginDisabled)
	if !loginDisabled {
		return AuthMechanismLoginCommand
	}
	if caps.Has(imap.AuthCap("CRAM-MD5")) {
		return AuthMechanismCRAMMD5
	}
	if caps.Has(imap.AuthCap("PLAIN")) {
		return AuthMechanismPlain
	}
	if caps.Has(imap.AuthCap("LOGIN")) {
		return AuthMechanismLoginSASL
	}
	// The server forbids LOGIN and advertises nothing usable; PLAIN is the
	// only remaining standard mechanism.
	return AuthMechanismPlain
}

func authenticateIMAP(conn *imapclient.Client, server Server, username, secret string, mech AuthMechanism) error {
	switch mech {
	case AuthMechanismLoginCommand:
		return conn.Login(username, secret).Wait()
	case AuthMechanismPlain:
		return conn.Authenticate(sasl.NewPlainClient("", username, secret))
	case AuthMechanismLoginSASL:
		return conn.Authenticate(sasl.NewLoginClient(username, secret))
	case AuthMechanismCRAMMD5:
		return conn.Authenticate(&cramMD5Client{username: username, password: secret})
	case AuthMechanismXOAUTH2:
		return conn.Authenticate(&xoauth2SASLClient{username: username, token: secret})
	case AuthMechanismOAuthBearer:
		return conn.Authenticate(&oauthBearerSASLClient{username: username, token: secret, host: server.Host, port: server.Port})
	}
	return fmt.Errorf("mail: unsupported authentication mechanism %q", mech)
}

// cramMD5Client implements AUTHENTICATE CRAM-MD5, which go-sasl does not ship.
type cramMD5Client struct {
	username string
	password string
}

func (c *cramMD5Client) Start() (string, []byte, error) {
	return "CRAM-MD5", nil, nil
}

func (c *cramMD5Client) Next(challenge []byte) ([]byte, error) {
	mac := hmac.New(md5.New, []byte(c.password))
	_, _ = mac.Write(challenge)
	return []byte(c.username + " " + hex.EncodeToString(mac.Sum(nil))), nil
}

// isAuthError reports whether err is a server rejection of the credential or
// the authentication mechanism, as opposed to a network or TLS failure.
func isAuthError(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, ErrAuth) {
		return true
	}
	msg := strings.ToLower(err.Error())
	for _, marker := range []string{
		"authentication failed", "authenticationfailed", "invalid credentials",
		"invalid username or password", "username or password", "login failed",
		"login failure", "logon failed", "logon denied", "auth failed",
		"authenticate failed", "autherror", "auth error", "authentication error",
		"[alert]", "please log in", "web login required", "application-specific password",
		"basic authentication is disabled", "unsafe login", "login fail",
		"not authenticated", "auth=plain", "auth=login", "5.7.8", "5.7.1",
	} {
		if strings.Contains(msg, marker) {
			return true
		}
	}
	return false
}

// looksLikeMechanismError marks failures where the server understood the
// credential but rejected this authentication mechanism.
func looksLikeMechanismError(err error) bool {
	msg := strings.ToLower(err.Error())
	for _, marker := range []string{
		"login not supported", "login is disabled", "login disabled",
		"unknown command", "bad command", "invalid command", "protocol error",
		"authentication mechanism", "unsupported authentication", "mechanism not supported",
		"authenticate not supported", "auth mechanism", "command not supported",
	} {
		if strings.Contains(msg, marker) {
			return true
		}
	}
	return false
}

// looksLikeCredentialError marks the ordinary "wrong password" answer. It is
// what tells Login not to waste attempts on other mechanisms.
func looksLikeCredentialError(err error) bool {
	if !isAuthError(err) {
		return false
	}
	if looksLikeMechanismError(err) || isFatalAuthError(err) {
		return false
	}
	return true
}

// isFatalAuthError marks answers where more attempts would only risk a lockout.
func isFatalAuthError(err error) bool {
	msg := strings.ToLower(err.Error())
	for _, marker := range []string{
		"account is locked", "account locked", "account is disabled", "account disabled",
		"too many login failures", "too many failed", "too many attempts",
		"temporarily blocked", "rate limit", "rate-limit", "try again later",
		"exceeded the limit", "login limit", "suspended", "blocked for",
	} {
		if strings.Contains(msg, marker) {
			return true
		}
	}
	return false
}
