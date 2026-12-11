package identity

import (
	"context"
	"crypto/sha256"
	"errors"
	"net/url"
	"strings"
	"testing"
	"time"
)

type authReadFixture struct {
	Store
	user       User
	session    Session
	mask       LibraryPermissions
	onRead     func(context.Context)
	onUserRead func(context.Context)
	keyDigest  []byte
}

func (s *authReadFixture) BySession(ctx context.Context, id, digest string) (Session, error) {
	if s.onRead != nil {
		s.onRead(ctx)
	}
	if s.session.UserID != id || s.session.Digest != digest {
		return Session{}, ErrNotFound
	}
	return s.session, nil
}
func (s *authReadFixture) ByID(ctx context.Context, id string) (User, error) {
	if s.onUserRead != nil {
		s.onUserRead(ctx)
	}
	if s.user.ID != id {
		return User{}, ErrNotFound
	}
	return s.user, nil
}
func (s *authReadFixture) libraryPermissions(ctx context.Context, p Principal) (LibraryPermissions, error) {
	if s.onRead != nil {
		s.onRead(ctx)
	}
	return s.mask, nil
}
func (s *authReadFixture) subsonicLogin(ctx context.Context, username, id string) (User, []byte, []byte, error) {
	if s.onRead != nil {
		s.onRead(ctx)
	}
	return s.user, nil, s.keyDigest, nil
}
func authReadService() (*Service, *authReadFixture, string) {
	id := strings.Repeat("a", 32)
	token := "df2." + id + "." + strings.Repeat("b", 64)
	_, digest, _ := parseToken(token)
	db := &authReadFixture{user: User{ID: id, Username: "reader", Role: RoleMember, Revision: 1}, session: Session{UserID: id, Digest: digest, Protocol: "web", Revision: 1, Expires: time.Now().Add(time.Hour).Unix()}, mask: LibraryAll}
	return NewService(db), db, token
}
func TestAuthReadAdmission(t *testing.T) {
	s, db, token := authReadService()
	ctx := context.Background()
	p := principal(db.user)
	music := &SubsonicCredentials{service: s}
	key := "dfsk." + db.user.ID + "." + strings.Repeat("c", 64)
	digest := sha256.Sum256([]byte(key))
	db.keyDigest = digest[:]
	q := url.Values{"apiKey": {key}}
	// Hold exactly the allowed number of read slots. No real DB or password
	// work is needed to exercise overload behavior across the three entry points.
	releases := make([]func(), 0, maxAuthReads)
	defer func() {
		for _, release := range releases {
			release()
		}
	}()
	for i := 0; i < maxAuthReads; i++ {
		child, done, err := s.beginAuthRead(ctx)
		if err != nil {
			t.Fatal(err)
		}
		releases = append(releases, done)
		deadline, ok := child.Deadline()
		if !ok || time.Until(deadline) > authReadTimeout || !deadline.After(time.Now()) {
			t.Fatal("missing bounded deadline")
		}
	}
	if _, err := s.Resolve(ctx, "web", token); !errors.Is(err, ErrBusy) {
		t.Fatalf("session overload: %v", err)
	}
	if mask, err := s.LibraryAccess(ctx, p); mask != 0 || !errors.Is(err, ErrBusy) {
		t.Fatalf("policy overload: %v %v", mask, err)
	}
	if _, err := music.AuthenticateMusic(ctx, q); !errors.Is(err, ErrBusy) {
		t.Fatalf("music overload: %v", err)
	}
	releases[len(releases)-1]()
	releases = releases[:len(releases)-1]
	if got, err := s.Resolve(ctx, "web", token); err != nil || got.ID != p.ID {
		t.Fatalf("session after release: %v", err)
	}
	if got, err := s.LibraryAccess(ctx, p); err != nil || got != LibraryAll {
		t.Fatalf("policy after release: %v", err)
	}
	if got, err := music.AuthenticateMusic(ctx, q); err != nil || got.ID != p.ID {
		t.Fatalf("music after release: %v", err)
	}
	if len(s.readSlots) != maxAuthReads-1 {
		t.Fatal("read slot leak")
	}
	if ctx.Err() != nil {
		t.Fatal("parent media context canceled")
	}
}
func TestAuthReadCancellation(t *testing.T) {
	s, db, token := authReadService()
	p := principal(db.user)
	music := &SubsonicCredentials{service: s}
	key := "dfsk." + db.user.ID + "." + strings.Repeat("c", 64)
	digest := sha256.Sum256([]byte(key))
	db.keyDigest = digest[:]
	q := url.Values{"apiKey": {key}}
	// Simulate a backend that returns apparently successful data after its
	// context was canceled. The service must discard those results.
	for _, tc := range []struct {
		name string
		run  func(context.Context) error
	}{
		{"session", func(ctx context.Context) error { _, err := s.Resolve(ctx, "web", token); return err }},
		{"policy", func(ctx context.Context) error {
			mask, err := s.LibraryAccess(ctx, p)
			if mask != 0 {
				t.Error("canceled policy granted access")
			}
			return err
		}},
		{"music", func(ctx context.Context) error {
			u, err := music.AuthenticateMusic(ctx, q)
			if u.ID != "" {
				t.Error("canceled music read returned identity")
			}
			return err
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			parent, cancel := context.WithCancel(context.Background())
			defer cancel()
			db.onRead = func(ctx context.Context) { cancel(); <-ctx.Done() }
			if err := tc.run(parent); !errors.Is(err, context.Canceled) {
				t.Fatalf("cancellation: %v", err)
			}
			if len(s.readSlots) != 0 {
				t.Fatal("read slot leaked after cancellation")
			}
			db.onRead = func(context.Context) { t.Error("canceled request reached database") }
			if err := tc.run(parent); !errors.Is(err, context.Canceled) {
				t.Fatalf("pre-canceled request: %v", err)
			}
			db.onRead = nil
		})
	}
	db.mask = LibraryPermissions(16)
	if mask, err := s.LibraryAccess(context.Background(), p); mask != 0 || !errors.Is(err, ErrInvalid) {
		t.Fatalf("invalid policy not rejected: %v %v", mask, err)
	}
}
func TestAuthReadSessionExpiresDuringLookup(t *testing.T) {
	s, db, token := authReadService()
	now := time.Now()
	s.now = func() time.Time { return now }
	db.onUserRead = func(context.Context) { now = time.Unix(db.session.Expires, 0) }
	if _, err := s.Resolve(context.Background(), "web", token); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("expired session accepted: %v", err)
	}
}

func TestAuthReadDeadline(t *testing.T) {
	s, db, token := authReadService()
	parent, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	deadline, _ := parent.Deadline()
	db.onUserRead = func(ctx context.Context) {
		got, ok := ctx.Deadline()
		if !ok || !got.Equal(deadline) {
			t.Error("earlier caller deadline lost")
		}
		<-ctx.Done()
	}
	if p, err := s.Resolve(parent, "web", token); p.ID != "" || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expired lookup authorized: %v", err)
	}
	if len(s.readSlots) != 0 {
		t.Fatal("deadline leaked read slot")
	}
	db.onUserRead = nil
	if _, err := s.Resolve(context.Background(), "web", token); err != nil {
		t.Fatal(err)
	}
}
