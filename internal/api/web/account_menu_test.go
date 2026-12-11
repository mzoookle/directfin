package web

import (
	"bytes"
	"strings"
	"testing"
)

func TestAccountMenu(t *testing.T) {
	for _, tc := range []struct {
		name, user, csrf string
		admin            bool
	}{
		{"legacy", "", "", false},
		{"member", "member", "test-nonce", false},
		{"admin", "admin", "test-nonce", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var out bytes.Buffer
			v := view{AccountUser: tc.user, AccountCSRF: tc.csrf, AccountAdmin: tc.admin, SearchAction: "/browse/"}
			if err := page.ExecuteTemplate(&out, "page.html", v); err != nil {
				t.Fatal(err)
			}
			html := out.String()
			check := func(part string, want bool) {
				t.Helper()
				if strings.Contains(html, part) != want {
					t.Fatalf("unexpected presence of %q", part)
				}
			}
			check(`id="session-account"`, tc.user != "")
			check(`href="/browse/auth/session"`, tc.user != "")
			check(`href="/browse/auth/admin"`, tc.admin)
			check(`method="post" action="/browse/auth/logout"`, tc.csrf != "")
			check(`name="csrf" value="test-nonce"`, tc.csrf != "")
			check(`Account / Sign out`, false)
		})
	}
}
