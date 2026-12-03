package metrics

import "testing"

func TestSafeRoute(t *testing.T) {
	if got := safeRoute("/emby/Items/secret-token/Images/Primary"); got != "/emby/items/{segment}/images/primary" {
		t.Fatal(got)
	}
	if got := safeRoute("/web/index.html"); got != "/web/index.html" {
		t.Fatal(got)
	}
}

func TestSafeResumeRoute(t *testing.T) {
	if got := safeRoute("/UserItems/Resume"); got != "/useritems/resume" {
		t.Fatal(got)
	}
}

func TestSafeExtrasRoute(t *testing.T) {
	if got := safeRoute("/Items/private-id/ThemeSongs"); got != "/items/{segment}/themesongs" {
		t.Fatal(got)
	}
	if got := safeRoute("/Items/private-id/private-token"); got != "/items/{segment}/{segment}" {
		t.Fatal(got)
	}
}
