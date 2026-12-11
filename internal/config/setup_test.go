package config

import (
	"strings"
	"testing"
)

func TestSetupConfig(t *testing.T) {
	token := strings.Repeat("ab", 32)
	c := Config{Web: true, WebOrigin: "https://directfin.example.test", TokenSecret: strings.Repeat("cd", 32), WebAuth: WebAuthConfig{LocalLogin: true, SetupToken: token}}
	if err := c.validateWebAuth(); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"short", strings.Repeat("0", 64), strings.Repeat("z", 64), c.TokenSecret} {
		d := c
		d.WebAuth.SetupToken = bad
		if d.validateWebAuth() == nil {
			t.Fatal("accepted invalid setup config")
		}
	}
	d := c
	d.Web = false
	if d.validateWebAuth() == nil {
		t.Fatal("setup without Web")
	}
	d = c
	d.WebAuth.LocalLogin = false
	if d.validateWebAuth() == nil {
		t.Fatal("setup with disabled local login")
	}
}
