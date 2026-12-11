package config

import (
	"strings"
	"testing"
)

func TestMultiuserMusicPreviewConfig(t *testing.T) {
	c := Config{Multiuser: true, Web: true, Subsonic: true, Jellyfin: true, TokenSecret: strings.Repeat("a", 64), WebOrigin: "https://directfin.example.test"}
	c.WebAuth.LocalLogin = true
	for _, bad := range []string{"", strings.Repeat("z", 64), strings.Repeat("0", 64), strings.Repeat("A", 64), "short"} {
		c.SubsonicEncryptionKey = bad
		if e := c.ValidateMultiuser(); e == nil {
			t.Fatal("accepted invalid or reused key")
		}
	}
	c.SubsonicEncryptionKey = strings.Repeat("b", 64)
	if e := c.ValidateMultiuser(); e != nil {
		t.Fatal(e)
	}
	c.Web = false
	if e := c.ValidateMultiuser(); e == nil {
		t.Fatal("allowed preview without profile")
	}
	c.Web = true
	c.Cast = true
	if e := c.ValidateMultiuser(); e == nil {
		t.Fatal("allowed Cast")
	}
	c.Cast = false
	c.InvidiousOrigin = "https://invidious.example.test"
	c.RemoteMusicMode = "combined"
	c.YTMusicOrigin = "http://catalog.example.test"
	if e := c.ValidateMultiuser(); e != nil {
		t.Fatal("rejected remote music", e)
	}
	c.Subsonic = false
	if e := c.ValidateMultiuser(); e == nil {
		t.Fatal("allowed remote music without Subsonic")
	}
	c.Subsonic = true
	c.InvidiousOrigin = ""
	if e := c.ValidateMultiuser(); e == nil {
		t.Fatal("allowed catalog without Invidious")
	}
}
