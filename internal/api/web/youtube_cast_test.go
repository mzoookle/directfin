package web

import (
	"bytes"
	"directfin/internal/api/invidious"
	"directfin/internal/identity"
	"strings"
	"testing"
)

func TestYouTubeCastResource(t *testing.T) {
	a, ok := youtubeCastResource("abcdefghijk", "opaque_A-1")
	if !ok || a.Kind != identity.CastYouTubeVideo || a.Item != "abcdefghijk" || len(a.Source) != 64 {
		t.Fatal(a, ok)
	}
	b, _ := youtubeCastResource("abcdefghijk", "opaque_B-2")
	if a.Source == b.Source {
		t.Fatal("stream token not bound")
	}
	for _, pair := range [][2]string{{"bad", "token"}, {"df12345678B", "token"}, {"abcdefghijk", ""}, {"abcdefghijk", "a/b"}, {"abcdefghijk", strings.Repeat("a", 16001)}} {
		if _, ok := youtubeCastResource(pair[0], pair[1]); ok {
			t.Fatal("invalid resource accepted")
		}
	}
}

func TestYouTubeCastWatchTemplate(t *testing.T) {
	for _, tc := range []struct {
		cast  bool
		token string
		want  bool
	}{{true, "opaque", true}, {false, "opaque", false}, {true, "", false}} {
		var out bytes.Buffer
		v := youtubeView{view: view{Active: "youtube", Youtube: true, SearchAction: youtubeRoot, Cast: tc.cast}, Watch: &invidious.WebPlayable{WebVideo: invidious.WebVideo{ID: "abcdefghijk", Title: "Example"}, Token: tc.token, DASH: true, Quality: "720p"}}
		if err := page.ExecuteTemplate(&out, "page.html", v); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(out.String(), `href="/browse/cast?youtube=abcdefghijk"`) != tc.want {
			t.Fatal("unexpected Cast link")
		}
	}
}
