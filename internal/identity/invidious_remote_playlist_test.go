package identity

import (
	"directfin/internal/invidiousaccount"
	"errors"
	"strings"
	"testing"
)

func TestRemoteOnlyPlaylistChanges(t *testing.T) {
	id := "IVPLdf" + strings.Repeat("a", 32)
	local := invidiousaccount.Entry{ID: strings.Repeat("b", 32), VideoID: "df12345678B", Title: "Local"}
	remote := invidiousaccount.Entry{ID: strings.Repeat("c", 32), VideoID: "abcdefghijk", Title: "Remote", Listed: true}
	duplicate := remote
	duplicate.ID = strings.Repeat("d", 32)
	rows := []invidiousaccount.Playlist{{ID: id, Title: "Mixed", Updated: 1, Entries: []invidiousaccount.Entry{remote, local, duplicate}}}
	q := invidiousPlaylistRequest{change: invidiousaccount.PlaylistChange{Op: "delete", ID: id, RemoteOnly: true}}
	for _, allowed := range []bool{false, true} {
		if _, _, err := q.apply(rows, allowed); !errors.Is(err, ErrInvidiousDenied) {
			t.Fatal("mixed deletion", err)
		}
	}
	q.change = invidiousaccount.PlaylistChange{Op: "reorder", ID: id, Updated: 2, RemoteOnly: true, ExpectedOrder: []string{remote.ID, local.ID, duplicate.ID}, Order: []string{duplicate.ID, local.ID, remote.ID}}
	for _, allowed := range []bool{false, true} {
		if _, _, err := q.apply(rows, allowed); !errors.Is(err, ErrInvidiousDenied) {
			t.Fatal("mixed reorder", err)
		}
	}
	if len(rows[0].Entries) != 3 || rows[0].Entries[1] != local {
		t.Fatal("mutation on refusal")
	}
	rows[0].Entries = []invidiousaccount.Entry{remote, duplicate}
	q.change.ExpectedOrder = []string{remote.ID, duplicate.ID}
	q.change.Order = []string{duplicate.ID, remote.ID}
	if !q.change.Valid() {
		t.Fatal("valid reorder rejected")
	}
	stored, _, err := q.apply(rows, false)
	if err != nil || stored[0].Entries[0] != duplicate {
		t.Fatal(stored, err)
	}
	if _, _, err = q.apply(stored, false); !errors.Is(err, ErrConflict) {
		t.Fatal("stale reorder", err)
	}
	q.change = invidiousaccount.PlaylistChange{Op: "delete", ID: id, RemoteOnly: true}
	stored, _, err = q.apply(stored, false)
	if err != nil || len(stored) != 0 {
		t.Fatal(stored, err)
	}
	q.change = invidiousaccount.PlaylistChange{Op: "list", RemoteOnly: true}
	if q.change.Valid() {
		t.Fatal("invalid flag accepted")
	}
}
