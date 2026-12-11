package web

import (
	"directfin/internal/identity"
	"directfin/internal/library"
	"testing"
)

func TestCastReceiverResource(t *testing.T) {
	for _, tc := range []struct {
		path         string
		kind         identity.CastKind
		item, source string
		ok           bool
	}{
		{"movie/m/s", identity.CastMovie, "m", "s", true},
		{"episode/e/s", identity.CastEpisode, "e", "s", true},
		{"local-audio/t", identity.CastLocalAudio, "t", "", true},
		{"remote-audio/yt:abcdefghijk", identity.CastRemoteAudio, "yt:abcdefghijk", "", true},
		{"local-artwork/a", identity.CastLocalArtwork, "a", "", true},
		{"remote-artwork/yt:abcdefghijk", identity.CastRemoteArtwork, "yt:abcdefghijk", "", true},
		{path: "movie/m", ok: false}, {path: "local-audio/t/s", ok: false}, {path: "movie//s", ok: false}, {path: "episode/e/s/extra", ok: false}, {path: "lyrics/t", ok: false}, {path: "movie/m/", ok: false},
	} {
		r, ok := castReceiverResource(castReceiverPrefix + tc.path)
		if ok != tc.ok || (ok && (r.Kind != tc.kind || r.Item != tc.item || r.Source != tc.source)) {
			t.Fatalf("unexpected resource for %s: %v %v", tc.path, r, ok)
		}
	}
}
func TestCastVideoResource(t *testing.T) {
	x := &library.Index{Items: map[string]*library.Item{"m": {ID: "m", Type: "Movie", Files: []string{"movie.mp4"}}, "e": {ID: "e", Type: "Episode", Files: []string{"episode.mp4"}}}}
	r := identity.CastResource{Kind: identity.CastMovie, Item: "m", Source: library.ID("movie.mp4")}
	if castVideoFile(x, r) != "movie.mp4" {
		t.Fatal("movie unavailable")
	}
	r.Kind = identity.CastEpisode
	if castVideoFile(x, r) != "" {
		t.Fatal("wrong category accepted")
	}
	r.Item, r.Source = "e", library.ID("episode.mp4")
	if castVideoFile(x, r) != "episode.mp4" {
		t.Fatal("episode unavailable")
	}
	r.Source = library.ID("other.mp4")
	if castVideoFile(x, r) != "" {
		t.Fatal("wrong source accepted")
	}
}
