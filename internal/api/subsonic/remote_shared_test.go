package subsonic

import (
	"context"
	"directfin/internal/library"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestRemoteSharedMatching(t *testing.T) {
	local := &library.Track{Title: "Don’t Stop", Artist: "The Band", Album: "First Album"}
	if !MusicTrackMatches("The Band Don't Stop", local) || MusicTrackMatches("The Band Unknown", local) {
		t.Fatal("cross-field search")
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `[{"type":"video","videoId":"abcdefghij1","title":"The Band — Don't Stop (Official Audio)","author":"The Band - Topic","lengthSeconds":120},{"type":"video","videoId":"abcdefghij2","title":"Don't Stop (Live)","author":"The Band","lengthSeconds":125},{"type":"video","videoId":"abcdefghij3","title":"Don't Stop","author":"Other Artist","lengthSeconds":123},{"type":"video","videoId":"abcdefghij4","title":"Another Song (Official Video)","author":"The Band","lengthSeconds":130},{"type":"video","videoId":"abcdefghij5","title":"The Band - Another Song","author":"The Band - Topic","lengthSeconds":130}]`)
	}))
	defer srv.Close()
	p := NewRemoteMusic(srv.URL, "combined")
	got := p.SearchWeb(context.Background(), "The Band", []*library.Track{local})
	if len(got) != 3 || got[0].ID != "yt:abcdefghij2" || got[1].ID != "yt:abcdefghij3" || got[2].ID != "yt:abcdefghij4" {
		t.Fatalf("unexpected matches: %+v", got)
	}
	fallback := NewRemoteMusic(srv.URL, "fallback")
	if got := fallback.SearchWeb(context.Background(), "The Band", []*library.Track{local}); len(got) != 0 {
		t.Fatal("fallback queried despite local result")
	}
	var disabled *RemoteMusic
	if got := disabled.SearchWeb(context.Background(), "The Band", nil); len(got) != 0 {
		t.Fatal("disabled returned results")
	}
	if err := p.StreamTrack(httptest.NewRecorder(), httptest.NewRequest("GET", "/", nil), "yt:../admin"); err == nil {
		t.Fatal("invalid stream id")
	}
	if err := p.CoverTrack(httptest.NewRecorder(), httptest.NewRequest("GET", "/", nil), "yt:../admin"); err == nil {
		t.Fatal("invalid artwork id")
	}
}
