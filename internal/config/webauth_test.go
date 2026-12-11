package config

import (
	"strings"
	"testing"
)

func TestMultiuserWebConfig(t *testing.T) {
	for _, key := range []string{"DIRECTFIN_WEB_ALLOW_INSECURE_HTTP", "DIRECTFIN_OIDC_ALLOW_ALL_USERS", "DIRECTFIN_API_JELLYFIN", "DIRECTFIN_API_EMBY", "DIRECTFIN_API_SUBSONIC", "DIRECTFIN_API_PLEX", "DIRECTFIN_API_DLNA", "DIRECTFIN_API_CAST", "DIRECTFIN_PUBLIC_ARTWORK", "DIRECTFIN_EMBY_PUBLIC_USER", "DIRECTFIN_REMOTE_MUSIC_ENABLED", "DIRECTFIN_OIDC_ENABLED"} {
		t.Setenv(key, "false")
	}
	for _, key := range []string{"DIRECTFIN_PASSWORD", "DIRECTFIN_CACHE_DIR", "DIRECTFIN_METRICS_TOKEN", "DIRECTFIN_WEB_ORIGIN", "DIRECTFIN_OIDC_REDIRECT_URI", "DIRECTFIN_OIDC_ALLOWED_GROUP", "DIRECTFIN_OIDC_ADMIN_GROUP"} {
		t.Setenv(key, "")
	}
	t.Setenv("DIRECTFIN_MULTIUSER_ENABLED", "true")
	t.Setenv("DIRECTFIN_API_WEB", "true")
	t.Setenv("DIRECTFIN_DATABASE_DRIVER", "postgres")
	t.Setenv("DIRECTFIN_DATABASE_URL", "postgres://test.invalid/db?sslmode=verify-full")
	t.Setenv("DIRECTFIN_TOKEN_SECRET", strings.Repeat("s", 64))
	t.Setenv("DIRECTFIN_LOCAL_LOGIN_ENABLED", "true")
	if _, err := Load(); err == nil {
		t.Fatal("accepted missing HTTPS origin")
	}
	t.Setenv("DIRECTFIN_WEB_ORIGIN", "http://directfin.example.test")
	if _, err := Load(); err == nil {
		t.Fatal("accepted HTTP origin")
	}
	t.Setenv("DIRECTFIN_WEB_ALLOW_INSECURE_HTTP", "true")
	if c, err := Load(); err != nil || !c.WebAuth.AllowInsecureHTTP {
		t.Fatal("explicit HTTP mode rejected", err)
	}
	t.Setenv("DIRECTFIN_WEB_ALLOW_INSECURE_HTTP", "false")
	t.Setenv("DIRECTFIN_WEB_ORIGIN", "https://directfin.example.test")
	if c, err := Load(); err != nil || !c.Web || !c.WebAuth.LocalLogin {
		t.Fatal("local Web-only configuration rejected", err)
	}
	t.Setenv("DIRECTFIN_LOCAL_LOGIN_ENABLED", "false")
	if _, err := Load(); err == nil {
		t.Fatal("accepted no login method")
	}
	t.Setenv("DIRECTFIN_OIDC_ENABLED", "true")
	t.Setenv("DIRECTFIN_OIDC_ISSUER", "https://idp.example.test/realms/directfin")
	t.Setenv("DIRECTFIN_OIDC_CLIENT_ID", "directfin")
	t.Setenv("DIRECTFIN_OIDC_CLIENT_SECRET", strings.Repeat("k", 32))
	t.Setenv("DIRECTFIN_OIDC_PROVISIONING", "self")
	if _, err := Load(); err == nil {
		t.Fatal("accepted unscoped self-provisioning")
	}
	t.Setenv("DIRECTFIN_OIDC_ALLOW_ALL_USERS", "true")
	if c, err := Load(); err != nil || !c.WebAuth.AllowAllUsers {
		t.Fatal("explicit realm-wide provisioning rejected", err)
	}
	t.Setenv("DIRECTFIN_OIDC_ALLOW_ALL_USERS", "false")
	t.Setenv("DIRECTFIN_OIDC_ALLOWED_GROUP", "/directfin")
	t.Setenv("DIRECTFIN_OIDC_ADMIN_GROUP", "/directfin-admin")
	if c, err := Load(); err != nil || !c.WebAuth.OIDCEnabled || c.WebAuth.LocalLogin {
		t.Fatal("SSO-only config rejected", err)
	}
	t.Setenv("DIRECTFIN_OIDC_REDIRECT_URI", "https://wrong.example.test/browse/auth/oidc/callback")
	if _, err := Load(); err == nil {
		t.Fatal("accepted incorrect callback")
	}
	t.Setenv("DIRECTFIN_OIDC_REDIRECT_URI", "https://directfin.example.test/browse/auth/oidc/callback")
	if _, err := Load(); err != nil {
		t.Fatal("configured callback rejected", err)
	}
	t.Setenv("DIRECTFIN_API_WEB", "false")
	t.Setenv("DIRECTFIN_API_JELLYFIN", "true")
	if _, err := Load(); err == nil {
		t.Fatal("accepted OIDC without Web")
	}
}
