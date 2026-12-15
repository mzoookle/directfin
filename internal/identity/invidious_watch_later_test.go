package identity

import (
	"directfin/internal/invidiousaccount"
	"errors"
	"fmt"
	"strings"
	"testing"
)

func TestWatchLaterLifecycle(t *testing.T) {
	get := invidiousaccount.PlaylistChange{WatchLater: true, Op: "get"}
	rows, visible, err := applyWatchLater(nil, get)
	if err != nil || len(rows) != 0 || len(visible) != 1 || visible[0].Entries == nil {
		t.Fatal(rows, visible, err)
	}
	video := invidiousaccount.Entry{ID: strings.Repeat("a", 32), VideoID: "abcdefghijk", Title: "Video", Listed: true}
	add := invidiousaccount.PlaylistChange{WatchLater: true, Op: "add", Entry: video, Updated: 2}
	rows, _, err = applyWatchLater(rows, add)
	if err != nil || len(rows) != 1 || len(rows[0].Entries) != 1 {
		t.Fatal(rows, err)
	}
	add.Entry.ID = strings.Repeat("b", 32)
	rows, _, err = applyWatchLater(rows, add)
	if err != nil || len(rows[0].Entries) != 1 || rows[0].Entries[0] != video {
		t.Fatal(rows, err)
	}
	add.Entry.VideoID = "abcdefghij2"
	rows, _, err = applyWatchLater(rows, add)
	if err != nil || rows[0].Entries[0].VideoID != add.Entry.VideoID {
		t.Fatal(rows, err)
	}
	remove := invidiousaccount.PlaylistChange{WatchLater: true, Op: "remove", VideoID: video.VideoID, Updated: 3}
	rows, _, err = applyWatchLater(rows, remove)
	if err != nil || len(rows[0].Entries) != 1 {
		t.Fatal(rows, err)
	}
	rows, _, err = applyWatchLater(rows, remove)
	if err != nil || len(rows[0].Entries) != 1 {
		t.Fatal(rows, err)
	}
	remove.VideoID = add.Entry.VideoID
	rows, visible, err = applyWatchLater(rows, remove)
	if err != nil || len(rows) != 0 || len(visible) != 1 || len(visible[0].Entries) != 0 {
		t.Fatal(rows, visible, err)
	}
}

func TestWatchLaterBoundsAndGuards(t *testing.T) {
	c := invidiousaccount.PlaylistChange{WatchLater: true, Op: "add", Updated: 2, Entry: invidiousaccount.Entry{ID: strings.Repeat("f", 32), VideoID: "abcdefghijk", Title: "Video", Listed: true}}
	for _, bad := range []invidiousaccount.PlaylistChange{
		{WatchLater: true, Op: "delete", ID: invidiousaccount.WatchLaterID},
		{WatchLater: true, Op: "rename", Title: "New"},
		{WatchLater: true, Op: "remove", VideoID: "df12345678B", Updated: 2},
		{WatchLater: true, Op: "get", RemoteOnly: true},
	} {
		if bad.Valid() {
			t.Fatalf("accepted invalid change: %+v", bad)
		}
	}
	p := invidiousaccount.Playlist{ID: invidiousaccount.WatchLaterID, Title: "Watch Later", Updated: 1, Entries: []invidiousaccount.Entry{}}
	for i := 0; i < invidiousaccount.PlaylistTrackLimit; i++ {
		p.Entries = append(p.Entries, invidiousaccount.Entry{ID: fmt.Sprintf("%032x", i), VideoID: fmt.Sprintf("%011d", i), Title: "Video", Listed: true})
	}
	if _, _, err := applyWatchLater([]invidiousaccount.Playlist{p}, c); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	p.Entries[0].VideoID = "df12345678B"
	if _, _, err := applyWatchLater([]invidiousaccount.Playlist{p}, invidiousaccount.PlaylistChange{WatchLater: true, Op: "get"}); !errors.Is(err, ErrInvalid) {
		t.Fatal(err)
	}
}
