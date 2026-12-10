package subsonic

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

func TestResolveRemoteCastTrack(t *testing.T) {
	const id = "yt:abcdefghijk"
	var requests atomic.Int32
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		switch r.URL.Path {
		case "/api/v1/videos/abcdefghijk":
			fmt.Fprint(w, `{"videoId":"abcdefghijk","title":"Video title","author":"Uploader","lengthSeconds":120,"adaptiveFormats":[{"type":"audio/mp4; codecs=\"mp4a.40.2\"","url":"/videoplayback?sig=secret","bitrate":"128000"}]}`)
		case "/api/v1/videos/abcdefghij2":
			fmt.Fprint(w, `{"videoId":"abcdefghij2","title":"Unsupported","author":"Artist","lengthSeconds":120,"adaptiveFormats":[{"type":"audio/webm; codecs=\"opus\"","url":"/videoplayback"}]}`)
		default:
			t.Error("unexpected upstream request")
			http.NotFound(w, r)
		}
	}))
	defer up.Close()
	ctx := context.Background()
	p := NewRemoteMusic(up.URL, "combined")
	if got, err := p.ResolveTrack(ctx, id); err != nil || got.ID != id || got.Title != "Video title" || got.Artist != "Uploader" || got.Catalog {
		t.Fatalf("fallback metadata: %#v, %v", got, err)
	}
	p = NewRemoteMusic(up.URL, "combined", "http://catalog.example")
	p.catalog.remember(catalogSong{ID: "abcdefghijk", Title: "Album track", Artist: "Artist", Album: "Record", Duration: 120})
	if got, err := p.ResolveTrack(ctx, id); err != nil || got.ID != id || got.Title != "Album track" || got.Artist != "Artist" || got.Album != "Record" || !got.Catalog {
		t.Fatalf("catalog metadata: %#v, %v", got, err)
	}
	before := requests.Load()
	for _, bad := range []string{"local", "https://example.org/", "yt:../bad", "yt:abcdefghijk/extra"} {
		if _, err := p.ResolveTrack(ctx, bad); err == nil {
			t.Fatal("accepted invalid remote ID")
		}
	}
	var disabled *RemoteMusic
	if _, err := disabled.ResolveTrack(ctx, id); err == nil || requests.Load() != before {
		t.Fatal("disabled or invalid ID reached upstream")
	}
	if _, err := p.ResolveTrack(ctx, "yt:abcdefghij2"); err == nil {
		t.Fatal("accepted incompatible audio format")
	}
}
