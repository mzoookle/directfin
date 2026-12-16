package web

import (
	"bytes"
	"directfin/internal/api/invidious"
	"strings"
	"testing"
)

func TestYoutubeHistoryTemplate(t *testing.T) {
	v := youtubeView{view: view{Active: "youtube", Youtube: true, AccountUser: "member", AccountCSRF: "nonce", SearchAction: youtubeRoot}, HistoryEnabled: true, HistoryPage: true, HistoryView: "music", Videos: []invidious.WebVideo{{ID: "abcdefghijk", Title: "<script>bad</script>"}}}
	var b bytes.Buffer
	if err := page.ExecuteTemplate(&b, "page.html", v); err != nil {
		t.Fatal(err)
	}
	html := b.String()
	for _, want := range []string{`?history=music" aria-current="page"`, `?history=combined"`, `?history=video"`, `name="view" value="music"`, `href="/browse/youtube/?history=1" aria-current="page"`, `aria-label="YouTube history"`, `action="/browse/youtube/history"`, `name="csrf" value="nonce"`, `name="v" value="abcdefghijk"`} {
		if !strings.Contains(html, want) {
			t.Fatalf("missing %s", want)
		}
	}
	if strings.Contains(html, "<script>bad</script>") {
		t.Fatal("unescaped title")
	}
	v.HistoryPage = false
	v.Videos = nil
	v.ProgressReady = true
	v.ProgressPositionMS = 522000
	v.Watch = &invidious.WebPlayable{WebVideo: invidious.WebVideo{ID: "abcdefghijk"}, Token: "opaque", Quality: "360p"}
	b.Reset()
	if err := page.ExecuteTemplate(&b, "page.html", v); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`id="youtube-history"`, `data-video="abcdefghijk"`, `data-csrf="nonce"`, `data-progress-ready="true"`, `data-position-ms="522000"`, `src="/browse/youtube/history.js"`} {
		if !strings.Contains(b.String(), want) {
			t.Fatalf("missing %s", want)
		}
	}
	v.HistoryEnabled = false
	b.Reset()
	if err := page.ExecuteTemplate(&b, "page.html", v); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(b.String(), `/browse/youtube/history.js`) || strings.Contains(b.String(), `?history=1`) {
		t.Fatal("history exposed when disabled")
	}
}
