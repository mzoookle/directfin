package identity

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestYouTubeCastGrant(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	db, err := OpenBolt(ctx, filepath.Join(dir, "identity.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	svc := NewService(db)
	g, err := NewCastGrants(svc, strings.Repeat("x", 32))
	if err != nil {
		t.Fatal(err)
	}
	u, err := NewUser("youtube-cast", "YouTube Cast", RoleAdmin)
	if err != nil {
		t.Fatal(err)
	}
	if err = db.Create(ctx, u); err != nil {
		t.Fatal(err)
	}
	_, token, err := svc.issueSession(ctx, "web", u)
	if err != nil {
		t.Fatal(err)
	}
	r := CastResource{Kind: CastYouTubeVideo, Item: "abcdefghijk", Source: strings.Repeat("a", 64)}
	grant, err := g.Issue(ctx, token, r)
	if err != nil {
		t.Fatal(err)
	}
	if p, err := g.Resolve(ctx, grant, r); err != nil || p.ID != u.ID {
		t.Fatal(p, err)
	}
	for _, other := range []CastResource{{Kind: CastYouTubeVideo, Item: r.Item, Source: strings.Repeat("b", 64)}, {Kind: CastYouTubeVideo, Item: "abcdefghij2", Source: r.Source}, {Kind: CastRemoteAudio, Item: "yt:" + r.Item}} {
		if _, err := g.Resolve(ctx, grant, other); !errors.Is(err, ErrUnauthorized) {
			t.Fatal("tampered grant", err)
		}
	}
	if err := svc.Logout(ctx, "web", token); err != nil {
		t.Fatal(err)
	}
	if _, err := g.Resolve(ctx, grant, r); !errors.Is(err, ErrUnauthorized) {
		t.Fatal("revoked session", err)
	}
}
