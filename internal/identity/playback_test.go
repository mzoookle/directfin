package identity

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

// A narrow in-memory fixture tests grant cryptography and time semantics without
// requiring password hashing, disk I/O or a database. HTTP contract tests use both real stores.
type playbackTestStore struct {
	Store
	user    User
	session Session
	err     error
}

func (s *playbackTestStore) ByID(_ context.Context, id string) (User, error) {
	if s.err != nil {
		return User{}, s.err
	}
	if id != s.user.ID {
		return User{}, ErrNotFound
	}
	return s.user, nil
}
func (s *playbackTestStore) BySession(_ context.Context, id, digest string) (Session, error) {
	if s.err != nil {
		return Session{}, s.err
	}
	if id != s.session.UserID || digest != s.session.Digest {
		return Session{}, ErrNotFound
	}
	return s.session, nil
}
func TestPlaybackGrantClockAndScope(t *testing.T) {
	ctx := context.Background()
	now := time.Unix(2000000000, 0)
	id := strings.Repeat("a", 32)
	item, source := strings.Repeat("b", 32), strings.Repeat("c", 32)
	token := "df2." + id + "." + strings.Repeat("d", 64)
	_, digest, _ := parseToken(token)
	db := &playbackTestStore{user: User{ID: id, Username: "alice", Role: RoleMember, Revision: 1}, session: Session{UserID: id, Digest: digest, Protocol: "jellyfin", Revision: 1, Expires: now.Add(sessionTTL).Unix()}}
	service := NewService(db)
	service.now = func() time.Time { return now }
	grants, err := NewPlaybackGrants(service, strings.Repeat("x", 32))
	if err != nil {
		t.Fatal(err)
	}
	grant, err := grants.Issue(ctx, "jellyfin", token, item, source)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(grant, token) || strings.Contains(grant, strings.Repeat("d", 64)) {
		t.Fatal("bearer leaked")
	}
	check := func(protocol, cap, item, source string, want error) {
		t.Helper()
		p, e := grants.Resolve(ctx, protocol, cap, item, source)
		if !errors.Is(e, want) || (want == nil && p.ID != id) {
			t.Fatalf("unexpected resolution result: %v", e)
		}
	}
	check("jellyfin", grant, item, source, nil)
	check("emby", grant, item, source, ErrUnauthorized)
	check("jellyfin", grant, source, item, ErrUnauthorized)
	check("jellyfin", grant+"0", item, source, ErrUnauthorized)
	wrongKey, _ := NewPlaybackGrants(service, strings.Repeat("y", 32))
	if _, e := wrongKey.Resolve(ctx, "jellyfin", grant, item, source); !errors.Is(e, ErrUnauthorized) {
		t.Fatal("wrong signing key accepted")
	}
	db.session.Expires = now.Unix()
	check("jellyfin", grant, item, source, ErrUnauthorized)
	db.session.Expires = now.Add(sessionTTL).Unix()
	db.user.Disabled = true
	check("jellyfin", grant, item, source, ErrUnauthorized)
	db.user.Disabled = false
	db.user.Revision++
	check("jellyfin", grant, item, source, ErrUnauthorized)
	db.user.Revision--
	db.err = errors.New("offline")
	check("jellyfin", grant, item, source, db.err)
	db.err = nil
	now = now.Add(playbackTTL - time.Second)
	check("jellyfin", grant, item, source, nil)
	now = now.Add(time.Second)
	check("jellyfin", grant, item, source, ErrUnauthorized)
}
