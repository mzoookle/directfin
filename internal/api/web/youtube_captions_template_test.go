package web

import (
	"bytes"
	"directfin/internal/api/invidious"
	"strings"
	"testing"
)

func TestYoutubeCaptionsTemplate(t *testing.T) {
	for _, dash := range []bool{false, true} {
		v := youtubeView{view: view{Active: "youtube", Youtube: true, SearchAction: youtubeRoot}, Watch: &invidious.WebPlayable{WebVideo: invidious.WebVideo{ID: "abcdefghijk"}, Token: "opaque", DASH: dash}}
		var out bytes.Buffer
		if err := page.ExecuteTemplate(&out, "page.html", v); err != nil {
			t.Fatal(err)
		}
		html := out.String()
		for _, want := range []string{`id="youtube-video" data-video-id="abcdefghijk"`, `id="youtube-captions"`, `<option value="">Off</option>`, `src="/browse/youtube/captions.js"`, `src="/browse/youtube/player.js"`} {
			if !strings.Contains(html, want) {
				t.Fatalf("dash=%v missing %s", dash, want)
			}
		}
		if strings.Contains(html, `src="/browse/youtube/dash.js"`) != dash {
			t.Fatal("incorrect adaptive script")
		}
		if strings.Index(html, `id="youtube-captions"`) <= strings.Index(html, `id="youtube-settings"`) {
			t.Fatal("captions outside settings")
		}
	}
}
