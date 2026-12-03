package mail

import (
	"bufio"
	"context"
	"errors"
	"crypto/hmac"
	"crypto/md5"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"net"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/emersion/go-imap/v2"
)

// fakeIMAP is a small IMAP server that speaks just enough of LOGIN,
// AUTHENTICATE PLAIN/LOGIN/CRAM-MD5 and LOGOUT for the sign-in tests.
type fakeIMAP struct {
	caps           string
	allowLogin     bool
	allowPlain     bool
	allowSASLLogin bool
	cramChallenge  string
	accept         func(username, password string) bool
	attempts       int32
}

func (f *fakeIMAP) start(t *testing.T) (Account, func()) {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			go f.serve(conn)
		}
	}()
	address := listener.Addr().(*net.TCPAddr)
	account := Account{
		Email:    "alice@example.com",
		Username: "alice@example.com",
		Provider: "custom",
		Auth:     "password",
		IMAP:     Server{Host: address.IP.String(), Port: address.Port, TLS: TLSNone},
		SMTP:     Server{Host: address.IP.String(), Port: address.Port, TLS: TLSNone},
	}
	return account, func() { _ = listener.Close() }
}

func (f *fakeIMAP) serve(conn net.Conn) {
	defer conn.Close()
	writeLine := func(format string, args ...any) {
		_, _ = fmt.Fprintf(conn, format+"\r\n", args...)
	}
	writeLine("* OK [CAPABILITY %s] fake IMAP ready", f.caps)

	reader := bufio.NewReader(conn)
	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			return
		}
		line = strings.TrimRight(line, "\r\n")
		parts := strings.SplitN(line, " ", 2)
		if len(parts) < 2 {
			continue
		}
		tag, rest := parts[0], parts[1]
		upper := strings.ToUpper(rest)

		switch {
		case strings.HasPrefix(upper, "CAPABILITY"):
			writeLine("* CAPABILITY %s", f.caps)
			writeLine("%s OK CAPABILITY completed", tag)
		case strings.HasPrefix(upper, "LOGIN "):
			fields := imapFields(rest)
			if !f.allowLogin {
				writeLine("%s NO [PRIVACYREQUIRED] LOGIN is disabled", tag)
				continue
			}
			atomic.AddInt32(&f.attempts, 1)
			if len(fields) == 3 && f.check(fields[1], fields[2]) {
				writeLine("%s OK LOGIN completed", tag)
			} else {
				writeLine("%s NO [AUTHENTICATIONFAILED] invalid credentials", tag)
			}
		case strings.HasPrefix(upper, "AUTHENTICATE PLAIN"):
			if !f.allowPlain {
				writeLine("%s NO unsupported authentication mechanism", tag)
				continue
			}
			writeLine("+ ")
			payload, err := reader.ReadString('\n')
			if err != nil {
				return
			}
			decoded, err := base64.StdEncoding.DecodeString(strings.TrimSpace(payload))
			if err != nil {
				writeLine("%s BAD invalid base64", tag)
				continue
			}
			fields := strings.Split(string(decoded), "\x00")
			atomic.AddInt32(&f.attempts, 1)
			if len(fields) == 3 && f.check(fields[1], fields[2]) {
				writeLine("%s OK AUTHENTICATE completed", tag)
			} else {
				writeLine("%s NO [AUTHENTICATIONFAILED] invalid credentials", tag)
			}
		case strings.HasPrefix(upper, "AUTHENTICATE CRAM-MD5"):
			challenge := f.cramChallenge
			if challenge == "" {
				challenge = "<1234.5678@example.com>"
			}
			writeLine("+ %s", base64.StdEncoding.EncodeToString([]byte(challenge)))
			payload, err := reader.ReadString('\n')
			if err != nil {
				return
			}
			decoded, err := base64.StdEncoding.DecodeString(strings.TrimSpace(payload))
			if err != nil {
				writeLine("%s BAD invalid base64", tag)
				continue
			}
			user, digest, _ := strings.Cut(string(decoded), " ")
			mac := hmac.New(md5.New, []byte("secret"))
			_, _ = mac.Write([]byte(challenge))
			atomic.AddInt32(&f.attempts, 1)
			if user == "alice" && digest == hex.EncodeToString(mac.Sum(nil)) {
				writeLine("%s OK AUTHENTICATE completed", tag)
			} else {
				writeLine("%s NO [AUTHENTICATIONFAILED] invalid credentials", tag)
			}
		case strings.HasPrefix(upper, "ID "):
			writeLine("* ID NIL")
			writeLine("%s OK ID completed", tag)
		case strings.HasPrefix(upper, "LOGOUT"):
			writeLine("* BYE logging out")
			writeLine("%s OK LOGOUT completed", tag)
			return
		default:
			writeLine("%s BAD unknown command", tag)
		}
	}
}

