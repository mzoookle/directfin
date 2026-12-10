package config

import "testing"

func TestRemoteMusicConfig(t *testing.T) {
	t.Setenv("DIRECTFIN_API_JELLYFIN", "false")
	t.Setenv("DIRECTFIN_API_EMBY", "false")
	t.Setenv("DIRECTFIN_API_PLEX", "false")
	t.Setenv("DIRECTFIN_API_WEB", "false")
	t.Setenv("DIRECTFIN_API_CAST", "false")
	t.Setenv("DIRECTFIN_API_DLNA", "false")
	t.Setenv("DIRECTFIN_PASSWORD", "test-password")
	t.Setenv("DIRECTFIN_API_SUBSONIC", "true")
	t.Setenv("DIRECTFIN_REMOTE_MUSIC_ENABLED", "false")
	t.Setenv("DIRECTFIN_INVIDIOUS_URL", "invalid")
	if c, err := Load(); err != nil || c.InvidiousOrigin != "" {
		t.Fatal("disabled provider not ignored", err)
	}
	t.Setenv("DIRECTFIN_REMOTE_MUSIC_ENABLED", "true")
	if _, err := Load(); err == nil {
		t.Fatal("invalid origin accepted")
	}
	t.Setenv("DIRECTFIN_INVIDIOUS_URL", "https://example.test/")
	t.Setenv("DIRECTFIN_REMOTE_MUSIC_SEARCH_MODE", "combined")
	if c, err := Load(); err != nil || c.InvidiousOrigin != "https://example.test" || c.RemoteMusicMode != "combined" {
		t.Fatal("valid provider rejected", err)
	}
	t.Setenv("DIRECTFIN_REMOTE_MUSIC_SEARCH_MODE", "invalid")
	if _, err := Load(); err == nil {
		t.Fatal("invalid mode accepted")
	}
	t.Setenv("DIRECTFIN_REMOTE_MUSIC_SEARCH_MODE", "fallback")
	t.Setenv("DIRECTFIN_API_SUBSONIC", "false")
	if _, err := Load(); err == nil {
		t.Fatal("remote music enabled without Subsonic")
	}
}
