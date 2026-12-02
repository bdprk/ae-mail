package oauth

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestGoogleConfig(t *testing.T) {
	cfg := GoogleConfig("client-id", "client-secret")

	if cfg.Provider != Google {
		t.Errorf("Provider = %q, want %q", cfg.Provider, Google)
	}
	if cfg.ClientID != "client-id" {
		t.Errorf("ClientID = %q, want %q", cfg.ClientID, "client-id")
	}
	if cfg.ClientSecret != "client-secret" {
		t.Errorf("ClientSecret = %q, want %q", cfg.ClientSecret, "client-secret")
	}
	wantScopes := []string{"https://mail.google.com/", "openid", "email"}
	if !equalStrings(cfg.Scopes, wantScopes) {
		t.Errorf("Scopes = %v, want %v", cfg.Scopes, wantScopes)
	}

	auth, token, err := cfg.endpoints()
	if err != nil {
		t.Fatalf("endpoints() error = %v", err)
	}
	if auth != "https://accounts.google.com/o/oauth2/v2/auth" {
		t.Errorf("auth endpoint = %q", auth)
	}
	if token != "https://oauth2.googleapis.com/token" {
		t.Errorf("token endpoint = %q", token)
	}
}

func TestMicrosoftConfig(t *testing.T) {
	cfg := MicrosoftConfig("client-id")

	if cfg.Provider != Microsoft {
		t.Errorf("Provider = %q, want %q", cfg.Provider, Microsoft)
	}
	if cfg.ClientSecret != "" {
		t.Errorf("ClientSecret = %q, want empty", cfg.ClientSecret)
	}
	wantScopes := []string{
		"https://outlook.office.com/IMAP.AccessAsUser.All",
		"https://outlook.office.com/SMTP.Send",
		"offline_access",
		"openid",
		"email",
	}
	if !equalStrings(cfg.Scopes, wantScopes) {
		t.Errorf("Scopes = %v, want %v", cfg.Scopes, wantScopes)
	}

	auth, token, err := cfg.endpoints()
	if err != nil {
		t.Fatalf("endpoints() error = %v", err)
	}
	if auth != "https://login.microsoftonline.com/common/oauth2/v2.0/authorize" {
		t.Errorf("auth endpoint = %q", auth)
	}
	if token != "https://login.microsoftonline.com/common/oauth2/v2.0/token" {
		t.Errorf("token endpoint = %q", token)
	}
}

func TestAuthorizationURL(t *testing.T) {
	cfg := GoogleConfig("client-id", "client-secret")

	raw, err := authorizationURL(cfg, "http://127.0.0.1:43210", "state-value", "challenge-value", "consent")
	if err != nil {
		t.Fatalf("authorizationURL() error = %v", err)
	}

	u, err := url.Parse(raw)
	if err != nil {
		t.Fatalf("parse URL: %v", err)
	}
	if u.Scheme != "https" || u.Host != "accounts.google.com" || u.Path != "/o/oauth2/v2/auth" {
		t.Fatalf("authorization endpoint = %s://%s%s", u.Scheme, u.Host, u.Path)
	}

	query := u.Query()
	checks := map[string]string{
		"response_type":         "code",
		"client_id":             "client-id",
		"redirect_uri":          "http://127.0.0.1:43210",
		"scope":                 strings.Join(cfg.Scopes, " "),
		"state":                 "state-value",
		"code_challenge":        "challenge-value",
		"code_challenge_method": "S256",
		"access_type":           "offline",
		"prompt":                "consent",
	}
	for key, want := range checks {
		if got := query.Get(key); got != want {
			t.Errorf("query %q = %q, want %q", key, got, want)
		}
	}

	// An empty prompt must omit the parameter entirely.
	raw, err = authorizationURL(cfg, "http://127.0.0.1:43210", "state-value", "challenge-value", "")
	if err != nil {
		t.Fatalf("authorizationURL() error = %v", err)
	}
	u, err = url.Parse(raw)
	if err != nil {
		t.Fatalf("parse URL: %v", err)
	}
	if _, present := u.Query()["prompt"]; present {
		t.Error("empty prompt should be omitted from the authorization URL")
	}
}

