// Package oauth implements the OAuth 2.0 authorization code flow with PKCE
// for native desktop applications, following RFC 8252 and RFC 7636.
//
// SignIn listens on a random loopback port, opens the provider's
// authorization page in the user's default browser, and receives the
// authorization code on http://127.0.0.1:<port>. PKCE protects the code
// exchange, and the state parameter protects the callback against
// cross-site request forgery.
//
// The package never logs tokens. Callers are responsible for storing tokens
// securely, for example with Windows DPAPI or the Credential Manager.
package oauth

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Provider identifies a supported OAuth identity provider.
type Provider string

const (
	// Google is Google's OAuth 2.0 service.
	Google Provider = "google"
	// Microsoft is the Microsoft identity platform (Azure AD v2.0).
	Microsoft Provider = "microsoft"
)

const (
	googleAuthEndpoint  = "https://accounts.google.com/o/oauth2/v2/auth"
	googleTokenEndpoint = "https://oauth2.googleapis.com/token"

	microsoftAuthEndpoint  = "https://login.microsoftonline.com/common/oauth2/v2.0/authorize"
	microsoftTokenEndpoint = "https://login.microsoftonline.com/common/oauth2/v2.0/token"

	// callbackTimeout bounds how long SignIn waits for the browser to
	// deliver the authorization code.
	callbackTimeout = 5 * time.Minute

	// tokenHTTPTimeout bounds a single token endpoint request.
	tokenHTTPTimeout = 60 * time.Second

	// refreshWindow is how close to expiry a token may be before
	// ExpiresSoon reports true.
	refreshWindow = 5 * time.Minute
)

// ErrTimeout is returned when the browser does not deliver the
// authorization callback within the allowed time.
var ErrTimeout = errors.New("oauth: timed out waiting for browser sign-in")

// Config holds the settings for one OAuth client.
type Config struct {
	Provider     Provider
	ClientID     string
	ClientSecret string
	Scopes       []string

	// UserAgent overrides the User-Agent sent to the token endpoint. It is
	// normally empty; it matters when the client credentials belong to a
	// registered desktop application whose server-side policy looks at the
	// client identity, and it lets a drop-in client file impersonate one.
	UserAgent string

	// AuthEndpoint and TokenEndpoint optionally override the provider
	// defaults. They are intended for tests and for private deployments
	// such as national clouds. Leave them empty to use the standard
	// endpoints for Provider.
	AuthEndpoint  string
	TokenEndpoint string
}

// GoogleConfig returns a Config for a Google desktop client.
//
// Google treats the client secret embedded in installed applications as
// non-secret, but PKCE is still used. The https://mail.google.com/ scope is
// restricted: a published app needs Google OAuth verification (and usually
// a CASA security assessment) before non-test users can consent to it. An
// OAuth client left in "Testing" with the mailbox added as a test user works
// without verification, which is the supported zero-cost path for a personal
// build of a desktop client.
func GoogleConfig(clientID, clientSecret string) Config {
	return Config{
		Provider:     Google,
		ClientID:     clientID,
		ClientSecret: clientSecret,
		Scopes: []string{
			"https://mail.google.com/",
			"openid",
			"email",
		},
	}
}

// MicrosoftConfig returns a Config for a Microsoft public (native) client.
// Register the application as a mobile and desktop application and enable
// the http://localhost redirect URI. Public clients do not use a secret.
func MicrosoftConfig(clientID string) Config {
	return Config{
		Provider: Microsoft,
		ClientID: clientID,
		Scopes: []string{
			"https://outlook.office.com/IMAP.AccessAsUser.All",
			"https://outlook.office.com/SMTP.Send",
			"offline_access",
			"openid",
			"email",
		},
	}
}

