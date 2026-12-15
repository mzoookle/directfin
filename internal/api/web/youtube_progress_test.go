package web

import (
	"net/url"
	"testing"
)

func TestYoutubeProgressForm(t *testing.T) {
	f := url.Values{"csrf": {"test"}, "op": {"progress-put"}, "v": {"abcdefghijk"}, "positionMs": {"12345"}, "durationMs": {"60000"}, "lease": {"0123456789abcdef0123456789abcdef"}, "sequence": {"2"}}
	got, err := parseYoutubeProgressForm(f, "progress-put")
	if err != nil || got.PositionMS != 12345 || got.DurationMS != 60000 || got.Sequence != 2 || got.Lease != f.Get("lease") {
		t.Fatal(got, err)
	}
	f.Add("positionMs", "3")
	if _, err = parseYoutubeProgressForm(f, "progress-put"); err == nil {
		t.Fatal("duplicate accepted")
	}
	f.Set("positionMs", "NaN")
	if _, err = parseYoutubeProgressForm(f, "progress-put"); err == nil {
		t.Fatal("invalid number accepted")
	}
	if _, err = parseYoutubeProgressForm(f, "progress-start"); err == nil {
		t.Fatal("unexpected fields accepted")
	}
}
