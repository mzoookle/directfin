package web

import (
	"bytes"
	"directfin/internal/api/invidious"
	"strings"
	"testing"
)

func TestYoutubeSponsorBlockTemplate(t *testing.T) {
	for _, dash := range []bool{false, true} {
		for _, enabled := range []bool{false, true} {
			v := youtubeView{view: view{Active: "youtube", Youtube: true, SearchAction: youtubeRoot}, Watch: &invidious.WebPlayable{WebVideo: invidious.WebVideo{ID: "abcdefghijk", Title: "Video"}, DASH: dash, Token: "opaque", Quality: "360p"}, SponsorBlockEnabled: enabled}
			var out bytes.Buffer
			if err := page.ExecuteTemplate(&out, "page.html", v); err != nil {
				t.Fatal(err)
			}
			for _, s := range []string{`id="youtube-sponsor-enabled"`, `id="youtube-sponsor-markers"`, `id="youtube-sponsor-seek"`, `id="youtube-sponsor-controls"`, `src="/browse/youtube/sponsorblock.js"`} {
				if strings.Contains(out.String(), s) != enabled {
					t.Fatalf("enabled=%v: %s", enabled, s)
				}
			}
		}
	}
}
