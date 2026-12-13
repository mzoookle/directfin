package web

import (
	"bytes"
	"directfin/internal/api/invidious"
	"directfin/internal/invidiousaccount"
	"strings"
	"testing"
)

func TestYoutubePlaylistsTemplate(t *testing.T) {
	const id = "IVPLdf0123456789abcdef0123456789abcdef"
	p := invidiousaccount.Playlist{ID: id, Title: "<script>bad</script>", Entries: []invidiousaccount.Entry{{ID: "0123456789abcdef0123456789abcdef", VideoID: "abcdefghijk", Title: "Video", Author: "Channel"}}}
	v := youtubeView{view: view{Active: "youtube", Youtube: true, AccountCSRF: "nonce", SearchAction: youtubeRoot}, PlaylistsEnabled: true, PlaylistsPage: true, Playlists: []invidiousaccount.Playlist{p}}
	render := func() string {
		t.Helper()
		var b bytes.Buffer
		if err := page.ExecuteTemplate(&b, "page.html", v); err != nil {
			t.Fatal(err)
		}
		s := b.String()
		if strings.Contains(s, "<script>bad</script>") {
			t.Fatal("unescaped playlist title")
		}
		return s
	}
	s := render()
	for _, want := range []string{`href="/browse/youtube/?playlists=1" aria-current="page"`, `href="/browse/youtube/?playlist=` + id + `"`, `name="op" value="create"`, `name="csrf" value="nonce"`} {
		if !strings.Contains(s, want) {
			t.Fatalf("missing %s", want)
		}
	}
	v.Playlist = &p
	s = render()
	for _, want := range []string{`name="op" value="rename"`, `name="op" value="delete"`, `name="confirm" value="yes" required`, `name="op" value="remove"`, `href="/browse/youtube/?v=abcdefghijk"`, `name="entry" value="0123456789abcdef0123456789abcdef"`} {
		if !strings.Contains(s, want) {
			t.Fatalf("missing %s", want)
		}
	}
	v.PlaylistsPage = false
	v.Playlist = nil
	v.Watch = &invidious.WebPlayable{WebVideo: invidious.WebVideo{ID: "abcdefghijk"}, Token: "opaque"}
	s = render()
	if !strings.Contains(s, `name="video" value="abcdefghijk"`) || !strings.Contains(s, `<option value="`+id+`">`) {
		t.Fatal("missing watch playlist control")
	}
	v.PlaylistsEnabled = false
	s = render()
	if strings.Contains(s, `action="/browse/youtube/playlists"`) || strings.Contains(s, `href="/browse/youtube/?playlists=1"`) {
		t.Fatal("disabled playlist feature visible")
	}
}