func TestAuthorizationURLMicrosoft(t *testing.T) {
	cfg := MicrosoftConfig("client-id")

	raw, err := authorizationURL(cfg, "http://127.0.0.1:9999", "state", "challenge", "")
	if err != nil {
		t.Fatalf("authorizationURL() error = %v", err)
	}
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatalf("parse URL: %v", err)
	}
	if u.Host != "login.microsoftonline.com" {
		t.Errorf("host = %q", u.Host)
	}
	if u.Query().Get("access_type") != "" {
		t.Error("Microsoft authorization URL must not include Google's access_type parameter")
	}
	if got := u.Query().Get("scope"); got != strings.Join(cfg.Scopes, " ") {
		t.Errorf("scope = %q, want %q", got, strings.Join(cfg.Scopes, " "))
	}
}

func TestAuthorizationURLOverride(t *testing.T) {
	cfg := MicrosoftConfig("client-id")
	cfg.AuthEndpoint = "https://login.example.com/tenant/oauth2/authorize?foo=bar"

	raw, err := authorizationURL(cfg, "http://127.0.0.1:9999", "state", "challenge", "")
	if err != nil {
		t.Fatalf("authorizationURL() error = %v", err)
	}
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatalf("parse URL: %v", err)
	}
	if u.Host != "login.example.com" || u.Path != "/tenant/oauth2/authorize" {
		t.Errorf("authorization endpoint = %s%s", u.Host, u.Path)
	}
	if got := u.Query().Get("foo"); got != "bar" {
		t.Errorf("existing query parameter foo = %q, want bar", got)
	}
	if got := u.Query().Get("response_type"); got != "code" {
		t.Errorf("response_type = %q, want code", got)
	}
}

func TestCallbackHandlerStateValidation(t *testing.T) {
	result := make(chan callbackResult, 1)
	handler := &callbackHandler{state: "expected-state", result: result}

	// A wrong state must be rejected without completing the flow.
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/?code=evil-code&state=wrong-state", nil)
	handler.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusBadRequest {
		t.Errorf("wrong-state status = %d, want %d", recorder.Code, http.StatusBadRequest)
	}
	select {
	case res := <-result:
		t.Fatalf("wrong-state callback delivered a result: %+v", res)
	default:
	}

	// A missing state must be rejected too.
	recorder = httptest.NewRecorder()
	request = httptest.NewRequest(http.MethodGet, "/?code=evil-code", nil)
	handler.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusBadRequest {
		t.Errorf("missing-state status = %d, want %d", recorder.Code, http.StatusBadRequest)
	}
	select {
	case res := <-result:
		t.Fatalf("missing-state callback delivered a result: %+v", res)
	default:
	}

	// The matching state completes the flow and the page has no secrets.
	recorder = httptest.NewRecorder()
	request = httptest.NewRequest(http.MethodGet, "/?code=good-code&state=expected-state", nil)
	handler.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusOK {
		t.Fatalf("valid callback status = %d, want %d", recorder.Code, http.StatusOK)
	}
	body := recorder.Body.String()
	if !strings.Contains(body, "return to AE Mail") {
		t.Errorf("response page = %q, want a message telling the user to return to the app", body)
	}
	if strings.Contains(body, "good-code") || strings.Contains(body, "expected-state") {
		t.Error("response page leaks the authorization code or state")
	}

	select {
	case res := <-result:
		if res.err != nil {
			t.Fatalf("valid callback error = %v", res.err)
		}
		if res.code != "good-code" {
			t.Errorf("callback code = %q, want %q", res.code, "good-code")
		}
	default:
		t.Fatal("valid callback did not deliver a result")
	}
}

func TestCallbackHandlerProviderError(t *testing.T) {
	result := make(chan callbackResult, 1)
	handler := &callbackHandler{state: "expected-state", result: result}

	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/?error=access_denied&error_description=User+denied+access&state=expected-state", nil)
	handler.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want %d", recorder.Code, http.StatusBadRequest)
	}
	res := <-result
	if res.err == nil || !strings.Contains(res.err.Error(), "access_denied") {
		t.Fatalf("error = %v, want an authorization error", res.err)
	}
}

