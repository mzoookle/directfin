package config

import (
	"os"
	"testing"
)

func TestJellyfinSwitch(t *testing.T) {
	t.Setenv("DIRECTFIN_API_JELLYFIN", "true")
	os.Unsetenv("DIRECTFIN_API_JELLYFIN")
	if b, e := JellyfinEnabled(); !b || e != nil {
		t.Fatal(b, e)
	}
	for _, tc := range []struct {
		v                string
		enabled, invalid bool
	}{{"true", true, false}, {"false", false, false}, {"typo", false, true}, {"", false, true}} {
		t.Setenv("DIRECTFIN_API_JELLYFIN", tc.v)
		b, e := JellyfinEnabled()
		if b != tc.enabled || (e != nil) != tc.invalid {
			t.Fatal(tc, b, e)
		}
	}
}

func TestExtraAPIConfig(t *testing.T) {
	t.Setenv("DIRECTFIN_API_JELLYFIN", "false")
	t.Setenv("DIRECTFIN_API_EMBY", "false")
	t.Setenv("DIRECTFIN_API_PLEX", "true")
	t.Setenv("DIRECTFIN_PLEX_TOKEN", "")
	if _, e := Load(); e == nil {
		t.Fatal("accepted missing Plex token")
	}
	t.Setenv("DIRECTFIN_PLEX_TOKEN", "12345678901234567890123456789012")
	if c, e := Load(); e != nil || !c.Plex || c.Emby || c.Jellyfin {
		t.Fatal(c, e)
	}
	t.Setenv("DIRECTFIN_API_EMBY", "typo")
	if _, e := Load(); e == nil {
		t.Fatal("accepted invalid flag")
	}
}

func TestSignedSourceConfig(t *testing.T) {
	t.Setenv("DIRECTFIN_API_JELLYFIN", "false")
	t.Setenv("DIRECTFIN_API_EMBY", "false")
	t.Setenv("DIRECTFIN_API_PLEX", "false")
	t.Setenv("DIRECTFIN_JELLYFIN_SIGNED_SOURCE_IDS", "false")
	os.Unsetenv("DIRECTFIN_JELLYFIN_SIGNED_SOURCE_IDS")
	if c, e := Load(); e != nil || !c.JellyfinSignedSourceIDs {
		t.Fatal("unexpected default")
	}
	t.Setenv("DIRECTFIN_JELLYFIN_SIGNED_SOURCE_IDS", "true")
	if c, e := Load(); e != nil || !c.JellyfinSignedSourceIDs {
		t.Fatal("flag not enabled")
	}
	t.Setenv("DIRECTFIN_JELLYFIN_SIGNED_SOURCE_IDS", "typo")
	if _, e := Load(); e == nil {
		t.Fatal("invalid flag accepted")
	}
}

func TestOptionalLANAndCastConfig(t *testing.T) {
	t.Setenv("DIRECTFIN_API_JELLYFIN", "false")
	t.Setenv("DIRECTFIN_API_EMBY", "false")
	t.Setenv("DIRECTFIN_API_PLEX", "false")
	t.Setenv("DIRECTFIN_API_DLNA", "true")
	t.Setenv("DIRECTFIN_DLNA_BASE_URL", "http://192.168.1.10:8200")
	t.Setenv("DIRECTFIN_DLNA_NETWORKS", "0.0.0.0/0")
	if _, e := Load(); e == nil {
		t.Fatal("accepted global DLNA access")
	}
	t.Setenv("DIRECTFIN_DLNA_NETWORKS", "192.168.1.0/24")
	if c, e := Load(); e != nil || !c.DLNA || len(c.DLNANetworks) != 1 {
		t.Fatal(c, e)
	}
	t.Setenv("DIRECTFIN_API_CAST", "true")
	if _, e := Load(); e == nil {
		t.Fatal("accepted Cast without browser")
	}
	t.Setenv("DIRECTFIN_API_WEB", "true")
	t.Setenv("DIRECTFIN_PASSWORD", "long-password")
	t.Setenv("DIRECTFIN_TOKEN_SECRET", "12345678901234567890123456789012")
	t.Setenv("DIRECTFIN_CAST_MEDIA_BASE_URL", "https://example.test/path")
	if _, e := Load(); e == nil {
		t.Fatal("accepted invalid base")
	}
	t.Setenv("DIRECTFIN_CAST_MEDIA_BASE_URL", "https://example.test")
	if c, e := Load(); e != nil || !c.Cast || !c.Web {
		t.Fatal(c, e)
	}
}

func TestAuditRejectExampleSecretsAndInvalidOrigins(t *testing.T) {
	t.Setenv("DIRECTFIN_API_JELLYFIN", "true")
	t.Setenv("DIRECTFIN_PASSWORD", "replace-with-a-long-unique-password")
	t.Setenv("DIRECTFIN_TOKEN_SECRET", "12345678901234567890123456789012")
	if _, e := Load(); e == nil {
		t.Fatal("public example password accepted")
	}
	t.Setenv("DIRECTFIN_PASSWORD", "test-password")
	t.Setenv("DIRECTFIN_TOKEN_SECRET", "replace-with-output-of-openssl-rand-hex-32")
	if _, e := Load(); e == nil {
		t.Fatal("public example secret accepted")
	}
	t.Setenv("DIRECTFIN_TOKEN_SECRET", "12345678901234567890123456789012")
	for _, origin := range []string{"*", "null", "https://example.test/path", "https://example.test:99999", "https://*.example.test", "https://user:pass@example.test"} {
		t.Setenv("DIRECTFIN_WEB_ORIGIN", origin)
		if _, e := Load(); e == nil {
			t.Fatalf("invalid origin accepted: %s", origin)
		}
	}
	t.Setenv("DIRECTFIN_WEB_ORIGIN", "https://example.test:8443/")
	if c, e := Load(); e != nil || c.WebOrigin != "https://example.test:8443" {
		t.Fatal("valid origin rejected", e, c.WebOrigin)
	}
	t.Setenv("DIRECTFIN_METRICS_TOKEN", "replace-with-output-of-openssl-rand-hex-32")
	if _, e := Load(); e == nil {
		t.Fatal("public metrics secret accepted")
	}
}
