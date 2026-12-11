package config

import (
	"strings"
	"testing"
)

func TestMultiuserCastConfig(t *testing.T) {
	c := Config{Multiuser: true, Web: true, Jellyfin: true, Cast: true, WebOrigin: "https://directfin.example.test", TokenSecret: strings.Repeat("s", 64)}
	c.WebAuth.LocalLogin = true
	for _, base := range []string{"", "ftp://cast.test", "http://cast.test/path", "http://user:pass@cast.test", "https://cast.test?secret=x", "http://cast.test/"} {
		c.CastBase = base
		if c.ValidateMultiuser() == nil {
			t.Fatalf("accepted invalid Cast origin %q", base)
		}
	}
	c.CastBase = "https://cast.example.test"
	if err := c.ValidateMultiuser(); err != nil {
		t.Fatal(err)
	}
	c.Web = false
	if c.ValidateMultiuser() == nil {
		t.Fatal("Cast enabled without Web")
	}
}
