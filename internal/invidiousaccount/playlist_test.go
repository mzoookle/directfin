package invidiousaccount

import (
	"fmt"
	"strings"
	"testing"
)

func TestPlaylistOrderValidation(t *testing.T) {
	a, b := strings.Repeat("a", 32), strings.Repeat("b", 32)
	c := PlaylistChange{Op: "reorder", ID: "IVPLdf" + a, Updated: 1, ExpectedOrder: []string{a, b}, Order: []string{b, a}}
	if !c.Valid() {
		t.Fatal("valid permutation rejected")
	}
	for _, order := range [][]string{nil, {a}, {a, a}, {a, strings.Repeat("c", 32)}, {a, "invalid"}} {
		c.Order = order
		if c.Valid() {
			t.Fatalf("accepted invalid order %v", order)
		}
	}
	c.ExpectedOrder, c.Order = []string{}, []string{}
	if !c.Valid() {
		t.Fatal("empty order rejected")
	}
	if out, ok := c.Reordered([]Entry{}); !ok || out == nil || len(out) != 0 {
		t.Fatal(out, ok)
	}
	c.ExpectedOrder, c.Order = make([]string, PlaylistTrackLimit), make([]string, PlaylistTrackLimit)
	for i := range c.ExpectedOrder {
		c.ExpectedOrder[i] = fmt.Sprintf("%032x", i)
		c.Order[PlaylistTrackLimit-i-1] = c.ExpectedOrder[i]
	}
	if !c.Valid() {
		t.Fatal("maximum-size order rejected")
	}
	entries := make([]Entry, PlaylistTrackLimit)
	for i, id := range c.ExpectedOrder {
		entries[i] = Entry{ID: id, VideoID: "abcdefghijk", Title: "Song", Listed: true}
	}
	got, ok := c.Reordered(entries)
	if !ok || got[0] != entries[len(entries)-1] || got[len(got)-1] != entries[0] {
		t.Fatal("maximum-size reorder failed")
	}
	c.ExpectedOrder = append(c.ExpectedOrder, strings.Repeat("f", 32))
	c.Order = append(c.Order, strings.Repeat("f", 32))
	if c.Valid() {
		t.Fatal("over-limit order accepted")
	}
}