func TestTokenResponseParsing(t *testing.T) {
	idToken := testIDToken(t, map[string]any{
		"email": "person@example.com",
		"sub":   "subject-123",
	})

	body := fmt.Sprintf(`{
		"access_token": "access-value",
		"refresh_token": "refresh-value",
		"token_type": "Bearer",
		"expires_in": 3600,
		"id_token": %q
	}`, idToken)

	var parsed tokenResponse
	if err := json.Unmarshal([]byte(body), &parsed); err != nil {
		t.Fatalf("unmarshal token response: %v", err)
	}

	tokens, err := parsed.tokens()
	if err != nil {
		t.Fatalf("tokens() error = %v", err)
	}
	if tokens.AccessToken != "access-value" {
		t.Errorf("AccessToken = %q", tokens.AccessToken)
	}
	if tokens.RefreshToken != "refresh-value" {
		t.Errorf("RefreshToken = %q", tokens.RefreshToken)
	}
	if tokens.TokenType != "Bearer" {
		t.Errorf("TokenType = %q", tokens.TokenType)
	}
	if tokens.IDToken != idToken {
		t.Errorf("IDToken = %q", tokens.IDToken)
	}
	if tokens.Email != "person@example.com" {
		t.Errorf("Email = %q", tokens.Email)
	}
	if tokens.Subject != "subject-123" {
		t.Errorf("Subject = %q", tokens.Subject)
	}
	remaining := time.Until(tokens.Expiry)
	if remaining < 59*time.Minute || remaining > 61*time.Minute {
		t.Errorf("Expiry is %v away, want about one hour", remaining)
	}
	if !tokens.Valid() {
		t.Error("Valid() = false for a fresh token")
	}
	if tokens.ExpiresSoon() {
		t.Error("ExpiresSoon() = true for a freshly issued one-hour token")
	}
}

func TestTokenResponseStringExpiresIn(t *testing.T) {
	var parsed tokenResponse
	if err := json.Unmarshal([]byte(`{"access_token":"a","token_type":"Bearer","expires_in":"120"}`), &parsed); err != nil {
		t.Fatalf("unmarshal token response: %v", err)
	}
	if got := parsed.ExpiresIn.Duration(); got != 120*time.Second {
		t.Errorf("expires_in duration = %v, want %v", got, 120*time.Second)
	}

	if err := json.Unmarshal([]byte(`{"access_token":"a","expires_in":null}`), &parsed); err != nil {
		t.Fatalf("unmarshal null expires_in: %v", err)
	}
	if got := parsed.ExpiresIn.Duration(); got != 0 {
		t.Errorf("null expires_in duration = %v, want 0", got)
	}
}

func TestTokenResponseMissingAccessToken(t *testing.T) {
	var parsed tokenResponse
	if err := json.Unmarshal([]byte(`{"token_type":"Bearer","expires_in":3600}`), &parsed); err != nil {
		t.Fatalf("unmarshal token response: %v", err)
	}
	if _, err := parsed.tokens(); err == nil {
		t.Fatal("tokens() error = nil, want an error for a missing access token")
	}
}

func TestTokensValidity(t *testing.T) {
	tests := []struct {
		name      string
		tokens    *Tokens
		wantValid bool
		wantSoon  bool
	}{
		{
			name:      "fresh token",
			tokens:    &Tokens{AccessToken: "a", Expiry: time.Now().Add(time.Hour)},
			wantValid: true,
		},
		{
			name:      "expiring within the refresh window",
			tokens:    &Tokens{AccessToken: "a", Expiry: time.Now().Add(time.Minute)},
			wantValid: true,
			wantSoon:  true,
		},
		{
			name:      "expired",
			tokens:    &Tokens{AccessToken: "a", Expiry: time.Now().Add(-time.Minute)},
			wantValid: false,
			wantSoon:  true,
		},
		{
			name:      "no expiry",
			tokens:    &Tokens{AccessToken: "a"},
			wantValid: true,
		},
		{
			name:   "empty access token",
			tokens: &Tokens{Expiry: time.Now().Add(time.Hour)},
		},
		{
			name: "nil receiver",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := test.tokens.Valid(); got != test.wantValid {
				t.Errorf("Valid() = %v, want %v", got, test.wantValid)
			}
			if got := test.tokens.ExpiresSoon(); got != test.wantSoon {
				t.Errorf("ExpiresSoon() = %v, want %v", got, test.wantSoon)
			}
		})
	}
}

