package web

import (
	"bytes"
	"directfin/internal/api/invidious"
	"strings"
	"testing"
)

func TestYoutubeNavigation(t *testing.T) {
	for _, enabled := range []bool{false, true} {
		var out bytes.Buffer
		v := view{AccountUser: "member", SearchAction: "/browse/", Music: true, Youtube: enabled}
		if err := page.ExecuteTemplate(&out, "page.html", v); err != nil {
			t.Fatal(err)
		}
		html := out.String()
		want := 0
		if enabled {
			want = 2
		}
		if got := strings.Count(html, `href="/browse/youtube/"`); got != want {
			t.Fatalf("YouTube navigation links = %d, want %d", got, want)
		}
		if strings.Contains(html, `aria-label="YouTube navigation"`) {
			t.Fatal("standalone YouTube navigation must not be rendered")
		}
		if enabled {
			for _, label := range []string{"Quick navigation", "Library navigation"} {
				_, nav, ok := strings.Cut(html, `aria-label="`+label+`">`)
				nav, _, closed := strings.Cut(nav, "</nav>")
				music := strings.Index(nav, `href="/browse/music"`)
				youtube := strings.Index(nav, `href="/browse/youtube/"`)
				if !ok || !closed || music < 0 || youtube <= music {
					t.Fatalf("YouTube must follow Music in %s", label)
				}
				if label == "Library navigation" && strings.Index(nav, `href="#search-input"`) <= youtube {
					t.Fatal("YouTube must precede Search in library navigation")
				}
			}
		}
	}
}
func TestYoutubeTemplateEscaping(t *testing.T) {
	var out bytes.Buffer
	v := youtubeView{view: view{AccountUser: "member", Title: "YouTube", Active: "youtube", Youtube: true, SearchAction: youtubeRoot, Search: `<script>bad</script>`}, Videos: []invidious.WebVideo{{ID: "abcdefghijk", Title: `<script>bad</script>`, Author: "Example"}}}
	if err := page.ExecuteTemplate(&out, "page.html", v); err != nil {
		t.Fatal(err)
	}
	html := out.String()
	if strings.Contains(html, "<script>bad</script>") || !strings.Contains(html, `/browse/youtube/thumbnail/abcdefghijk`) || !strings.Contains(html, "Playback coming soon") {
		t.Fatal("unexpected template output")
	}
}

func TestYoutubeSharedLayout(t *testing.T) {
	for _, admin := range []bool{false, true} {
		for _, music := range []bool{false, true} {
			var out bytes.Buffer
			v := youtubeView{view: view{AccountUser: "member", AccountAdmin: admin, AccountCSRF: "csrf-test", Title: "YouTube", Active: "youtube", Youtube: true, Music: music, MoviesLink: "/browse/?parent=movies", TVLink: "/browse/?parent=tv", SearchAction: youtubeRoot}}
			if err := page.ExecuteTemplate(&out, "page.html", v); err != nil {
				t.Fatal(err)
			}
			html := out.String()
			if strings.Count(html, `href="/browse/youtube/" aria-current="page"`) != 2 {
				t.Fatal("YouTube must be active in both navigation menus")
			}
			for _, want := range []string{`aria-label="Quick navigation"`, `aria-label="Library navigation"`, `href="/browse/?parent=movies"`, `href="/browse/?parent=tv"`, `id="session-account"`, `action="/browse/auth/logout"`, `value="csrf-test"`, `action="/browse/youtube/"`, `placeholder="Search YouTube…"`, `aria-label="YouTube results"`, `Not supported`} {
				if !strings.Contains(html, want) {
					t.Fatalf("shared layout missing %s", want)
				}
			}
			if strings.Contains(html, `href="/browse/auth/admin"`) != admin || strings.Contains(html, `href="/browse/music"`) != music {
				t.Fatal("navigation must respect account role and music availability")
			}
			if strings.Contains(html, `/browse/browse.js`) || strings.Contains(html, `id="video-player"`) {
				t.Fatal("search-only YouTube page must not load the library player")
			}
		}
	}
}
