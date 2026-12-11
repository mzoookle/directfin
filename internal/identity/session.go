package identity

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"regexp"
	"strings"
	"sync"
	"time"
)

var (
	ErrUnauthorized = errors.New("invalid credentials or session")
	ErrBusy         = errors.New("authentication temporarily rate limited")
	ErrSessionLimit = errors.New("active session limit reached")
	digestPattern   = regexp.MustCompile(`^[a-f0-9]{64}$`)
)

const maxSessions = 32
const sessionTTL = 30 * 24 * time.Hour

// WebSessionTTL bounds browser sessions independently of media clients.
const WebSessionTTL = 12 * time.Hour

func protocolTTL(protocol string) time.Duration {
	if protocol == "web" {
		return WebSessionTTL
	}
	return sessionTTL
}

// Session is a private storage record. No raw bearer token is persisted.
// Revision changes conservatively invalidate all outstanding sessions.
type Session struct {
	UserID   string `json:"userId"`
	Digest   string `json:"digest"`
	Protocol string `json:"protocol"`
	Revision int64  `json:"revision"`
	Expires  int64  `json:"expires"`
}

func validMediaProtocol(p string) bool { return p == "jellyfin" || p == "emby" }
func validProtocol(p string) bool      { return validMediaProtocol(p) || p == "web" }
func validSession(s Session) bool {
	return idPattern.MatchString(s.UserID) && digestPattern.MatchString(s.Digest) && validProtocol(s.Protocol) && s.Revision > 0 && s.Expires > 0
}
func validNewSession(s Session, now int64) bool {
	return validSession(s) && now > 0 && s.Expires > now && s.Expires-now <= int64(protocolTTL(s.Protocol)/time.Second)
}

// Principal is safe to pass to adapters; it contains no password or token.
type Principal struct {
	ID          string `json:"id"`
	Username    string `json:"username"`
	DisplayName string `json:"displayName"`
	Role        Role   `json:"role"`
	Revision    int64  `json:"-"`
}

func principal(u User) Principal {
	return Principal{u.ID, u.Username, u.DisplayName, u.Role, u.Revision}
}

// Service is shared by all adapters. Instantiate once per server, not per
// request. The limiter is process-local (not a distributed rate limiter).
type Service struct {
	store     Store
	slots     chan struct{}
	readSlots chan struct{}
	mu        sync.Mutex
	credits   float64
	last      time.Time
	now       func() time.Time
}

func NewService(store Store) *Service {
	return &Service{store: store, slots: make(chan struct{}, 2), readSlots: make(chan struct{}, maxAuthReads), credits: 20, last: time.Now(), now: time.Now}
}
func (s *Service) admit() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	if elapsed := now.Sub(s.last).Seconds(); elapsed > 0 {
		s.credits += elapsed * 0.5
		if s.credits > 20 {
			s.credits = 20
		}
		s.last = now
	}
	if s.credits < 1 {
		return false
	}
	s.credits--
	return true
}

// A syntactically valid dummy hash makes unknown and disabled users incur the
// same Argon2id work for valid-length passwords. Its result is always discarded.
const dummyHash = passwordPrefix + "AAAAAAAAAAAAAAAAAAAAAA$AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"

// Login performs bounded password hashing and returns a one-time raw token.
// Only the selected protocol may accept that token. No transport is wired yet.
func (s *Service) Login(ctx context.Context, protocol, username, password string) (Principal, string, error) {
	if !validProtocol(protocol) || len(username) > 256 || len(password) < 12 || len(password) > maxPasswordBytes {
		return Principal{}, "", ErrUnauthorized
	}
	if err := ctx.Err(); err != nil {
		return Principal{}, "", err
	}
	if !s.admit() {
		return Principal{}, "", ErrBusy
	}
	select {
	case s.slots <- struct{}{}:
		defer func() { <-s.slots }()
	default:
		return Principal{}, "", ErrBusy
	}
	u, err := s.store.ByUsername(ctx, username)
	if err != nil && !errors.Is(err, ErrNotFound) {
		return Principal{}, "", err
	}
	eligible := err == nil && !u.Disabled && u.PasswordHash != ""
	hash := dummyHash
	if eligible {
		hash = u.PasswordHash
	}
	verified := VerifyPassword(hash, password)
	if !eligible || !verified {
		return Principal{}, "", ErrUnauthorized
	}
	if err := ctx.Err(); err != nil {
		return Principal{}, "", err
	}
	return s.issueSession(ctx, protocol, u)
}