func TestSignInLoopbackFlow(t *testing.T) {
	const authorizationCode = "test-authorization-code"
	idToken := testIDToken(t, map[string]any{
		"email":              "person@example.com",
		"preferred_username": "person@example.com",
		"sub":                "subject-123",
	})

	formCh := make(chan url.Values, 1)
	tokenServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			http.Error(w, "bad form", http.StatusBadRequest)
			return
		}
		formCh <- r.PostForm.Clone()

		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprintf(w, `{"access_token":"access-value","refresh_token":"refresh-value","token_type":"Bearer","expires_in":3600,"id_token":%q}`, idToken)
	}))
	defer tokenServer.Close()

	cfg := GoogleConfig("client-id", "client-secret")
	cfg.TokenEndpoint = tokenServer.URL

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	var authURL *url.URL
	var redirectURI string
	openBrowser := func(rawURL string) error {
		u, err := url.Parse(rawURL)
		if err != nil {
			return err
		}
		authURL = u
		redirectURI = u.Query().Get("redirect_uri")
		state := u.Query().Get("state")

		// A stray callback with a wrong state must be rejected and must
		// not end the legitimate flow.
		resp, err := http.Get(redirectURI + "?code=attacker-code&state=wrong-state")
		if err != nil {
			return err
		}
		_, _ = io.Copy(io.Discard, resp.Body)
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusBadRequest {
			return fmt.Errorf("wrong-state callback status = %d, want %d", resp.StatusCode, http.StatusBadRequest)
		}

		// Simulate the browser following the provider's redirect.
		resp, err = http.Get(redirectURI + "?code=" + url.QueryEscape(authorizationCode) + "&state=" + url.QueryEscape(state))
		if err != nil {
			return err
		}
		body, readErr := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if readErr != nil {
			return readErr
		}
		if resp.StatusCode != http.StatusOK {
			return fmt.Errorf("callback status = %d, want %d", resp.StatusCode, http.StatusOK)
		}
		if !strings.Contains(string(body), "return to AE Mail") {
			return fmt.Errorf("callback page does not mention returning to the app")
		}
		return nil
	}

	tokens, err := SignIn(ctx, cfg, openBrowser, "consent")
	if err != nil {
		t.Fatalf("SignIn() error = %v", err)
	}

	if authURL == nil {
		t.Fatal("SignIn() never called openBrowser")
	}
	query := authURL.Query()
	if got := query.Get("redirect_uri"); !strings.HasPrefix(got, "http://127.0.0.1:") {
		t.Errorf("redirect_uri = %q, want a loopback address", got)
	}
	if got := query.Get("code_challenge_method"); got != "S256" {
		t.Errorf("code_challenge_method = %q, want S256", got)
	}
	if got := query.Get("state"); len(got) < 32 {
		t.Errorf("state = %q, want at least 32 characters", got)
	}
	if got := query.Get("prompt"); got != "consent" {
		t.Errorf("prompt = %q, want consent", got)
	}
	if got := query.Get("access_type"); got != "offline" {
		t.Errorf("access_type = %q, want offline", got)
	}

	form := <-formCh
	if got := form.Get("grant_type"); got != "authorization_code" {
		t.Errorf("grant_type = %q", got)
	}
	if got := form.Get("code"); got != authorizationCode {
		t.Errorf("code = %q", got)
	}
	if got := form.Get("client_id"); got != "client-id" {
		t.Errorf("client_id = %q", got)
	}
	if got := form.Get("client_secret"); got != "client-secret" {
		t.Errorf("client_secret = %q", got)
	}
	if got := form.Get("redirect_uri"); got != query.Get("redirect_uri") {
		t.Errorf("token redirect_uri = %q, want %q", got, query.Get("redirect_uri"))
	}
	verifier := form.Get("code_verifier")
	if verifier == "" {
		t.Fatal("token request has no code_verifier")
	}
	if got := codeChallengeS256(verifier); got != query.Get("code_challenge") {
		t.Errorf("code_verifier does not match the authorization URL challenge")
	}

	if tokens.AccessToken != "access-value" {
		t.Errorf("AccessToken = %q", tokens.AccessToken)
	}
	if tokens.RefreshToken != "refresh-value" {
		t.Errorf("RefreshToken = %q", tokens.RefreshToken)
	}
	if tokens.TokenType != "Bearer" {
		t.Errorf("TokenType = %q", tokens.TokenType)
	}
	if tokens.Email != "person@example.com" {
		t.Errorf("Email = %q", tokens.Email)
	}
	if tokens.Subject != "subject-123" {
		t.Errorf("Subject = %q", tokens.Subject)
	}
	if !tokens.Valid() {
		t.Error("Valid() = false after a successful sign-in")
	}

	// The loopback listener must be closed once SignIn returns.
	host := strings.TrimPrefix(redirectURI, "http://")
	conn, err := net.DialTimeout("tcp", host, 500*time.Millisecond)
	if err == nil {
		_ = conn.Close()
		t.Fatal("loopback listener is still accepting connections after SignIn returned")
	}
}