// BuiltinMicrosoftClientID is the client ID of Microsoft's own Office
// desktop application. Microsoft publishes it in the identity-platform docs
// for the IMAP/SMTP OAuth samples, and it is a public native client: no
// secret is used, PKCE protects the flow, and it accepts the loopback
// redirect required by RFC 8252. AE Mail uses it as a built-in fallback so
// Outlook sign-in works without asking the user to register an Entra
// application; a user-supplied client ID always takes precedence.
const BuiltinMicrosoftClientID = "d3590ed6-52b3-4102-aeff-aad2292ab01c"

// MicrosoftBuiltinConfig returns a Config for the built-in Microsoft
// client. It has no secret; public clients must not send one.
func MicrosoftBuiltinConfig() Config {
	return MicrosoftConfig(BuiltinMicrosoftClientID)
}

// BuiltinGoogleClientID and BuiltinGoogleClientSecret are the Google desktop
// client credentials a build can embed, so Gmail sign-in works without the
// user pasting anything. Set them with
//
//	-ldflags "-X ae-mail/internal/oauth.BuiltinGoogleClientID=... -X ae-mail/internal/oauth.BuiltinGoogleClientSecret=..."
//
// or leave them empty and drop a google-oauth.json next to accounts.json.
// The secret of an installed application is not confidential; PKCE still
// protects the code exchange.
var (
	BuiltinGoogleClientID     string
	BuiltinGoogleClientSecret string
)

// ThunderbirdUA is the User-Agent Thunderbird sends. Some Google client
// registrations are bound to the application that owns them; a drop-in file
// can set this so token calls are consistent with the client identity.
const ThunderbirdUA = "Mozilla/5.0 (Windows NT 10.0; Win64; x64; rv:128.0) Gecko/20100101 Thunderbird/128.0"

// GoogleBuiltinConfig returns the embedded Gmail client when a build or the
// environment supplied one.
func GoogleBuiltinConfig() (Config, bool) {
	id := strings.TrimSpace(BuiltinGoogleClientID)
	secret := strings.TrimSpace(BuiltinGoogleClientSecret)
	if id == "" || secret == "" {
		return Config{}, false
	}
	return GoogleConfig(id, secret), true
}

// GoogleImpersonatingConfig returns a Gmail client that also presents the
// Thunderbird User-Agent, for a registration that expects its original
// desktop application.
func GoogleImpersonatingConfig(clientID, clientSecret string) Config {
	cfg := GoogleConfig(clientID, clientSecret)
	cfg.UserAgent = ThunderbirdUA
	return cfg
}

// Tokens is the result of a successful authorization code exchange or
// refresh.
type Tokens struct {
	AccessToken  string
	RefreshToken string
	TokenType    string
	Expiry       time.Time
	IDToken      string

	// Email is the address from the ID token claims (email, falling back
	// to preferred_username).
	Email string
	// Subject is the stable user identifier from the ID token "sub" claim.
	Subject string
}

// Valid reports whether the access token is present and has not expired.
// A zero Expiry means the provider did not state an expiry.
func (t *Tokens) Valid() bool {
	if t == nil || t.AccessToken == "" {
		return false
	}
	return t.Expiry.IsZero() || time.Now().Before(t.Expiry)
}

// ExpiresSoon reports whether the access token expires within the refresh
// window. Tokens with no known expiry never report ExpiresSoon.
func (t *Tokens) ExpiresSoon() bool {
	if t == nil || t.Expiry.IsZero() {
		return false
	}
	return time.Until(t.Expiry) <= refreshWindow
}

