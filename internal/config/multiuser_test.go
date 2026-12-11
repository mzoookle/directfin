package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMultiuserConfig(t *testing.T) {
	for _, key := range []string{"DIRECTFIN_API_WEB", "DIRECTFIN_API_SUBSONIC", "DIRECTFIN_API_PLEX", "DIRECTFIN_API_DLNA", "DIRECTFIN_API_CAST", "DIRECTFIN_PUBLIC_ARTWORK", "DIRECTFIN_EMBY_PUBLIC_USER", "DIRECTFIN_REMOTE_MUSIC_ENABLED", "DIRECTFIN_API_EMBY"} {
		t.Setenv(key, "false")
	}
	t.Setenv("DIRECTFIN_API_JELLYFIN", "true")
	t.Setenv("DIRECTFIN_PASSWORD", "")
	t.Setenv("DIRECTFIN_TOKEN_SECRET", strings.Repeat("s", 64))
	t.Setenv("DIRECTFIN_MULTIUSER_ENABLED", "true")
	t.Setenv("DIRECTFIN_DATABASE_DRIVER", "bbolt")
	t.Setenv("DIRECTFIN_DATABASE_URL", "")
	t.Setenv("DIRECTFIN_CACHE_DIR", "")
	t.Setenv("DIRECTFIN_WEB_ORIGIN", "")
	t.Setenv("DIRECTFIN_METRICS_TOKEN", "")
	root := t.TempDir()
	data := filepath.Join(root, "data")
	if err := os.Mkdir(data, 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("DIRECTFIN_DATA_DIR", data)
	t.Setenv("DIRECTFIN_MOVIES", filepath.Join(root, "movies"))
	t.Setenv("DIRECTFIN_TV", filepath.Join(root, "tv"))
	t.Setenv("DIRECTFIN_MUSIC", filepath.Join(root, "music"))
	if c, e := Load(); e != nil || !c.Multiuser || c.DatabaseDriver != "bbolt" {
		t.Fatal("bbolt configuration failed", e)
	}
	for _, key := range []string{"DIRECTFIN_API_WEB", "DIRECTFIN_API_SUBSONIC", "DIRECTFIN_API_PLEX", "DIRECTFIN_API_DLNA", "DIRECTFIN_API_CAST", "DIRECTFIN_PUBLIC_ARTWORK", "DIRECTFIN_EMBY_PUBLIC_USER"} {
		t.Setenv(key, "true")
		if _, e := Load(); e == nil {
			t.Fatalf("accepted %s", key)
		}
		t.Setenv(key, "false")
	}
	t.Setenv("DIRECTFIN_MOVIES", root)
	if _, e := Load(); e == nil {
		t.Fatal("accepted identity directory within media root")
	}
	t.Setenv("DIRECTFIN_MOVIES", filepath.Join(root, "movies"))
	t.Setenv("DIRECTFIN_DATABASE_DRIVER", "postgres")
	if _, e := Load(); e == nil {
		t.Fatal("accepted missing database URL")
	}
	t.Setenv("DIRECTFIN_DATABASE_URL", "postgres://test.invalid/db?sslmode=verify-full")
	if c, e := Load(); e != nil || c.DatabaseDriver != "postgres" {
		t.Fatal("postgres configuration failed", e)
	}
	t.Setenv("DIRECTFIN_DATABASE_DRIVER", "invalid")
	if _, e := Load(); e == nil {
		t.Fatal("accepted unknown database driver")
	}
	t.Setenv("DIRECTFIN_MULTIUSER_ENABLED", "false")
	if _, e := Load(); e == nil {
		t.Fatal("legacy password requirement bypassed")
	}
	t.Setenv("DIRECTFIN_PASSWORD", "legacy-test-password")
	if c, e := Load(); e != nil || c.Multiuser {
		t.Fatal("legacy config changed", e)
	}
}
