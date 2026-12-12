package identity

import (
	"crypto/sha256"
	"directfin/internal/invidiousaccount"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
)

func TestInvidiousSubscriptionBounds(t *testing.T) {
	rows := make([]invidiousaccount.Subscription, 0, invidiousaccount.SubscriptionLimit)
	for i := 0; i < invidiousaccount.SubscriptionLimit; i++ {
		rows = append(rows, invidiousaccount.Subscription{Author: "Artist", AuthorID: fmt.Sprintf("UC%022d", i)})
	}
	q := invidiousSubscriptionRequest{invidiousHistoryRequest: invidiousHistoryRequest{op: "add"}, row: invidiousaccount.Subscription{Author: "New", AuthorID: "UCabcdefghijklmnopqrstuv"}}
	if _, err := q.apply(rows, true); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	q.row = rows[0]
	q.row.Author = "Updated"
	out, err := q.apply(rows, true)
	if err != nil || len(out) != len(rows) || out[0].Author != "Updated" {
		t.Fatal(err)
	}
	raw, err := json.Marshal(out)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := decodeInvidiousSubscriptions(raw); err != nil || len(got) != len(rows) {
		t.Fatal(err)
	}
	raw, _ = json.Marshal([]invidiousaccount.Subscription{rows[0], rows[0]})
	if _, err := decodeInvidiousSubscriptions(raw); !errors.Is(err, ErrInvalid) {
		t.Fatal(err)
	}
	local := invidiousaccount.Subscription{Author: "Private", AuthorID: "UCdf1234567890123456789B"}
	if !local.Valid() || !invidiousaccount.LocalArtist(local.AuthorID) {
		t.Fatal("local ID")
	}
	q.op = "list"
	out, err = q.apply([]invidiousaccount.Subscription{local, rows[0]}, false)
	if err != nil || len(out) != 1 || out[0] != rows[0] {
		t.Fatal(out, err)
	}
}

func TestInvidiousSubscriptionPermissions(t *testing.T) {
	digest := sha256.Sum256([]byte("key"))
	u := User{ID: strings.Repeat("a", 32), Role: RoleMember, Revision: 1}
	r := invidiousRecord{Allowed: true, Revision: 1, Digest: digest[:]}
	q := invidiousSubscriptionRequest{invidiousHistoryRequest: invidiousHistoryRequest{id: u.ID, revision: u.Revision, digest: digest, op: "add", localEnabled: true}, row: invidiousaccount.Subscription{Author: "Private", AuthorID: "UCdf1234567890123456789B"}}
	if _, err := q.access(u, r, LibraryRemoteMusic); err != ErrInvidiousDenied {
		t.Fatal(err)
	}
	if local, err := q.access(u, r, LibraryRemoteMusic|LibraryLocalMusic); err != nil || !local {
		t.Fatal(local, err)
	}
	q.op = "delete"
	if local, err := q.access(u, r, LibraryRemoteMusic); err != nil || local {
		t.Fatal(local, err)
	}
	q.revision++
	if _, err := q.access(u, r, LibraryAll); err != ErrUnauthorized {
		t.Fatal(err)
	}
}
