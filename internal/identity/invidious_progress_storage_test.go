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

// Run via the existing dual-driver history contract. Browser and native leases
// must use the same account record and invalidate one another.
func webProgressStorageCheck(t *testing.T, ctx context.Context, c *InvidiousCredentials, a User, token, key string) {
	t.Helper()
	const id = "abcdefghijk"
	native := func(op string, p invidiousaccount.Progress) (invidiousaccount.Progress, error) {
		return c.Progress(ctx, a.ID, a.Revision, sha256.Sum256([]byte(key)), op, id, p)
	}
	read, err := c.WebProgress(ctx, token, "progress-get", id, invidiousaccount.Progress{})
	if err != nil || read.PositionMS != 7000 || read.Lease != "" {
		t.Fatal(read, err)
	}
	old, err := native("progress-start", invidiousaccount.Progress{})
	if err != nil {
		t.Fatal(err)
	}
	web, err := c.WebProgress(ctx, token, "progress-start", id, invidiousaccount.Progress{})
	if err != nil || web.Lease == "" || web.Lease == old.Lease {
		t.Fatal(web, err)
	}
	old.Sequence = 1
	if _, err = native("progress-put", old); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	web.PositionMS, web.DurationMS, web.Sequence = 7000, 30000, 1
	if _, err = c.WebProgress(ctx, token, "progress-put", id, web); err != nil {
		t.Fatal(err)
	}
	assertStoredProgress(t, ctx, c, a, key, 7000)
	if _, err = c.WebProgress(ctx, "invalid", "progress-get", id, invidiousaccount.Progress{}); err == nil {
		t.Fatal("invalid session accepted")
	}
	if _, err = c.WebProgress(ctx, token, "progress-get", "df12345678B", invidiousaccount.Progress{}); !errors.Is(err, ErrInvalid) {
		t.Fatal(err)
	}
}
