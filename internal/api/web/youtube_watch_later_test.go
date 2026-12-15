package web

import (
	"bytes"
	"directfin/internal/api/invidious"
	"directfin/internal/invidiousaccount"
	"net/url"
	"strings"
	"testing"
)

func TestYoutubeWatchLaterForm(t *testing.T) {
	base := url.Values{"csrf": {"nonce"}, "op": {"add"}, "video": {"abcdefghijk"}, "return": {"watch"}}
	op, id, target, ok := parseWatchLaterForm(base)
	if !ok || op != "add" || id != "abcdefghijk" || target != youtubeRoot+"?v=abcdefghijk" {
		t.Fatal(op, id, target, ok)
	}
	base.Set("op", "remove")
	base.Set("return", "list")
	_, _, target, ok = parseWatchLaterForm(base)
	if !ok || target != watchLaterPageURL {
		t.Fatal(target, ok)
	}
	for _, tc := range []struct{ key, value string }{{"video", "df12345678B"}, {"video", "bad"}, {"op", "delete"}, {"return", "https://evil.example"}, {"op", "add"}, {"user", "other"}} {
		copy := url.Values{}
		for k, vs := range base {
			copy[k] = append([]string(nil), vs...)
		}
		copy.Set(tc.key, tc.value)
		if _, _, _, ok := parseWatchLaterForm(copy); ok {
			t.Fatal("accepted", tc)
		}
	}
	base.Add("csrf", "other")
	if _, _, _, ok := parseWatchLaterForm(base); ok {
		t.Fatal("duplicate accepted")
	}
	for _, raw := range []string{"watch_later=1", "watch_later=1&page=2"} {
		q, _ := url.ParseQuery(raw)
		if !validWatchLaterPage(q) {
			t.Fatal(raw)
		}
	}
	for _, raw := range []string{"watch_later=0", "watch_later=1&v=abcdefghijk", "watch_later=1&playlist=x", "watch_later=1&watch_later=1"} {
		q, _ := url.ParseQuery(raw)
		if validWatchLaterPage(q) {
			t.Fatal(raw)
		}
	}
}

func TestYoutubeWatchLaterTemplate(t *testing.T) {
	v := youtubeView{view: view{Active: "youtube", Youtube: true, AccountCSRF: "nonce", SearchAction: youtubeRoot}, WatchLaterEnabled: true, WatchLaterPage: true,
		WatchLaterEntries: []invidiousaccount.Entry{{VideoID: "abcdefghijk", Title: "<script>bad</script>", Author: "Channel"}}}
	render := func() string {
		t.Helper()
		var b bytes.Buffer
		if err := page.ExecuteTemplate(&b, "page.html", v); err != nil {
			t.Fatal(err)
		}
		return b.String()
	}
	s := render()
	for _, want := range []string{`href="/browse/youtube/?watch_later=1" aria-current="page"`, `aria-label="Watch Later videos"`, `name="op" value="remove"`, `name="video" value="abcdefghijk"`, `name="return" value="list"`, `name="csrf" value="nonce"`} {
		if !strings.Contains(s, want) {
			t.Fatal("missing", want)
		}
	}
	if strings.Contains(s, "<script>bad</script>") {
		t.Fatal("unescaped title")
	}
	v.WatchLaterPage = false
	v.WatchLaterEntries = nil
	v.Watch = &invidious.WebPlayable{WebVideo: invidious.WebVideo{ID: "abcdefghijk"}, Token: "opaque"}
	v.WatchLaterReady = true
	s = render()
	if !strings.Contains(s, `id="youtube-watch-later"`) || !strings.Contains(s, `Save to Watch Later`) || !strings.Contains(s, `src="/browse/youtube/watch-later.js"`) {
		t.Fatal("save controls missing")
	}
	v.WatchLaterSaved = true
	if !strings.Contains(render(), `Remove from Watch Later`) {
		t.Fatal("remove control missing")
	}
	v.WatchLaterReady = false
	if strings.Contains(render(), `id="youtube-watch-later"`) {
		t.Fatal("failed read enabled mutation")
	}
	v.WatchLaterEnabled = false
	if strings.Contains(render(), `/browse/youtube/watch_later`) || strings.Contains(render(), `?watch_later=1`) {
		t.Fatal("disabled feature visible")
	}
}