func (f *fakeIMAP) check(username, password string) bool {
	if f.accept != nil {
		return f.accept(username, password)
	}
	return (username == "alice" || username == "alice@example.com") && password == "secret"
}

// imapFields splits an IMAP argument list, honouring quoted strings.
func imapFields(s string) []string {
	var out []string
	var current strings.Builder
	quoted, escaped := false, false
	for _, r := range s {
		switch {
		case escaped:
			current.WriteRune(r)
			escaped = false
		case r == '\\' && quoted:
			escaped = true
		case r == '"':
			quoted = !quoted
		case r == ' ' && !quoted:
			if current.Len() > 0 {
				out = append(out, current.String())
				current.Reset()
			}
		default:
			current.WriteRune(r)
		}
	}
	if current.Len() > 0 {
		out = append(out, current.String())
	}
	return out
}

func TestLoginFallsBackToLocalPart(t *testing.T) {
	server := &fakeIMAP{
		caps:       "IMAP4rev1 AUTH=PLAIN",
		allowLogin: true,
		accept: func(username, password string) bool {
			return username == "alice" && password == "secret"
		},
	}
	account, cleanup := server.start(t)
	defer cleanup()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	result, err := Login(ctx, account, "secret", DefaultLoginOptions())
	if err != nil {
		t.Fatalf("Login() error = %v", err)
	}
	defer result.Client.Close()
	if result.Account.Username != "alice" {
		t.Fatalf("working username = %q, want alice", result.Account.Username)
	}
	if len(result.Attempts) != 1 {
		t.Fatalf("attempts = %d, want 1 failed full-address attempt", len(result.Attempts))
	}
}

func TestLoginUsesSASLWhenLoginDisabled(t *testing.T) {
	server := &fakeIMAP{
		caps:       "IMAP4rev1 LOGINDISABLED AUTH=PLAIN",
		allowLogin: false,
		allowPlain: true,
	}
	account, cleanup := server.start(t)
	defer cleanup()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	result, err := Login(ctx, account, "secret", DefaultLoginOptions())
	if err != nil {
		t.Fatalf("Login() error = %v", err)
	}
	defer result.Client.Close()
	if result.Mechanism != AuthMechanismPlain {
		t.Fatalf("mechanism = %q, want %q", result.Mechanism, AuthMechanismPlain)
	}
}

func TestLoginDoesNotTryMechanismsAfterBadPassword(t *testing.T) {
	server := &fakeIMAP{
		caps:       "IMAP4rev1 AUTH=PLAIN",
		allowLogin: true,
		allowPlain: true,
		accept:     func(string, string) bool { return false },
	}
	account, cleanup := server.start(t)
	defer cleanup()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_, err := Login(ctx, account, "wrong", DefaultLoginOptions())
	if err == nil {
		t.Fatal("Login() error = nil, want failure")
	}
	if !isAuthError(err) {
		t.Fatalf("error = %v, want ErrAuth", err)
	}
	// Primary address and its local part; no mechanism retries after a clear
	// credential rejection, so the account is not locked.
	if got := atomic.LoadInt32(&server.attempts); got != 2 {
		t.Fatalf("authentication attempts = %d, want 2", got)
	}
}

