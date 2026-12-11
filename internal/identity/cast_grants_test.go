package identity

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

type castTestStore struct {
	Store
	user    User
	session Session
	mask    LibraryPermissions
	err     error
}

func (s *castTestStore) ByID(_ context.Context, id string) (User, error) {
	if s.err != nil {
		return User{}, s.err
	}
	if id != s.user.ID {
		return User{}, ErrNotFound
	}
	return s.user, nil
}
func (s *castTestStore) BySession(_ context.Context, id, digest string) (Session, error) {
	if s.err != nil {
		return Session{}, s.err
	}
	if s.session.UserID != id || s.session.Digest != digest {
		return Session{}, ErrNotFound
	}
	return s.session, nil
}
func (s *castTestStore) DeleteSession(_ context.Context, id, digest, protocol string) error {
	if s.session.UserID == id && s.session.Digest == digest && s.session.Protocol == protocol {
		s.session = Session{}
	}
	return nil
}
func (s *castTestStore) libraryPermissions(_ context.Context, p Principal) (LibraryPermissions, error) {
	if s.err != nil {
		return 0, s.err
	}
	if p.ID != s.user.ID || p.Revision != s.user.Revision || s.user.Disabled {
		return 0, ErrUnauthorized
	}
	return s.mask, nil
}
func TestCastGrantScopeAndRevocation(t *testing.T) {
	ctx := context.Background()
	now := time.Unix(2000000000, 0)
	id := strings.Repeat("a", 32)
	item := strings.Repeat("b", 32)
	source := strings.Repeat("c", 32)
	token := "df2." + id + "." + strings.Repeat("d", 64)
	_, digest, _ := parseToken(token)
	db := &castTestStore{user: User{ID: id, Username: "alice", Role: RoleMember, Revision: 1}, session: Session{UserID: id, Digest: digest, Protocol: "web", Revision: 1, Expires: now.Add(WebSessionTTL).Unix()}, mask: LibraryAll}
	svc := NewService(db)
	svc.now = func() time.Time { return now }
	g, err := NewCastGrants(svc, strings.Repeat("x", 32))
	if err != nil {
		t.Fatal(err)
	}
	resource := CastResource{CastMovie, item, source}
	grant, err := g.Issue(ctx, token, resource)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(grant, token) || strings.Contains(grant, strings.Repeat("d", 64)) {
		t.Fatal("raw bearer leaked")
	}
	check := func(cap string, r CastResource, want error) {
		t.Helper()
		p, e := g.Resolve(ctx, cap, r)
		if !errors.Is(e, want) || (want == nil && p.ID != id) {
			t.Fatalf("resolution: %v; want %v", e, want)
		}
	}
	check(grant, resource, nil)
	check(grant, resource, nil)
	for _, r := range []CastResource{{CastEpisode, item, source}, {CastMovie, source, item}, {CastMovie, item, item}, {CastLocalAudio, item, ""}, {CastLocalArtwork, item, ""}, {CastRemoteAudio, "yt:abcdefghijk", ""}} {
		check(grant, r, ErrUnauthorized)
	}
	for _, bad := range []string{"", token, grant + "0", strings.Replace(grant, "dfcast1", "df3", 1)} {
		check(bad, resource, ErrUnauthorized)
	}
	wrong, _ := NewCastGrants(svc, strings.Repeat("y", 32))
	if _, err = wrong.Resolve(ctx, grant, resource); !errors.Is(err, ErrUnauthorized) {
		t.Fatal("wrong key accepted")
	}
	old, _ := NewPlaybackGrants(svc, strings.Repeat("x", 32))
	if _, err = old.Resolve(ctx, "jellyfin", grant, item, source); !errors.Is(err, ErrUnauthorized) {
		t.Fatal("Cast grant accepted by media signer")
	}
	db.session.Protocol = "jellyfin"
	check(grant, resource, ErrUnauthorized)
	if _, err = g.Issue(ctx, token, resource); !errors.Is(err, ErrUnauthorized) {
		t.Fatal("media session issued Cast grant")
	}
	db.session.Protocol = "web"
	db.mask = LibraryTV
	check(grant, resource, ErrUnauthorized)
	if _, err = g.Issue(ctx, token, resource); !errors.Is(err, ErrUnauthorized) {
		t.Fatal("forbidden grant issued")
	}
	db.mask = LibraryPermissions(16)
	check(grant, resource, ErrInvalid)
	db.mask = LibraryAll
	db.user.Disabled = true
	check(grant, resource, ErrUnauthorized)
	db.user.Disabled = false
	db.user.Revision++
	check(grant, resource, ErrUnauthorized)
	db.user.Revision--
	db.err = errors.New("offline")
	check(grant, resource, db.err)
	db.err = nil
	saved := db.session
	db.session.Expires = now.Unix()
	check(grant, resource, ErrUnauthorized)
	db.session = saved
	if err = svc.Logout(ctx, "web", token); err != nil {
		t.Fatal(err)
	}
	check(grant, resource, ErrUnauthorized)
	db.session = saved
	now = now.Add(CastGrantTTL - time.Second)
	check(grant, resource, nil)
	now = now.Add(time.Second)
	check(grant, resource, ErrUnauthorized)
}

