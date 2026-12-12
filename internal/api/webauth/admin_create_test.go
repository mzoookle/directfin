package webauth

import (
	"context"
	"directfin/internal/identity"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestCreateMemberForm(t *testing.T) {
	valid := func() url.Values {
		return url.Values{"csrf": {"nonce"}, "action": {"create"}, "username": {"alice"}, "display-name": {"Alice"}, "password": {"long password"}, "confirm": {"long password"}, "permission-form": {"1"}, "local-music": {"1"}}
	}
	if mask, ok := parseCreateMember(valid()); !ok || mask != identity.LibraryLocalMusic {
		t.Fatal("valid form rejected")
	}
	v := valid()
	v.Del("local-music")
	if mask, ok := parseCreateMember(v); !ok || mask != 0 {
		t.Fatal("zero permissions rejected")
	}
	for _, mutate := range []func(url.Values){func(v url.Values) { v.Set("role", "admin") }, func(v url.Values) { v.Add("username", "bob") }, func(v url.Values) { v.Set("confirm", "wrong") }, func(v url.Values) { v.Del("permission-form") }, func(v url.Values) { v.Set("movies", "0") }, func(v url.Values) { v.Set("id", "other") }} {
		v := valid()
		mutate(v)
		if _, ok := parseCreateMember(v); ok {
			t.Fatal("invalid form admitted")
		}
	}
}

type fakeCreateBackend struct {
	fakeAdminBackend
	creates int
	mask    identity.LibraryPermissions
}

func (f *fakeCreateBackend) AdminCreateMember(_ context.Context, _, _, _, _ string, mask identity.LibraryPermissions) error {
	f.creates++
	f.mask = mask
	return nil
}

func TestCreateMemberWeb(t *testing.T) {
	const origin = "https://directfin.example.test"
	f := &fakeCreateBackend{fakeAdminBackend: fakeAdminBackend{fakeProfileBackend: fakeProfileBackend{fakeBackend: fakeBackend{token: "private-session"}}, role: identity.RoleAdmin}}
	h, err := newHandler(f, origin, true)
	if err != nil {
		t.Fatal(err)
	}
	if err = h.EnableAdmin(); err != nil {
		t.Fatal(err)
	}
	session := &http.Cookie{Name: h.cookieName(sessionCookie), Value: f.token}
	call := func(method, path, from string, v url.Values, cookies ...*http.Cookie) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, origin+path, strings.NewReader(v.Encode()))
		r.Header.Set("Origin", from)
		if method == "POST" {
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		}
		for _, c := range cookies {
			r.AddCookie(c)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	w := call("GET", adminPath, "", nil, session)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "Create user") {
		t.Fatal("missing create form", w.Code)
	}
	var nonce *http.Cookie
	for _, c := range w.Result().Cookies() {
		if c.Name == h.cookieName(csrfCookie) {
			nonce = c
		}
	}
	if nonce == nil {
		t.Fatal("missing CSRF")
	}
	v := url.Values{"csrf": {nonce.Value}, "action": {"create"}, "username": {"alice"}, "display-name": {"Alice"}, "password": {"long password"}, "confirm": {"long password"}, "permission-form": {"1"}, "local-music": {"1"}}
	for _, test := range []struct {
		from    string
		cookies []*http.Cookie
		code    int
	}{{origin, []*http.Cookie{session}, 403}, {"https://evil.test", []*http.Cookie{session, nonce}, 403}, {origin, []*http.Cookie{nonce}, 401}} {
		if w = call("POST", adminActionPath, test.from, v, test.cookies...); w.Code != test.code {
			t.Fatal("invalid request", w.Code, test.code)
		}
	}
	f.role = identity.RoleMember
	if w = call("POST", adminActionPath, origin, v, session, nonce); w.Code != 403 {
		t.Fatal("member allowed", w.Code)
	}
	f.role = identity.RoleAdmin
	h.localDisabled = true
	if w = call("GET", adminPath, "", nil, session); w.Code != 200 || strings.Contains(w.Body.String(), "Create user") {
		t.Fatal("SSO-only form visible", w.Code)
	}
	if w = call("POST", adminActionPath, origin, v, session, nonce); w.Code != 403 {
		t.Fatal("SSO-only creation allowed", w.Code)
	}
	h.localDisabled = false
	if f.creates != 0 {
		t.Fatal("unauthorized backend call")
	}
	if w = call("POST", adminActionPath, origin, v, session, nonce); w.Code != 303 || w.Header().Get("Location") != adminPath+"?created=1" || f.creates != 1 || f.mask != identity.LibraryLocalMusic {
		t.Fatal("creation failed", w.Code)
	}
}
