package identity

import (
	"context"
	"crypto/sha256"
	"directfin/internal/invidiousaccount"
	"errors"
	"testing"
)

func progressStorageCheck(t *testing.T, ctx context.Context, c *InvidiousCredentials, a, b User, key, other string) {
	t.Helper()
	const id = "abcdefghijk"
	call := func(u User, k, op string, p invidiousaccount.Progress) (invidiousaccount.Progress, error) {
		return c.Progress(ctx, u.ID, u.Revision, sha256.Sum256([]byte(k)), op, id, p)
	}
	p, e := call(a, key, "progress-start", invidiousaccount.Progress{})
	if e != nil || p.Lease == "" {
		t.Fatal(p, e)
	}
	p.PositionMS = 5000
	p.DurationMS = 30000
	p.Sequence = 1
	if _, e = call(a, key, "progress-put", p); e != nil {
		t.Fatal(e)
	}
	if got, e := call(a, key, "progress-get", invidiousaccount.Progress{}); e != nil || got.PositionMS != 5000 || got.Lease != "" {
		t.Fatal(got, e)
	}
	if got, e := call(b, other, "progress-get", invidiousaccount.Progress{}); e != nil || got.PositionMS != 0 {
		t.Fatal(got, e)
	}
	if _, e := call(a, other, "progress-get", invidiousaccount.Progress{}); !errors.Is(e, ErrUnauthorized) {
		t.Fatal(e)
	}
	if _, e = c.History(ctx, a.ID, a.Revision, sha256.Sum256([]byte(key)), "delete", id, true); e != nil {
		t.Fatal(e)
	}
	if _, e = call(a, key, "progress-put", p); !errors.Is(e, ErrConflict) {
		t.Fatal(e)
	}
	// Restore the history ordering expected by the legacy contract.
	if _, e = c.History(ctx, a.ID, a.Revision, sha256.Sum256([]byte(key)), "add", id, true); e != nil {
		t.Fatal(e)
	}
	if got, e := call(a, key, "progress-get", invidiousaccount.Progress{}); e != nil || got.PositionMS != 0 {
		t.Fatal(got, e)
	}
	saved, e := call(a, key, "progress-start", invidiousaccount.Progress{})
	if e != nil {
		t.Fatal(e)
	}
	saved.PositionMS = 7000
	saved.DurationMS = 30000
	saved.Sequence = 1
	if _, e = call(a, key, "progress-put", saved); e != nil {
		t.Fatal(e)
	}
}
func assertStoredProgress(t *testing.T, ctx context.Context, c *InvidiousCredentials, u User, key string, want int64) {
	t.Helper()
	got, err := c.Progress(ctx, u.ID, u.Revision, sha256.Sum256([]byte(key)), "progress-get", "abcdefghijk", invidiousaccount.Progress{})
	if err != nil || got.PositionMS != want || got.Lease != "" {
		t.Fatal(got, err)
	}
}
