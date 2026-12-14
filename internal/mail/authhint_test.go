package mail

import (
	"errors"
	"fmt"
	"testing"
)

func TestDiagnoseErrorProviderHints(t *testing.T) {
	cases := []struct {
		name     string
		account  Account
		err      error
		wantKind string
		wantLink string
	}{
		{
			name:     "gmail app password",
			account:  Account{Email: "a@gmail.com", Provider: "gmail", IMAP: Server{Host: "imap.gmail.com"}},
			err:      fmt.Errorf("%w: NO [ALERT] Application-specific password required", ErrAuth),
			wantKind: "app-password",
			wantLink: "https://myaccount.google.com/apppasswords",
		},
		{
			name:     "outlook basic auth disabled",
			account:  Account{Email: "a@outlook.com", Provider: "outlook", IMAP: Server{Host: "outlook.office365.com"}},
			err:      fmt.Errorf("%w: NO [AUTHENTICATIONFAILED] Basic authentication is disabled", ErrAuth),
			wantKind: "oauth-required",
		},
		{
			name:     "qq auth code",
			account:  Account{Email: "a@qq.com", Provider: "qq", IMAP: Server{Host: "imap.qq.com"}},
			err:      fmt.Errorf("%w: LOGIN failed", ErrAuth),
			wantKind: "auth-code",
			wantLink: "https://mail.qq.com",
		},
		{
			name:     "netease unsafe login",
			account:  Account{Email: "a@163.com", Provider: "163", IMAP: Server{Host: "imap.163.com"}},
			err:      errors.New("mail: select folder: NO [ALERT] Unsafe Login. Please contact kefu@188.com"),
			wantKind: "blocked",
		},
		{
			name:     "netease 188 by domain",
			account:  Account{Email: "a@188.com", IMAP: Server{Host: "imap.188.com"}},
			err:      fmt.Errorf("%w: invalid credentials", ErrAuth),
			wantKind: "auth-code",
		},
		{
			name:     "custom domain hosted by gmail",
			account:  Account{Email: "a@company.com", Provider: "custom", IMAP: Server{Host: "imap.gmail.com"}},
			err:      fmt.Errorf("%w: invalid credentials", ErrAuth),
			wantKind: "app-password",
		},
		{
			name:     "gmail oauth token rejected",
			account:  Account{Email: "a@gmail.com", Provider: "gmail", Auth: "oauth2", IMAP: Server{Host: "imap.gmail.com"}},
			err:      fmt.Errorf("%w: NO [AUTHENTICATIONFAILED] Invalid credentials (Failure)", ErrAuth),
			wantKind: "oauth-expired",
			wantLink: "https://myaccount.google.com/permissions",
		},
		{
			name:     "network timeout",
			account:  Account{Email: "a@company.com"},
			err:      errors.New("dial tcp: i/o timeout"),
			wantKind: "network",
		},
		{
			name:     "unknown provider wrong password",
			account:  Account{Email: "a@company.com", Provider: "custom"},
			err:      fmt.Errorf("%w: invalid credentials", ErrAuth),
			wantKind: "auth",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			hint, ok := DiagnoseError(tc.account, tc.err)
			if !ok {
				t.Fatal("DiagnoseError() ok = false")
			}
			if hint.Kind != tc.wantKind {
				t.Fatalf("Kind = %q, want %q (summary %q)", hint.Kind, tc.wantKind, hint.Summary)
			}
			if tc.wantLink != "" && hint.Link != tc.wantLink {
				t.Fatalf("Link = %q, want %q", hint.Link, tc.wantLink)
			}
			if hint.Summary == "" || len(hint.Steps) == 0 {
				t.Fatalf("hint is incomplete: %+v", hint)
			}
		})
	}
}

func TestDiagnoseErrorNil(t *testing.T) {
	if _, ok := DiagnoseError(Account{}, nil); ok {
		t.Fatal("DiagnoseError(nil) ok = true")
	}
}
