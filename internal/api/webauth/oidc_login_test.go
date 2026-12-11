package webauth

import (
	"context"
	"directfin/internal/identity"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestOIDCAccountCallback(t *testing.T) {
	const origin = "https://directfin.example.test"
	const issuer = "https://idp.example.test"
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	db, err := identity.OpenBolt(context.Background(), filepath.Join(dir, "identity.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	svc := identity.NewService(db)
	f := newOIDCFlow(origin, issuer, &provisionProvider{})
	policy := identity.OIDCPolicy{Issuer: issuer, Provisioning: "self", AllowedGroup: "/directfin", AdminGroup: "/directfin-admin"}
	h, err := NewWithOIDC(svc, origin, f, policy, false)
	if err != nil {
		t.Fatal(err)
	}
	call := func(method, path string, form url.Values, cookies ...*http.Cookie) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, origin+path, strings.NewReader(form.Encode()))
		if method == "POST" {
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			r.Header.Set("Origin", origin)
		}
		for _, c := range cookies {
			r.AddCookie(c)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	getCookie := func(w *httptest.ResponseRecorder, name string) *http.Cookie {
		t.Helper()
		for _, c := range w.Result().Cookies() {
			if c.Name == name {
				return c
			}
		}
		t.Fatalf("cookie %s missing", name)
		return nil
	}
	w := call("GET", loginPath, nil)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "Sign in with SSO") || strings.Contains(w.Body.String(), `name="password"`) {
		t.Fatal("SSO-only login page")
	}
	if !strings.Contains(w.Header().Get("Content-Security-Policy"), "form-action 'self' "+issuer+";") {
		t.Fatal("OIDC form redirect origin not allowed")
	}
	nonce := getCookie(w, csrfCookie)
	if w = call("POST", loginPath, url.Values{"csrf": {nonce.Value}}, nonce); w.Code != 403 {
		t.Fatal("local login not disabled")
	}
	start := func() (string, *http.Cookie) {
		t.Helper()
		w := call("POST", oidcStartPath, url.Values{"csrf": {nonce.Value}}, nonce)
		if w.Code != 303 {
			t.Fatal("OIDC start", w.Code)
		}
		u, e := url.Parse(w.Header().Get("Location"))
		if e != nil {
			t.Fatal(e)
		}
		return u.Query().Get("state"), getCookie(w, oidcCookie)
	}
	state, binding := start()
	callback := oidcCallbackPath + "?state=" + state + "&code=good"
	w = call("GET", callback, nil, binding)
	if w.Code != 303 || w.Header().Get("Location") != sessionPath {
		t.Fatal("OIDC login", w.Code)
	}
	session := getCookie(w, sessionCookie)
	if !session.Secure || !session.HttpOnly || session.SameSite != http.SameSiteLaxMode || session.MaxAge != int(identity.WebSessionTTL.Seconds()) || session.Path != "/" || session.Domain != "" {
		t.Fatal("unsafe OIDC cookie")
	}
	p, err := svc.Resolve(context.Background(), "web", session.Value)
	if err != nil || p.Username != "alice" || p.Role != identity.RoleAdmin {
		t.Fatal("wrong principal", err)
	}
	if w = call("GET", sessionPath, nil, session); w.Code != 200 || !strings.Contains(w.Body.String(), "alice") {
		t.Fatal("web session not usable")
	}
	if w = call("GET", callback, nil, binding); w.Code != 401 {
		t.Fatal("callback replay")
	}
	if w = call("GET", callback, nil, binding, session); w.Code != 303 || w.Header().Get("Location") != sessionPath {
		t.Fatal("active session not preserved")
	}
	state, binding = start()
	w = call("GET", oidcCallbackPath+"?state="+state+"&code=denied", nil, binding)
	if w.Code != 401 {
		t.Fatal("group denied login", w.Code)
	}
	for _, c := range w.Result().Cookies() {
		if c.Name == sessionCookie && c.MaxAge > 0 {
			t.Fatal("denied callback issued session")
		}
	}
}

type provisionProvider struct{ fakeOIDCProvider }

func (p *provisionProvider) exchange(ctx context.Context, code, verifier, nonce string) (VerifiedIdentity, error) {
	denied := code == "denied"
	if denied {
		code = "good"
	}
	id, err := p.fakeOIDCProvider.exchange(ctx, code, verifier, nonce)
	if err != nil {
		return id, err
	}
	if !denied {
		id.Groups = []string{"/directfin", "/directfin-admin"}
	}
	return id, nil
}
