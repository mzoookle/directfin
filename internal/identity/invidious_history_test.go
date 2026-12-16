package identity

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

func TestInvidiousHistoryBoundsAndPermissions(t *testing.T) {
	digest := sha256.Sum256([]byte("key"))
	u := User{ID: strings.Repeat("a", 32), Role: RoleMember, Revision: 1}
	r := invidiousRecord{Allowed: true, Revision: 1, Digest: digest[:]}
	q := invidiousHistoryRequest{id: u.ID, revision: u.Revision, digest: digest, op: "add", videoID: "df12345678B", localEnabled: true}
	if _, err := q.access(u, r, LibraryRemoteMusic); err != ErrInvidiousDenied {
		t.Fatalf("local access: %v", err)
	}
	if allowed, err := q.access(u, r, LibraryRemoteMusic|LibraryLocalMusic); err != nil || !allowed {
		t.Fatalf("local access: %v", err)
	}
	q.op = "list"
	ids, err := q.apply([]string{"df12345678B", "abcdefghijk"}, false)
	if err != nil || len(ids) != 1 || ids[0] != "abcdefghijk" {
		t.Fatal(ids, err)
	}
	q.revision++
	if _, err = q.access(u, r, LibraryAll); err != ErrUnauthorized {
		t.Fatal(err)
	}
	q.revision--
	q.op = "add"
	q.videoID = "abcdefghijk"
	ids = []string{"abcdefghijk", "abcdefghij2"}
	ids, err = q.apply(ids, true)
	if err != nil || len(ids) != 2 || ids[0] != q.videoID {
		t.Fatal(ids, err)
	}
	ids = make([]string, invidiousHistoryLimit)
	for i := range ids {
		ids[i] = fmt.Sprintf("%011d", i)
	}
	ids, err = q.apply(ids, true)
	if err != nil || len(ids) != invidiousHistoryLimit || ids[0] != q.videoID || ids[len(ids)-1] != fmt.Sprintf("%011d", invidiousHistoryLimit-2) {
		t.Fatal("history limit", err)
	}
	raw, _ := json.Marshal(ids)
	if got, err := decodeInvidiousHistory(raw); err != nil || len(got) != len(ids) {
		t.Fatal(err)
	}
	for _, raw := range []string{`null`, `["bad"]`, `["abcdefghijk","abcdefghijk"]`, strings.Repeat("x", invidiousHistoryBytes+1)} {
		if _, err := decodeInvidiousHistory([]byte(raw)); err == nil {
			t.Fatal("bad history accepted")
		}
	}
	q.op = "clear"
	ids, err = q.apply(ids, true)
	if err != nil || len(ids) != 0 {
		t.Fatal(ids, err)
	}
}

func TestHistoryLegacyAndTaggedBounds(t *testing.T) {
	ids, err := decodeInvidiousHistory([]byte(`["abcdefghijk","df12345678B","m:abcdefghijk"]`))
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		view  string
		local bool
		want  string
	}{
		{"music", true, "df12345678B,abcdefghijk"},
		{"music", false, "abcdefghijk"},
		{"combined", true, "abcdefghijk,df12345678B"},
		{"video", true, "abcdefghijk"},
	} {
		got, e := (invidiousHistoryRequest{op: "list", view: tc.view}).apply(ids, tc.local)
		if e != nil || strings.Join(got, ",") != tc.want {
			t.Fatal(tc, got, e)
		}
	}
	for _, bad := range []string{`["m:df12345678B"]`, `["m:abcdefghijk","m:abcdefghijk"]`, `["m:m:abcdefghijk"]`, `["m:"]`} {
		if _, err := decodeInvidiousHistory([]byte(bad)); err == nil {
			t.Fatal("accepted", bad)
		}
	}
	rows := make([]string, invidiousHistoryLimit)
	for i := range rows {
		rows[i] = fmt.Sprintf("m:%011d", i)
	}
	raw, err := json.Marshal(rows)
	if err != nil || len(raw) > invidiousHistoryBytes {
		t.Fatal("tagged history overflow")
	}
	if _, err := decodeInvidiousHistory(raw); err != nil {
		t.Fatal(err)
	}
}
