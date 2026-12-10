package subsonic

import (
	"context"
	"directfin/internal/library"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

const browseArtistID = "UCabcdefghijklmnopqrstuv"
const browseAlbumID = "MPREb_example123"

func TestCatalogDiscoveryAndAlbum(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/artists":
			if r.URL.Query().Get("q") != "Artist" {
				t.Error("wrong search")
			}
			fmt.Fprintf(w, `{"artists":[{"id":%q,"name":"Artist"},{"id":"https://bad","name":"Invalid"}]}`, browseArtistID)
		case "/v1/albums":
			fmt.Fprintf(w, `{"albums":[{"id":%q,"title":"Album","artist":"Artist","artistId":%q,"year":2001}]}`, browseAlbumID, browseArtistID)
		case "/v1/artist":
			fmt.Fprintf(w, `{"artist":{"id":%q,"name":"Artist"},"albums":[{"id":%q,"title":"Album","artist":"Artist","artistId":%q}]}`, browseArtistID, browseAlbumID, browseArtistID)
		case "/v1/album":
			fmt.Fprintf(w, `{"album":{"id":%q,"title":"Album","artist":"Artist","artistId":%q,"year":2001},"songs":[{"videoId":"abcdefghij1","title":"Second","artist":"Artist","durationSeconds":201,"trackNumber":2},{"videoId":"abcdefghijk","title":"First","artist":"Artist","durationSeconds":120,"trackNumber":1},{"videoId":"bad","title":"Invalid","artist":"Artist","durationSeconds":120,"trackNumber":3}]}`, browseAlbumID, browseArtistID)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	p := NewRemoteMusic(srv.URL, "combined", srv.URL)
	ctx := context.Background()
	ar, al := p.Discover(ctx, "Artist", true, true)
	if len(ar) != 1 || len(al) != 1 || ar[0].Key() != artistPrefix+browseArtistID || al[0].Key() != albumPrefix+browseAlbumID {
		t.Fatalf("discovery: %+v %+v", ar, al)
	}
	artist, releases, err := p.BrowseArtist(ctx, ar[0].Key())
	if err != nil || artist.Name != "Artist" || len(releases) != 1 {
		t.Fatalf("artist: %+v %+v %v", artist, releases, err)
	}
	local := &library.Track{ID: "local", Title: "First", Artist: "Artist", Album: "Album", Duration: 121, Year: 2001}
	wrong := &library.Track{ID: "other", Title: "Second", Artist: "Artist", Album: "Other", Duration: 201}
	m := &library.Music{Tracks: map[string]*library.Track{"local": local, "other": wrong}}
	album, tracks, err := p.BrowseAlbum(ctx, al[0].Key(), m)
	if err != nil || album.Title != "Album" || len(tracks) != 2 || tracks[0].Local != local || tracks[1].Local != nil || tracks[1].Remote.ID != "yt:abcdefghij1" {
		t.Fatalf("album: %+v %+v %v", album, tracks, err)
	}
	song := tracks[1].RemoteSong()
	if song["albumId"] != albumPrefix+browseAlbumID || song["artistId"] != artistPrefix+browseArtistID || song["track"] != 2 {
		t.Fatalf("song: %+v", song)
	}
	if _, _, err = p.BrowseAlbum(ctx, "ytalbum:../../other", m); err == nil {
		t.Fatal("invalid id accepted")
	}
	if len(p.AlbumsForLocalArtist(ctx, "Artist")) != 1 {
		t.Fatal("local artist discovery")
	}
	fallback := NewRemoteMusic(srv.URL, "fallback", srv.URL)
	ar, al = fallback.DiscoverWeb(ctx, "Artist", 1, 1)
	if len(ar) != 0 || len(al) != 0 {
		t.Fatal("fallback ignored local matches")
	}
	var disabled *RemoteMusic
	if ar, al = disabled.Discover(ctx, "Artist", true, true); len(ar) != 0 || len(al) != 0 {
		t.Fatal("disabled discovery")
	}
}
func TestCatalogDiscoveryUnavailable(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Error(w, "unavailable", 503) }))
	defer srv.Close()
	p := NewRemoteMusic(srv.URL, "combined", srv.URL)
	ar, al := p.Discover(context.Background(), "Artist", true, true)
	if len(ar) != 0 || len(al) != 0 {
		t.Fatal("failed discovery returned results")
	}
	if _, _, err := p.BrowseArtist(context.Background(), artistPrefix+browseArtistID); err == nil {
		t.Fatal("failed browse succeeded")
	}
}