// SignIn runs the native-app authorization code flow with PKCE.
//
// It generates a state value and a PKCE verifier, listens on
// 127.0.0.1:0, builds the authorization URL, and calls openBrowser. It waits
// up to five minutes for the callback, validates the state, exchanges the
// code, and returns the tokens. The listener and its HTTP server are always
// closed before SignIn returns.
//
// prompt is the optional OAuth "prompt" parameter, for example "consent" or
// "select_account"; an empty string omits the parameter. Pass "consent" to
// force Google to issue a refresh token when the user has authorized the
// application before.
func SignIn(ctx context.Context, cfg Config, openBrowser func(url string) error, prompt string) (*Tokens, error) {
	if err := cfg.validate(); err != nil {
		return nil, err
	}
	if openBrowser == nil {
		return nil, errors.New("oauth: openBrowser is nil")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	state, err := newState()
	if err != nil {
		return nil, err
	}
	verifier, err := newCodeVerifier()
	if err != nil {
		return nil, err
	}

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, fmt.Errorf("oauth: listen on loopback: %w", err)
	}
	defer listener.Close()

	redirectURI := "http://" + listener.Addr().String()
	authURL, err := authorizationURL(cfg, redirectURI, state, codeChallengeS256(verifier), prompt)
	if err != nil {
		return nil, err
	}

	result := make(chan callbackResult, 1)
	server := &http.Server{
		Handler:           &callbackHandler{state: state, result: result},
		ReadHeaderTimeout: 10 * time.Second,
	}
	defer func() {
		// Shutdown lets the handler finish writing the response page;
		// Close then releases any connection that did not finish.
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = server.Shutdown(shutdownCtx)
		_ = server.Close()
	}()

	serveErr := make(chan error, 1)
	go func() {
		serveErr <- server.Serve(listener)
	}()

	if err := openBrowser(authURL); err != nil {
		return nil, fmt.Errorf("oauth: open browser: %w", err)
	}

	waitCtx, cancel := context.WithTimeout(ctx, callbackTimeout)
	defer cancel()

	var code string
	select {
	case res := <-result:
		if res.err != nil {
			return nil, res.err
		}
		code = res.code
	case err := <-serveErr:
		return nil, fmt.Errorf("oauth: callback server: %w", err)
	case <-waitCtx.Done():
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		return nil, fmt.Errorf("%w (after %s)", ErrTimeout, callbackTimeout)
	}

	return exchangeCode(ctx, cfg, code, redirectURI, verifier)
}

// Refresh exchanges a refresh token for a new access token. If the provider
// does not return a new refresh token (Microsoft commonly does not), the
// supplied refresh token is kept in the result. Email and Subject are filled
// only when the provider includes an ID token in the refresh response.
func Refresh(ctx context.Context, cfg Config, refreshToken string) (*Tokens, error) {
	if err := cfg.validate(); err != nil {
		return nil, err
	}
	if refreshToken == "" {
		return nil, errors.New("oauth: refresh token is empty")
	}

	form := url.Values{
		"grant_type":    {"refresh_token"},
		"refresh_token": {refreshToken},
		"client_id":     {cfg.ClientID},
	}
	if cfg.ClientSecret != "" {
		form.Set("client_secret", cfg.ClientSecret)
	}

	tokens, err := requestTokens(ctx, cfg, form)
	if err != nil {
		return nil, err
	}
	if tokens.RefreshToken == "" {
		tokens.RefreshToken = refreshToken
	}
	return tokens, nil
}

// validate checks the settings required by the protocol.
func (c Config) validate() error {
	if c.ClientID == "" {
		return errors.New("oauth: ClientID is empty")
	}
	_, _, err := c.endpoints()
	return err
}

// endpoints returns the authorization and token endpoints for the
// configured provider, honoring explicit overrides.
func (c Config) endpoints() (auth, token string, err error) {
	auth, token = c.AuthEndpoint, c.TokenEndpoint

	switch c.Provider {
	case Google:
		if auth == "" {
			auth = googleAuthEndpoint
		}
		if token == "" {
			token = googleTokenEndpoint
		}
	case Microsoft:
		if auth == "" {
			auth = microsoftAuthEndpoint
		}
		if token == "" {
			token = microsoftTokenEndpoint
		}
	default:
		if auth == "" || token == "" {
			return "", "", fmt.Errorf("oauth: unsupported provider %q", c.Provider)
		}
	}

	return auth, token, nil
}