func TestCastGrantPermissionMatrix(t *testing.T) {
	ctx := context.Background()
	now := time.Unix(2000000000, 0)
	id := strings.Repeat("a", 32)
	item := strings.Repeat("b", 32)
	token := "df2." + id + "." + strings.Repeat("d", 64)
	_, digest, _ := parseToken(token)
	db := &castTestStore{user: User{ID: id, Username: "alice", Role: RoleMember, Revision: 1}, session: Session{UserID: id, Digest: digest, Protocol: "web", Revision: 1, Expires: now.Add(WebSessionTTL).Unix()}}
	svc := NewService(db)
	svc.now = func() time.Time { return now }
	g, err := NewCastGrants(svc, strings.Repeat("x", 32))
	if err != nil {
		t.Fatal(err)
	}
	resources := []struct {
		r   CastResource
		bit LibraryPermissions
	}{{CastResource{CastMovie, item, item}, LibraryMovies}, {CastResource{CastEpisode, item, item}, LibraryTV}, {CastResource{CastLocalAudio, item, ""}, LibraryLocalMusic}, {CastResource{CastLocalArtwork, item, ""}, LibraryLocalMusic}, {CastResource{CastRemoteAudio, "yt:abcdefghijk", ""}, LibraryRemoteMusic}, {CastResource{CastRemoteArtwork, "yt:abcdefghijk", ""}, LibraryRemoteMusic}}
	for i := 0; i < 16; i++ {
		for _, v := range resources {
			db.mask = LibraryAll
			grant, e := g.Issue(ctx, token, v.r)
			if e != nil {
				t.Fatal(e)
			}
			db.mask = LibraryPermissions(i)
			want := error(nil)
			if db.mask&v.bit == 0 {
				want = ErrUnauthorized
			}
			if _, e = g.Issue(ctx, token, v.r); !errors.Is(e, want) {
				t.Fatalf("issue mask %d kind %s: %v", i, v.r.Kind, e)
			}
			if _, e = g.Resolve(ctx, grant, v.r); !errors.Is(e, want) {
				t.Fatalf("resolve mask %d kind %s: %v", i, v.r.Kind, e)
			}
		}
	}
	for _, r := range []CastResource{{}, {CastMovie, item, ""}, {CastLocalAudio, item, item}, {CastRemoteAudio, "yt:../invalid", ""}, {CastRemoteAudio, "yt:abcdefghijk", item}, {CastLocalArtwork, "/etc/passwd", ""}} {
		if _, e := g.Issue(ctx, token, r); !errors.Is(e, ErrUnauthorized) {
			t.Fatal("invalid resource accepted")
		}
	}
}
