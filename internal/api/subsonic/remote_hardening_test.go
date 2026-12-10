package subsonic

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestRemoteStreamsDoNotStarveMetadata(t *testing.T) {
	started := make(chan struct{}, remoteStreamSlots)
	stop := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/videos/abcdefghijk":
			fmt.Fprint(w, `{"videoId":"abcdefghijk","title":"Track","author":"Artist","lengthSeconds":120,"adaptiveFormats":[{"type":"audio/mp4; codecs=\"mp4a.40.2\"","url":"/videoplayback?sig=fixture","bitrate":"128000"}]}`)
		case "/videoplayback":
			w.Header().Set("Content-Type", "audio/mp4")
			w.WriteHeader(http.StatusOK)
			w.(http.Flusher).Flush()
			started <- struct{}{}
			select {
			case <-stop:
			case <-r.Context().Done():
			}
		case "/api/v1/search":
			fmt.Fprint(w, `[{"type":"video","videoId":"abcdefghijk","title":"Track","author":"Artist","lengthSeconds":120}]`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	p := NewRemoteMusic(srv.URL, "combined")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	var wg sync.WaitGroup
	errs := make(chan error, remoteStreamSlots)
	var stopOnce sync.Once
	finish := func() { stopOnce.Do(func() { close(stop) }); wg.Wait() }
	defer finish()
	for i := 0; i < remoteStreamSlots; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs <- p.StreamTrack(httptest.NewRecorder(), httptest.NewRequest("GET", "/", nil).WithContext(ctx), "yt:abcdefghijk")
		}()
	}
	for i := 0; i < remoteStreamSlots; i++ {
		select {
		case <-started:
		case err := <-errs:
			t.Fatalf("stream ended early: %v", err)
		case <-ctx.Done():
			t.Fatal("stream startup timeout")
		}
	}
	if len(p.slots) != 0 || len(p.streamSlots) != remoteStreamSlots {
		t.Fatal("unexpected permit accounting")
	}
	if p.metadata.Transport == p.media.Transport {
		t.Fatal("metadata and audio share transport")
	}
	if got := p.search(ctx, "Track", nil); len(got) != 1 {
		t.Fatalf("metadata starved: %#v", got)
	}
	if err := p.StreamTrack(httptest.NewRecorder(), httptest.NewRequest("GET", "/", nil).WithContext(ctx), "yt:abcdefghijk"); err == nil {
		t.Fatal("accepted excess stream")
	}
	finish()
	for i := 0; i < remoteStreamSlots; i++ {
		if err := <-errs; err != nil {
			t.Fatalf("stream failed: %v", err)
		}
	}
	if len(p.slots) != 0 || len(p.streamSlots) != 0 {
		t.Fatal("permits not released")
	}
}

func TestRemoteInvalidRangeDoesNotContactUpstream(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls.Add(1); http.Error(w, "unexpected", 500) }))
	defer srv.Close()
	p := NewRemoteMusic(srv.URL, "combined")
	r := httptest.NewRequest("GET", "/", nil)
	r.Header.Set("Range", "bytes=0-1,3-4")
	w := httptest.NewRecorder()
	if err := p.StreamTrack(w, r, "yt:abcdefghijk"); err != nil || w.Code != 416 || calls.Load() != 0 {
		t.Fatalf("invalid range: %v, %d, calls %d", err, w.Code, calls.Load())
	}
}

func TestRemoteCatalogCacheSanitizesOptionalFields(t *testing.T) {
	c := newMusicCatalog("https://catalog.example")
	huge := strings.Repeat("x", remoteJSONLimit/4)
	s := catalogSong{ID: "abcdefghijk", Title: "Title", Artist: "Artist", Duration: 120, ArtistID: huge, AlbumID: huge, Artwork: huge}
	c.remember(s)
	got, ok := c.lookup(s.ID)
	if !ok || got.ArtistID != "" || got.AlbumID != "" || got.Artwork != "" {
		t.Fatal("oversized optional data retained")
	}
	s.ArtistID = "UCabcdefghijklmnopqrstuv"
	s.AlbumID = "MPREb_abc"
	s.Artwork = "https://lh3.googleusercontent.com/a"
	c.remember(s)
	got, ok = c.lookup(s.ID)
	if !ok || got.ArtistID != s.ArtistID || got.AlbumID != s.AlbumID || got.Artwork != s.Artwork {
		t.Fatal("valid data lost")
	}
	s.ID = "abcdefghij2"
	s.Title = ""
	c.remember(s)
	if _, ok = c.lookup(s.ID); ok {
		t.Fatal("invalid song cached")
	}
}

func TestRemoteCanceledContextDoesNotAcquire(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	slots := make(chan struct{}, 1)
	if acquireRemoteSlot(ctx, slots) || len(slots) != 0 {
		t.Fatal("canceled request acquired a slot")
	}
}
