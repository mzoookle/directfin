package identity

import (
	"directfin/internal/invidiousaccount"
	"errors"
	"testing"
)

func TestInvidiousProgressLifecycle(t *testing.T) {
	const id = "abcdefghijk"
	const a = "11111111111111111111111111111111"
	const b = "22222222222222222222222222222222"
	m := progressRecords{}
	var ids []string
	run := func(op string, p invidiousaccount.Progress) (invidiousaccount.Progress, error) {
		req := &progressRequest{input: p}
		out, _, err := (invidiousHistoryRequest{op: op, videoID: id, progress: req}).applyWithProgress(ids, false, m)
		if err == nil {
			ids = out
		}
		return req.result, err
	}
	if p, e := run("progress-get", invidiousaccount.Progress{}); e != nil || p.PositionMS != 0 || p.Lease != "" {
		t.Fatal(p, e)
	}
	if p, e := run("progress-start", invidiousaccount.Progress{Lease: a}); e != nil || p.Lease != a || len(ids) != 1 {
		t.Fatal(p, e, ids)
	}
	checkpoint := invidiousaccount.Progress{Lease: a, Sequence: 2, PositionMS: 12000, DurationMS: 30000}
	if _, e := run("progress-put", checkpoint); e != nil {
		t.Fatal(e)
	}
	if _, e := run("progress-put", checkpoint); e != nil {
		t.Fatal("identical retry", e)
	}
	stale := checkpoint
	stale.Sequence = 1
	if _, e := run("progress-put", stale); !errors.Is(e, ErrConflict) {
		t.Fatal("stale sequence", e)
	}
	if p, e := run("progress-get", invidiousaccount.Progress{}); e != nil || p.PositionMS != 12000 || p.Lease != "" {
		t.Fatal(p, e)
	}
	if p, e := run("progress-start", invidiousaccount.Progress{Lease: b}); e != nil || p.Lease != b || p.Sequence != 0 || p.PositionMS != 12000 {
		t.Fatal(p, e)
	}
	if _, e := run("progress-put", checkpoint); !errors.Is(e, ErrConflict) {
		t.Fatal("stale player", e)
	}
	ids, _, _ = (invidiousHistoryRequest{op: "delete", videoID: id}).applyWithProgress(ids, false, m)
	if len(m) != 0 || len(ids) != 0 {
		t.Fatal("deletion failed", m, ids)
	}
	if _, e := run("progress-put", invidiousaccount.Progress{Lease: b, Sequence: 1}); !errors.Is(e, ErrConflict) {
		t.Fatal("deleted history resurrected", e)
	}
}
func TestInvidiousProgressBounds(t *testing.T) {
	for _, p := range []invidiousaccount.Progress{{Lease: "bad"}, {Lease: "11111111111111111111111111111111", PositionMS: -1}, {Lease: "11111111111111111111111111111111", PositionMS: 2, DurationMS: 1}, {Lease: "11111111111111111111111111111111", DurationMS: maxProgressMS + 1}} {
		if validProgress(p) {
			t.Fatal("accepted invalid progress", p)
		}
	}
	if _, err := decodeProgress([]byte(`{"df12345678B":{"positionMs":0,"durationMs":0,"lease":"11111111111111111111111111111111"}}`)); err == nil {
		t.Fatal("local music progress accepted")
	}
}