func TestLoginStopsWhenAccountLocked(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer listener.Close()
	var attempts int32
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			go func(conn net.Conn) {
				defer conn.Close()
				_, _ = fmt.Fprintf(conn, "* OK [CAPABILITY IMAP4rev1] ready\r\n")
				reader := bufio.NewReader(conn)
				for {
					line, err := reader.ReadString('\n')
					if err != nil {
						return
					}
					parts := strings.SplitN(strings.TrimRight(line, "\r\n"), " ", 2)
					if len(parts) < 2 {
						continue
					}
					if strings.HasPrefix(strings.ToUpper(parts[1]), "LOGIN") {
						atomic.AddInt32(&attempts, 1)
						_, _ = fmt.Fprintf(conn, "%s NO account is locked\r\n", parts[0])
						continue
					}
					_, _ = fmt.Fprintf(conn, "%s OK done\r\n", parts[0])
				}
			}(conn)
		}
	}()
	address := listener.Addr().(*net.TCPAddr)
	account := Account{
		Email: "alice@example.com", Username: "alice@example.com", Auth: "password",
		IMAP: Server{Host: address.IP.String(), Port: address.Port, TLS: TLSNone},
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_, err = Login(ctx, account, "secret", DefaultLoginOptions())
	if err == nil {
		t.Fatal("Login() error = nil, want failure")
	}
	if got := atomic.LoadInt32(&attempts); got != 1 {
		t.Fatalf("authentication attempts = %d, want 1", got)
	}
}

func TestChooseAuthMechanism(t *testing.T) {
	password := Account{Auth: "password"}
	cases := []struct {
		name string
		caps string
		want AuthMechanism
	}{
		{"login allowed", "IMAP4rev1 AUTH=PLAIN", AuthMechanismLoginCommand},
		{"login disabled plain", "IMAP4rev1 LOGINDISABLED AUTH=PLAIN", AuthMechanismPlain},
		{"login disabled cram", "IMAP4rev1 LOGINDISABLED AUTH=CRAM-MD5 AUTH=PLAIN", AuthMechanismCRAMMD5},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			caps := parseCapsForTest(tc.caps)
			if got := chooseAuthMechanism(password, caps); got != tc.want {
				t.Fatalf("chooseAuthMechanism() = %q, want %q", got, tc.want)
			}
		})
	}
}

func parseCapsForTest(raw string) imap.CapSet {
	caps := imap.CapSet{}
	for _, part := range strings.Fields(raw) {
		caps[imap.Cap(strings.ToUpper(part))] = struct{}{}
	}
	return caps
}

func TestUsernameVariants(t *testing.T) {
	account := Account{Email: "Alice@Example.com", Username: "Alice@Example.com"}
	got := usernameVariants(account)
	if len(got) != 1 || got[0] != "Alice" {
		t.Fatalf("usernameVariants() = %v, want [Alice]", got)
	}
}

func TestAlternateIMAPServer(t *testing.T) {
	cases := []struct {
		in     Server
		want   Server
		wantOK bool
	}{
		{Server{Host: "mail.example.com", Port: 993, TLS: TLSSSL}, Server{Host: "mail.example.com", Port: 143, TLS: TLSStartTLS}, true},
		{Server{Host: "mail.example.com", Port: 143, TLS: TLSStartTLS}, Server{Host: "mail.example.com", Port: 993, TLS: TLSSSL}, true},
		{Server{Host: "mail.example.com", Port: 143, TLS: TLSNone}, Server{Host: "mail.example.com", Port: 993, TLS: TLSSSL}, true},
		{Server{Host: "mail.example.com", Port: 993, TLS: TLSStartTLS}, Server{}, false},
	}
	for _, tc := range cases {
		got, ok := alternateIMAPServer(tc.in)
		if ok != tc.wantOK || got != tc.want {
			t.Fatalf("alternateIMAPServer(%+v) = %+v, %v; want %+v, %v", tc.in, got, ok, tc.want, tc.wantOK)
		}
	}
}
func TestAlignedSMTPFallback(t *testing.T) {
	account := Account{
		IMAP: Server{Host: "mail.example.com", Port: 993, TLS: TLSSSL},
		SMTP: Server{Host: "mail.example.com", Port: 587, TLS: TLSStartTLS},
	}
	alt := Server{Host: "mail.example.com", Port: 143, TLS: TLSStartTLS}
	want := Server{Host: "mail.example.com", Port: 587, TLS: TLSStartTLS}
	if got := alignedSMTP(account, alt); got != want {
		t.Fatalf("alignedSMTP(fallback) = %+v, want %+v", got, want)
	}
}