// authorizationURL builds the URL the user's browser is sent to.
func authorizationURL(cfg Config, redirectURI, state, challenge, prompt string) (string, error) {
	authEndpoint, _, err := cfg.endpoints()
	if err != nil {
		return "", err
	}

	u, err := url.Parse(authEndpoint)
	if err != nil {
		return "", fmt.Errorf("oauth: invalid authorization endpoint: %w", err)
	}

	query := u.Query()
	query.Set("response_type", "code")
	query.Set("client_id", cfg.ClientID)
	query.Set("redirect_uri", redirectURI)
	if len(cfg.Scopes) > 0 {
		query.Set("scope", strings.Join(cfg.Scopes, " "))
	}
	query.Set("state", state)
	query.Set("code_challenge", challenge)
	query.Set("code_challenge_method", "S256")
	if cfg.Provider == Google {
		// access_type=offline is required for Google to return a
		// refresh token.
		query.Set("access_type", "offline")
	}
	if prompt != "" {
		query.Set("prompt", prompt)
	}
	u.RawQuery = query.Encode()
	return u.String(), nil
}

// exchangeCode redeems an authorization code at the token endpoint.
func exchangeCode(ctx context.Context, cfg Config, code, redirectURI, verifier string) (*Tokens, error) {
	form := url.Values{
		"grant_type":    {"authorization_code"},
		"code":          {code},
		"redirect_uri":  {redirectURI},
		"client_id":     {cfg.ClientID},
		"code_verifier": {verifier},
	}
	if cfg.ClientSecret != "" {
		form.Set("client_secret", cfg.ClientSecret)
	}
	return requestTokens(ctx, cfg, form)
}

// requestTokens posts a form to the token endpoint and converts the
// response. Error messages never include token values.
func requestTokens(ctx context.Context, cfg Config, form url.Values) (*Tokens, error) {
	_, tokenEndpoint, err := cfg.endpoints()
	if err != nil {
		return nil, err
	}

	requestCtx, cancel := context.WithTimeout(ctx, tokenHTTPTimeout)
	defer cancel()

	req, err := http.NewRequestWithContext(requestCtx, http.MethodPost, tokenEndpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, fmt.Errorf("oauth: build token request: %w", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	if cfg.UserAgent != "" {
		req.Header.Set("User-Agent", cfg.UserAgent)
	}

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("oauth: token request: %w", err)
	}
	defer resp.Body.Close()

	// Token responses are small; the limit protects against a hostile or
	// broken endpoint streaming unbounded data.
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, fmt.Errorf("oauth: read token response: %w", err)
	}

	var parsed tokenResponse
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, fmt.Errorf("oauth: decode token response (status %d): %w", resp.StatusCode, err)
	}

	if parsed.Error != "" {
		if parsed.ErrorDescription != "" {
			return nil, fmt.Errorf("oauth: token endpoint returned %q: %s", parsed.Error, parsed.ErrorDescription)
		}
		return nil, fmt.Errorf("oauth: token endpoint returned %q", parsed.Error)
	}
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		return nil, fmt.Errorf("oauth: token endpoint returned status %d", resp.StatusCode)
	}

	return parsed.tokens()
}

// tokenResponse mirrors the JSON body of the token endpoint.
type tokenResponse struct {
	AccessToken      string      `json:"access_token"`
	RefreshToken     string      `json:"refresh_token"`
	TokenType        string      `json:"token_type"`
	ExpiresIn        flexSeconds `json:"expires_in"`
	IDToken          string      `json:"id_token"`
	Error            string      `json:"error"`
	ErrorDescription string      `json:"error_description"`
}

// tokens validates the response and converts it to Tokens.
func (r tokenResponse) tokens() (*Tokens, error) {
	if r.AccessToken == "" {
		return nil, errors.New("oauth: token response is missing access_token")
	}

	tokens := &Tokens{
		AccessToken:  r.AccessToken,
		RefreshToken: r.RefreshToken,
		TokenType:    r.TokenType,
		IDToken:      r.IDToken,
	}
	if r.ExpiresIn > 0 {
		tokens.Expiry = time.Now().Add(r.ExpiresIn.Duration())
	}
	if r.IDToken != "" {
		claims, err := ParseIDTokenClaims(r.IDToken)
		if err != nil {
			return nil, fmt.Errorf("oauth: parse id_token: %w", err)
		}
		tokens.Email = claims.EmailAddress()
		tokens.Subject = claims.Subject
	}
	return tokens, nil
}