// issueSession is private: callers must authenticate the account first.
func (s *Service) issueSession(ctx context.Context, protocol string, u User) (Principal, string, error) {
	if !validProtocol(protocol) || u.Disabled {
		return Principal{}, "", ErrUnauthorized
	}
	if err := ctx.Err(); err != nil {
		return Principal{}, "", err
	}
	var secret [32]byte
	if _, err := rand.Read(secret[:]); err != nil {
		return Principal{}, "", err
	}
	token := "df2." + u.ID + "." + hex.EncodeToString(secret[:])
	_, digest, _ := parseToken(token)
	now := s.now().Unix()
	rec := Session{UserID: u.ID, Digest: digest, Protocol: protocol, Revision: u.Revision, Expires: now + int64(protocolTTL(protocol)/time.Second)}
	if err := s.store.CreateSession(ctx, rec, now); err != nil {
		if errors.Is(err, ErrConflict) || errors.Is(err, ErrNotFound) {
			return Principal{}, "", ErrUnauthorized
		}
		return Principal{}, "", err
	}
	return principal(u), token, nil
}
func parseToken(token string) (string, string, bool) {
	if len(token) != 4+32+1+64 || !strings.HasPrefix(token, "df2.") {
		return "", "", false
	}
	id, secret, ok := strings.Cut(token[4:], ".")
	if !ok || !idPattern.MatchString(id) || !digestPattern.MatchString(secret) {
		return "", "", false
	}
	digest := sha256.Sum256([]byte(token))
	return id, hex.EncodeToString(digest[:]), true
}

// Resolve rechecks the account on each request, including status and revision.
// An unavailable database is an error, never a fallback to shared credentials.
func (s *Service) Resolve(ctx context.Context, protocol, token string) (Principal, error) {
	id, digest, ok := parseToken(token)
	if !ok || !validProtocol(protocol) {
		return Principal{}, ErrUnauthorized
	}
	return s.resolveSession(ctx, protocol, id, digest)
}

// resolveSession is also used by signed playback grants after signature validation.
func (s *Service) resolveSession(ctx context.Context, protocol, id, digest string) (Principal, error) {
	ctx, done, err := s.beginAuthRead(ctx)
	if err != nil {
		return Principal{}, err
	}
	defer done()
	rec, err := s.store.BySession(ctx, id, digest)
	if errors.Is(err, ErrNotFound) {
		return Principal{}, ErrUnauthorized
	}
	if err != nil {
		return Principal{}, err
	}
	if !validSession(rec) || rec.UserID != id || rec.Digest != digest || rec.Protocol != protocol || rec.Expires <= s.now().Unix() {
		return Principal{}, ErrUnauthorized
	}
	u, err := s.store.ByID(ctx, id)
	if errors.Is(err, ErrNotFound) {
		return Principal{}, ErrUnauthorized
	}
	if err != nil {
		return Principal{}, err
	}
	if err := ctx.Err(); err != nil {
		return Principal{}, err
	}
	if u.ID != id || u.Disabled || u.Revision != rec.Revision || rec.Expires <= s.now().Unix() {
		return Principal{}, ErrUnauthorized
	}
	return principal(u), nil
}

// Logout revokes just this bearer token, without changing account credentials.
// Idempotent for already-removed tokens, and never affects another protocol.
func (s *Service) Logout(ctx context.Context, protocol, token string) error {
	id, digest, ok := parseToken(token)
	if !ok || !validProtocol(protocol) {
		return ErrUnauthorized
	}
	return s.store.DeleteSession(ctx, id, digest, protocol)
}
