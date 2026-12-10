package identity

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

func TestOIDCBolt(t *testing.T) {
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	oidcContract(t, func() (Store, error) { return OpenBolt(context.Background(), filepath.Join(dir, "identity.db")) })
}
func TestOIDCPostgres(t *testing.T) {
	dsn := os.Getenv("DIRECTFIN_TEST_POSTGRES_URL")
	if dsn == "" {
		t.Skip("set DIRECTFIN_TEST_POSTGRES_URL to a disposable database")
	}
	oidcContract(t, func() (Store, error) { return OpenPostgres(context.Background(), dsn) })
}
func oidcContract(t *testing.T, open func() (Store, error)) {
	t.Helper()
	ctx := context.Background()
	db, err := open()
	if err != nil {
		t.Fatal("open test database failed")
	}
	defer func() {
		if db != nil {
			_ = db.Close()
		}
	}()
	store := db.(OIDCStore)
	svc := NewService(db)
	local, err := NewUser("local", "Local", RoleMember)
	if err != nil {
		t.Fatal(err)
	}
	local.Username += "-" + local.ID
	local.PasswordHash, err = HashPassword("a local test password")
	if err != nil {
		t.Fatal(err)
	}
	if err = db.Create(ctx, local); err != nil {
		t.Fatal(err)
	}
	mediaPrincipal, mediaToken, err := svc.Login(ctx, "jellyfin", local.Username, "a local test password")
	if err != nil || mediaPrincipal.ID != local.ID {
		t.Fatal("existing account login", err)
	}
	const issuer = "https://idp.example.test/realms/directfin"
	policy := OIDCPolicy{Issuer: issuer, Provisioning: "self", AllowedGroup: "/directfin", AdminGroup: "/directfin-admin"}
	a, err := NewOIDCAuthenticator(svc, policy)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []OIDCPolicy{{Issuer: issuer, Provisioning: "self"}, {Issuer: issuer, Provisioning: "invalid"}, {Issuer: "http://idp.example.test", Provisioning: "linked-only"}} {
		if _, e := NewOIDCAuthenticator(svc, p); e == nil {
			t.Fatal("invalid policy accepted")
		}
	}
	unrestricted, err := NewOIDCAuthenticator(svc, OIDCPolicy{Issuer: issuer, Provisioning: "self", AllowAllUsers: true, AdminGroup: "/directfin"})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		suffix string
		groups []string
		role   Role
	}{{"member", nil, RoleMember}, {"admin", []string{"/directfin"}, RoleAdmin}} {
		claims := OIDCClaims{Key: OIDCKey{issuer, "open-" + tc.suffix + "-" + local.ID}, Username: "open-" + tc.suffix + "-" + local.ID, Groups: tc.groups}
		principal, token, err := unrestricted.LoginVerified(ctx, claims)
		if err != nil || principal.Role != tc.role || token == "" {
			t.Fatal("realm-wide provisioning failed", err)
		}
	}
	c := OIDCClaims{Key: OIDCKey{issuer, "subject-" + local.ID}, Username: "oidc-" + local.ID, Name: "New user", Groups: []string{"/directfin", "/directfin-admin"}}
	reject := func(a *OIDCAuthenticator, c OIDCClaims) {
		t.Helper()
		if _, token, e := a.LoginVerified(ctx, c); !errors.Is(e, ErrUnauthorized) || token != "" {
			t.Fatal("unauthorized login accepted or incorrect error", e)
		}
	}
	wrong := c
	wrong.Groups = []string{"/Directfin", "/directfin/subgroup", "/directfin-admin"}
	reject(a, wrong)
	wrong = c
	wrong.Key.Issuer += "/another"
	reject(a, wrong)
	wrong = c
	wrong.Key.Subject = ""
	reject(a, wrong)
	wrong = c
	wrong.Username = local.Username
	reject(a, wrong)
	if _, e := store.ByOIDC(ctx, c.Key); !errors.Is(e, ErrNotFound) {
		t.Fatal("failed login created link", e)
	}
	linked, err := NewOIDCAuthenticator(svc, OIDCPolicy{Issuer: issuer, Provisioning: "linked-only", AllowedGroup: "/directfin"})
	if err != nil {
		t.Fatal(err)
	}
	reject(linked, c)
	// Two simultaneous first logins must resolve to exactly one persisted user.
	var wg sync.WaitGroup
	var ids [2]string
	var tokens [2]string
	for i := range ids {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			p, tok, e := a.LoginVerified(ctx, c)
			if e != nil {
				t.Error("concurrent provisioning", e)
				return
			}
			ids[i], tokens[i] = p.ID, tok
			if p.Role != RoleAdmin {
				t.Error("admin mapping")
			}
		}(i)
	}
	wg.Wait()
	if ids[0] == "" || ids[0] != ids[1] || tokens[0] == tokens[1] {
		t.Fatal("non-atomic first login")
	}
	u, err := store.ByOIDC(ctx, c.Key)
	if err != nil || u.ID != ids[0] || u.PasswordHash != "" || u.Role != RoleAdmin {
		t.Fatal("new user invalid", err)
	}
	if _, e := svc.Resolve(ctx, "jellyfin", tokens[0]); !errors.Is(e, ErrUnauthorized) {
		t.Fatal("web session allowed on media API")
	}
	if _, e := svc.Resolve(ctx, "web", tokens[0]); e != nil {
		t.Fatal("web session invalid", e)
	}
	if _, e := svc.Resolve(ctx, "jellyfin", mediaToken); e != nil {
		t.Fatal("unrelated media session invalidated", e)
	}
	// A second subject cannot use an already occupied username.
	wrong = c
	wrong.Key.Subject += "-other"
	reject(a, wrong)
	if _, e := store.ByOIDC(ctx, wrong.Key); !errors.Is(e, ErrNotFound) {
		t.Fatal("collision linked account")
	}
	// Failed link creation must roll back new user and username as well.
	orphan, err := NewUser("orphan-"+local.ID, "", RoleMember)
	if err != nil {
		t.Fatal(err)
	}
	if e := store.CreateOIDCUser(ctx, c.Key, orphan); !errors.Is(e, ErrConflict) {
		t.Fatal("duplicate link not rejected", e)
	}
	if _, e := db.ByUsername(ctx, orphan.Username); !errors.Is(e, ErrNotFound) {
		t.Fatal("orphan user left behind", e)
	}
	if e := store.LinkOIDCUser(ctx, c.Key, local.ID); !errors.Is(e, ErrConflict) {
		t.Fatal("identity reassignment", e)
	}
	localClaims := c
	localClaims.Key.Subject = "local-" + local.ID
	localClaims.Username = local.Username
	if e := store.LinkOIDCUser(ctx, localClaims.Key, local.ID); e != nil {
		t.Fatal("explicit link", e)
	}
	if e := store.LinkOIDCUser(ctx, OIDCKey{issuer, "another-" + local.ID}, local.ID); !errors.Is(e, ErrConflict) {
		t.Fatal("second identity linked to user", e)
	}
	lp, lt, e := linked.LoginVerified(ctx, localClaims)
	if e != nil || lp.ID != local.ID || lp.Role != RoleMember {
		t.Fatal("linked-only login", e)
	}
	if _, e = svc.Resolve(ctx, "jellyfin", mediaToken); e != nil {
		t.Fatal("existing media session changed")
	}
	// Existing identity lookup ignores changed username and display name.
	c.Username = local.Username
	c.Name = "Changed name"
	c.Groups = []string{"/directfin"}
	p, demoted, e := a.LoginVerified(ctx, c)
	if e != nil || p.ID != u.ID || p.Username != u.Username || p.DisplayName != u.DisplayName || p.Role != RoleMember {
		t.Fatal("linked identity or demotion", e)
	}
	for _, tok := range tokens {
		if _, e = svc.Resolve(ctx, "web", tok); !errors.Is(e, ErrUnauthorized) {
			t.Fatal("old admin session still valid")
		}
	}
	// Reopen both stores: links and issued sessions must survive restart.
	if e = db.Close(); e != nil {
		t.Fatal(e)
	}
	db = nil
	db, e = open()
	if e != nil {
		t.Fatal("reopen failed")
	}
	store = db.(OIDCStore)
	svc = NewService(db)
	a, e = NewOIDCAuthenticator(svc, policy)
	if e != nil {
		t.Fatal(e)
	}
	if p, e = svc.Resolve(ctx, "web", demoted); e != nil || p.ID != u.ID {
		t.Fatal("web session not persisted", e)
	}
	if _, e = svc.Resolve(ctx, "web", lt); e != nil {
		t.Fatal("linked account session not persisted", e)
	}
	if _, e = svc.Resolve(ctx, "jellyfin", mediaToken); e != nil {
		t.Fatal("media session not persisted", e)
	}
	u, e = store.ByOIDC(ctx, c.Key)
	if e != nil || u.ID != p.ID {
		t.Fatal("identity not persisted", e)
	}
	u.Disabled = true
	if _, e = db.Update(ctx, u); e != nil {
		t.Fatal(e)
	}
	reject(a, c)
	if _, e = svc.Resolve(ctx, "web", demoted); !errors.Is(e, ErrUnauthorized) {
		t.Fatal("disabled account session accepted")
	}
	if e = db.Close(); e != nil {
		t.Fatal(e)
	}
	db = nil
	if _, tok, e := a.LoginVerified(ctx, c); e == nil || tok != "" {
		t.Fatal("closed database allowed sign-in")
	}
}