// flexSeconds accepts expires_in as either a JSON number or a JSON string,
// because providers are inconsistent about its encoding.
type flexSeconds int64

// UnmarshalJSON implements json.Unmarshaler.
func (s *flexSeconds) UnmarshalJSON(data []byte) error {
	text := strings.TrimSpace(string(data))
	text = strings.Trim(text, `"`)
	if text == "" || text == "null" {
		*s = 0
		return nil
	}
	n, err := strconv.ParseInt(text, 10, 64)
	if err != nil {
		return fmt.Errorf("invalid expires_in %q: %w", text, err)
	}
	*s = flexSeconds(n)
	return nil
}

// Duration converts seconds to a time.Duration.
func (s flexSeconds) Duration() time.Duration {
	return time.Duration(s) * time.Second
}

// callbackResult is what the HTTP handler reports to SignIn.
type callbackResult struct {
	code string
	err  error
}

// callbackHandler serves the single loopback callback.
type callbackHandler struct {
	state  string
	result chan<- callbackResult
}

// ServeHTTP handles the authorization server's redirect. Requests with a
// wrong state are answered with an error page but do not end the flow, so a
// stray request cannot deny the legitimate sign-in.
func (h *callbackHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	query := r.URL.Query()
	if !stateMatches(query.Get("state"), h.state) {
		writePage(w, http.StatusBadRequest, "Sign-in failed",
			"The sign-in response did not pass validation. You can return to AE Mail and try again.")
		return
	}

	if providerError := query.Get("error"); providerError != "" {
		message := providerError
		if description := query.Get("error_description"); description != "" {
			message = providerError + ": " + description
		}
		writePage(w, http.StatusBadRequest, "Sign-in failed",
			"Sign-in was not completed. You can return to AE Mail and try again.")
		h.send(callbackResult{err: fmt.Errorf("oauth: authorization failed: %s", message)})
		return
	}

	code := query.Get("code")
	if code == "" {
		writePage(w, http.StatusBadRequest, "Sign-in failed",
			"The sign-in response did not include an authorization code. You can return to AE Mail and try again.")
		h.send(callbackResult{err: errors.New("oauth: callback did not include an authorization code")})
		return
	}

	writePage(w, http.StatusOK, "Sign-in complete",
		"You can return to AE Mail and close this window.")
	h.send(callbackResult{code: code})
}

// send delivers a result without ever blocking the HTTP handler.
func (h *callbackHandler) send(res callbackResult) {
	select {
	case h.result <- res:
	default:
	}
}

// stateMatches compares the received and expected state in constant time.
func stateMatches(got, want string) bool {
	if len(got) != len(want) || want == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(got), []byte(want)) == 1
}

// writePage writes a small self-contained HTML page. It contains no
// authorization codes, state values, or tokens.
func writePage(w http.ResponseWriter, status int, title, message string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(status)
	_, _ = fmt.Fprintf(w, responsePageHTML, html.EscapeString(title), html.EscapeString(title), html.EscapeString(message))
}

const responsePageHTML = `<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>%s</title>
<style>
body { margin: 0; font-family: system-ui, -apple-system, "Segoe UI", sans-serif; background: #f4f5f7; color: #1c1f23; }
main { max-width: 430px; margin: 18vh auto; padding: 32px; background: #fff; border-radius: 12px; box-shadow: 0 8px 30px rgba(0, 0, 0, .08); text-align: center; }
h1 { font-size: 22px; margin: 0 0 12px; }
p { margin: 0; color: #5c636b; line-height: 1.5; }
</style>
</head>
<body>
<main>
<h1>%s</h1>
<p>%s</p>
</main>
</body>
</html>
`
