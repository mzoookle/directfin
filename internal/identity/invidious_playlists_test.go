package identity

import (
	"directfin/internal/invidiousaccount"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
)

func TestInvidiousPlaylistChanges(t *testing.T) {
	id := "IVPLdf" + strings.Repeat("a", 32)
	q := invidiousPlaylistRequest{change: invidiousaccount.PlaylistChange{Op: "create", ID: id, Title: "Favorites", Updated: 1}}
	rows, visible, err := q.apply(nil, true)
	if err != nil || len(visible) != 1 || !visible[0].Valid() {
		t.Fatal(rows, visible, err)
	}
	local := invidiousaccount.Entry{ID: strings.Repeat("b", 32), VideoID: "df12345678B", Title: "Owned", Duration: 120}
	remote := invidiousaccount.Entry{ID: strings.Repeat("c", 32), VideoID: "abcdefghijk", Title: "Remote", Duration: 120, Listed: true}
	dup := local
	dup.ID = strings.Repeat("d", 32)
	q.change = invidiousaccount.PlaylistChange{Op: "add", ID: id, Entry: local, Updated: 2}
	if _, _, err = q.apply(rows, false); !errors.Is(err, ErrInvidiousDenied) {
		t.Fatal(err)
	}
	for _, e := range []invidiousaccount.Entry{local, remote, dup} {
		q.change.Entry = e
		rows, _, err = q.apply(rows, true)
		if err != nil {
			t.Fatal(err)
		}
	}
	q.change = invidiousaccount.PlaylistChange{Op: "get", ID: id}
	_, visible, err = q.apply(rows, false)
	if err != nil || len(visible[0].Entries) != 1 || visible[0].Entries[0] != remote || len(rows[0].Entries) != 3 {
		t.Fatal(visible, err)
	}
	q.change = invidiousaccount.PlaylistChange{Op: "remove", ID: id, EntryID: local.ID, Updated: 3}
	rows, _, err = q.apply(rows, false)
	if err != nil || len(rows[0].Entries) != 3 {
		t.Fatal(rows, err)
	}
	rows, _, err = q.apply(rows, true)
	if err != nil || len(rows[0].Entries) != 2 || rows[0].Entries[0] != remote || rows[0].Entries[1] != dup {
		t.Fatal(rows, err)
	}
	raw, _ := json.Marshal(rows)
	if _, err = decodeInvidiousPlaylists(raw); err != nil {
		t.Fatal(err)
	}
	q.change = invidiousaccount.PlaylistChange{Op: "get", ID: "IVPLdf" + strings.Repeat("e", 32)}
	if _, _, err = q.apply(rows, true); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	q.change = invidiousaccount.PlaylistChange{Op: "delete", ID: id}
	rows, _, err = q.apply(rows, true)
	if err != nil || len(rows) != 0 {
		t.Fatal(rows, err)
	}
}

func TestInvidiousPlaylistBounds(t *testing.T) {
	id := "IVPLdf" + strings.Repeat("a", 32)
	rows := []invidiousaccount.Playlist{{ID: id, Title: "Full", Updated: 1, Entries: []invidiousaccount.Entry{}}}
	for i := 0; i < invidiousaccount.PlaylistTrackLimit; i++ {
		rows[0].Entries = append(rows[0].Entries, invidiousaccount.Entry{ID: fmt.Sprintf("%032x", i), VideoID: "abcdefghijk", Title: "Remote", Listed: true})
	}
	q := invidiousPlaylistRequest{change: invidiousaccount.PlaylistChange{Op: "add", ID: id, Updated: 2, Entry: invidiousaccount.Entry{ID: strings.Repeat("f", 32), VideoID: "abcdefghijk", Title: "Remote", Listed: true}}}
	if _, _, err := q.apply(rows, true); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	rows[0].Entries = append(rows[0].Entries, rows[0].Entries[0])
	raw, _ := json.Marshal(rows)
	if _, err := decodeInvidiousPlaylists(raw); !errors.Is(err, ErrInvalid) {
		t.Fatal(err)
	}
}

func TestInvidiousPlaylistManagement(t *testing.T) {
	id := "IVPLdf" + strings.Repeat("a", 32)
	local := invidiousaccount.Entry{ID: strings.Repeat("b", 32), VideoID: "df12345678B", Title: "Owned"}
	remote := invidiousaccount.Entry{ID: strings.Repeat("c", 32), VideoID: "abcdefghijk", Title: "Remote", Listed: true}
	dup := remote
	dup.ID = strings.Repeat("d", 32)
	rows := []invidiousaccount.Playlist{{ID: id, Title: "Old", Updated: 1, Entries: []invidiousaccount.Entry{local, remote, dup}}}
	q := invidiousPlaylistRequest{change: invidiousaccount.PlaylistChange{Op: "rename", ID: id, Title: "New", Updated: 2}}
	rows, visible, err := q.apply(rows, false)
	if err != nil || visible[0].Title != "New" || len(rows[0].Entries) != 3 || len(visible[0].Entries) != 2 {
		t.Fatal(rows, visible, err)
	}
	q.change = invidiousaccount.PlaylistChange{Op: "reorder", ID: id, ExpectedOrder: []string{local.ID, remote.ID, dup.ID}, Order: []string{dup.ID, local.ID, remote.ID}, Updated: 3}
	if !q.change.Valid() {
		t.Fatal("invalid fixture")
	}
	if _, _, err = q.apply(rows, false); !errors.Is(err, ErrInvidiousDenied) {
		t.Fatal(err)
	}
	rows, visible, err = q.apply(rows, true)
	if err != nil || visible[0].Entries[0] != dup || visible[0].Entries[1] != local || visible[0].Entries[2] != remote {
		t.Fatal(visible, err)
	}
	if _, _, err = q.apply(rows, true); !errors.Is(err, ErrConflict) {
		t.Fatal("stale order", err)
	}
	q.change.ExpectedOrder = []string{dup.ID, local.ID, remote.ID}
	q.change.Order = []string{remote.ID, dup.ID, local.ID}
	// Concurrent addition invalidates an otherwise valid permutation.
	extra := remote
	extra.ID = strings.Repeat("e", 32)
	rows[0].Entries = append(rows[0].Entries, extra)
	if _, _, err = q.apply(rows, true); !errors.Is(err, ErrConflict) {
		t.Fatal("stale membership", err)
	}
	if len(rows[0].Entries) != 4 || rows[0].Entries[0] != dup {
		t.Fatal("mutation on conflict")
	}
}