func TestAlignedSMTPOnSSLFallback(t *testing.T) {
	account := Account{
		IMAP: Server{Host: "mail.example.com", Port: 143, TLS: TLSStartTLS},
		SMTP: Server{Host: "mail.example.com", Port: 587, TLS: TLSStartTLS},
	}
	alt := Server{Host: "mail.example.com", Port: 993, TLS: TLSSSL}
	want := Server{Host: "mail.example.com", Port: 465, TLS: TLSSSL}
	if got := alignedSMTP(account, alt); got != want {
		t.Fatalf("alignedSMTP(ssl fallback) = %+v, want %+v", got, want)
	}
}
func TestLoginPreservesExplicitSMTPConfig(t *testing.T) {
	server := &fakeIMAP{
		caps:       "IMAP4rev1 AUTH=PLAIN",
		allowLogin: true,
		accept: func(username, password string) bool {
			return username == "alice@example.com" && password == "secret"
		},
	}
	account, stop := server.start(t)
	defer stop()
	account.SMTP = Server{Host: account.IMAP.Host, Port: 2587, TLS: TLSStartTLS}

	result, err := Login(context.Background(), account, "secret", DefaultLoginOptions())
	if err != nil {
		t.Fatalf("Login: %v", err)
	}
	defer result.Client.Close()
	if result.Account.SMTP != account.SMTP {
		t.Fatalf("SMTP = %+v, want the explicit %+v", result.Account.SMTP, account.SMTP)
	}
}
func TestLoginCandidatesForOAuthUseOnlyOAuthMechanisms(t *testing.T) {
	account := Account{
		Email:    "alice@example.com",
		Username: "alice@example.com",
		Auth:     "oauth2",
		IMAP:     Server{Host: "imap.example.com", Port: 993, TLS: TLSSSL},
	}
	for _, candidate := range loginCandidates(account, DefaultLoginOptions()) {
		if candidate.kind == "username" {
			t.Fatalf("OAuth candidates include a username variant: %+v", candidate)
		}
		if candidate.kind == "mechanism" &&
			candidate.mech != AuthMechanismXOAUTH2 && candidate.mech != AuthMechanismOAuthBearer {
			t.Fatalf("OAuth candidates include password mechanism %q", candidate.mech)
		}
	}
}

func TestIsTransientConnectError(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want bool
	}{
		{"nil", nil, false},
		{"auth failure", fmt.Errorf("%w: invalid credentials", ErrAuth), false},
		{"eof while connecting", fmt.Errorf("mail: connect to IMAP mail.example.com:993: EOF"), true},
		{"unexpected eof", errors.New("unexpected EOF"), true},
		{"deadline", context.DeadlineExceeded, true},
		{"connection refused", errors.New("dial tcp: connect: connection refused"), true},
		{"server said no", errors.New("mail: list folders: BAD command"), false},
	}
	for _, c := range cases {
		if got := isTransientConnectError(c.err); got != c.want {
			t.Errorf("%s: isTransientConnectError(%v) = %v, want %v", c.name, c.err, got, c.want)
		}
	}
}