func TestRefresh(t *testing.T) {
	formCh := make(chan url.Values, 1)
	tokenServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			http.Error(w, "bad form", http.StatusBadRequest)
			return
		}
		formCh <- r.PostForm.Clone()

		w.Header().Set("Content-Type", "application/json")
		// Microsoft commonly omits refresh_token from refresh responses.
		_, _ = io.WriteString(w, `{"access_token":"new-access-value","token_type":"Bearer","expires_in":3600}`)
	}))
	defer tokenServer.Close()

	cfg := MicrosoftConfig("client-id")
	cfg.TokenEndpoint = tokenServer.URL

	tokens, err := Refresh(context.Background(), cfg, "old-refresh-token")
	if err != nil {
		t.Fatalf("Refresh() error = %v", err)
	}
	if tokens.AccessToken != "new-access-value" {
		t.Errorf("AccessToken = %q", tokens.AccessToken)
	}
	if tokens.RefreshToken != "old-refresh-token" {
		t.Errorf("RefreshToken = %q, want the supplied token to be preserved", tokens.RefreshToken)
	}

	form := <-formCh
	if got := form.Get("grant_type"); got != "refresh_token" {
		t.Errorf("grant_type = %q", got)
	}
	if got := form.Get("refresh_token"); got != "old-refresh-token" {
		t.Errorf("refresh_token = %q", got)
	}
	if got := form.Get("client_id"); got != "client-id" {
		t.Errorf("client_id = %q", got)
	}
	if _, present := form["client_secret"]; present {
		t.Error("public client refresh must not send a client_secret")
	}
}

func TestRefreshRejectsEmptyToken(t *testing.T) {
	if _, err := Refresh(context.Background(), MicrosoftConfig("client-id"), ""); err == nil {
		t.Fatal("Refresh() error = nil, want an error for an empty refresh token")
	}
}

func TestSignInRejectsCanceledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	opened := false
	_, err := SignIn(ctx, GoogleConfig("client-id", ""), func(string) error {
		opened = true
		return nil
	}, "")
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("SignIn() error = %v, want context.Canceled", err)
	}
	if opened {
		t.Error("SignIn() opened the browser despite a canceled context")
	}
}

func TestSignInRejectsBadConfig(t *testing.T) {
	if _, err := SignIn(context.Background(), Config{}, func(string) error { return nil }, ""); err == nil {
		t.Fatal("SignIn() error = nil, want an error for an empty config")
	}
	if _, err := SignIn(context.Background(), Config{Provider: Provider("unknown"), ClientID: "id", Scopes: []string{"x"}}, func(string) error { return nil }, ""); err == nil {
		t.Fatal("SignIn() error = nil, want an error for an unknown provider")
	}
}

func TestTokenEndpointError(t *testing.T) {
	tokenServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, `{"error":"invalid_grant","error_description":"The authorization code is invalid"}`)
	}))
	defer tokenServer.Close()

	cfg := GoogleConfig("client-id", "")
	cfg.TokenEndpoint = tokenServer.URL

	_, err := exchangeCode(context.Background(), cfg, "bad-code", "http://127.0.0.1:1234", "verifier")
	if err == nil {
		t.Fatal("exchangeCode() error = nil, want an error")
	}
	if !strings.Contains(err.Error(), "invalid_grant") {
		t.Errorf("error = %v, want it to name the OAuth error", err)
	}
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
