package identity

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"strings"
)

// Remote video is an independent opt-in for member accounts. The Invidious
// compatibility interface exposes mixed media, so remote music is also required.
// A credential is scoped to this protocol and to the current account revision.
type invidiousRecord struct {
	Allowed  bool   `json:"allowed"`
	Revision int64  `json:"revision"`
	Digest   []byte `json:"digest,omitempty"`
}

func (r invidiousRecord) valid() bool {
	return (len(r.Digest) == 0 && r.Revision == 0) || (len(r.Digest) == sha256.Size && r.Revision > 0)
}
func (r invidiousRecord) permitted(u User, mask LibraryPermissions) bool {
	return !u.Disabled && (u.Role == RoleAdmin || (u.Role == RoleMember && r.Allowed && mask.RemoteMusic()))
}
func (r invidiousRecord) configured(u User) bool {
	return len(r.Digest) == sha256.Size && r.Revision == u.Revision
}

type InvidiousCredentialStatus struct{ Allowed, Configured bool }

const (
	invStatus = iota
	invRotate
	invRevoke
)

var ErrInvidiousDenied = errors.New("Invidious access denied")

type invidiousCredentialStore interface {
	invidiousCredential(context.Context, subsonicAccess, int, []byte) (InvidiousCredentialStatus, error)
	invidiousLogin(context.Context, string) (User, invidiousRecord, LibraryPermissions, error)
}
type InvidiousCredentials struct {
	service *Service
	store   invidiousCredentialStore
}

func NewInvidiousCredentials(s *Service) (*InvidiousCredentials, error) {
	if s == nil {
		return nil, ErrInvalid
	}
	b, ok := s.store.(invidiousCredentialStore)
	if !ok {
		return nil, ErrInvalid
	}
	return &InvidiousCredentials{s, b}, nil
}
func (s *InvidiousCredentials) access(ctx context.Context, token string) (subsonicAccess, error) {
	p, err := s.service.Resolve(ctx, "web", token)
	if err != nil {
		return subsonicAccess{}, err
	}
	_, digest, ok := parseToken(token)
	if !ok {
		return subsonicAccess{}, ErrUnauthorized
	}
	return subsonicAccess{p.ID, digest, p.Revision, s.service.now().Unix()}, nil
}
func (s *InvidiousCredentials) Status(ctx context.Context, token string) (InvidiousCredentialStatus, error) {
	a, err := s.access(ctx, token)
	if err != nil {
		return InvidiousCredentialStatus{}, err
	}
	return s.store.invidiousCredential(ctx, a, invStatus, nil)
}
func (s *InvidiousCredentials) Rotate(ctx context.Context, token string) (string, error) {
	a, err := s.access(ctx, token)
	if err != nil {
		return "", err
	}
	var raw [32]byte
	defer clear(raw[:])
	if _, err = rand.Read(raw[:]); err != nil {
		return "", err
	}
	key := "dfiv." + a.userID + "." + hex.EncodeToString(raw[:])
	digest := sha256.Sum256([]byte(key))
	if _, err = s.store.invidiousCredential(ctx, a, invRotate, digest[:]); err != nil {
		return "", err
	}
	return key, nil
}
func (s *InvidiousCredentials) Revoke(ctx context.Context, token string) error {
	a, err := s.access(ctx, token)
	if err != nil {
		return err
	}
	_, err = s.store.invidiousCredential(ctx, a, invRevoke, nil)
	return err
}
func updateInvidiousCredential(u User, r invidiousRecord, mask LibraryPermissions, op int, digest []byte) (invidiousRecord, InvidiousCredentialStatus, error) {
	if !r.valid() || !mask.Valid() {
		return r, InvidiousCredentialStatus{}, ErrInvalid
	}
	allowed := r.permitted(u, mask)
	switch op {
	case invStatus:
	case invRotate:
		if !allowed {
			return r, InvidiousCredentialStatus{}, ErrInvidiousDenied
		}
		if len(digest) != 32 {
			return r, InvidiousCredentialStatus{}, ErrInvalid
		}
		r.Digest = append([]byte(nil), digest...)
		r.Revision = u.Revision
	case invRevoke:
		r.Digest = nil
		r.Revision = 0
	default:
		return r, InvidiousCredentialStatus{}, ErrInvalid
	}
	return r, InvidiousCredentialStatus{allowed, allowed && r.configured(u)}, nil
}
func (s *InvidiousCredentials) check(ctx context.Context, id string, revision int64, digest [32]byte) (Principal, error) {
	return s.checkAccess(ctx, id, revision, digest, false)
}
func (s *InvidiousCredentials) checkAccess(ctx context.Context, id string, revision int64, digest [32]byte, local bool) (Principal, error) {
	if !idPattern.MatchString(id) || digest == ([32]byte{}) {
		return Principal{}, ErrUnauthorized
	}
	ctx, done, err := s.service.beginAuthRead(ctx)
	if err != nil {
		return Principal{}, err
	}
	defer done()
	u, r, mask, err := s.store.invidiousLogin(ctx, id)
	if errors.Is(err, ErrNotFound) {
		return Principal{}, ErrUnauthorized
	}
	if err != nil {
		return Principal{}, err
	}
	if err = ctx.Err(); err != nil {
		return Principal{}, err
	}
	if !r.valid() || !mask.Valid() {
		return Principal{}, ErrInvalid
	}
	if u.ID != id || u.Disabled || !r.configured(u) || (revision != 0 && revision != u.Revision) || subtle.ConstantTimeCompare(r.Digest, digest[:]) != 1 {
		return Principal{}, ErrUnauthorized
	}
	if !r.permitted(u, mask) {
		return Principal{}, ErrInvidiousDenied
	}
	if local && u.Role != RoleAdmin && !mask.LocalMusic() {
		return Principal{}, ErrInvidiousDenied
	}
	return principal(u), nil
}
func (s *InvidiousCredentials) Authenticate(ctx context.Context, key string) (Principal, error) {
	if len(key) != 102 || !strings.HasPrefix(key, "dfiv.") {
		return Principal{}, ErrUnauthorized
	}
	id, secret, ok := strings.Cut(key[5:], ".")
	if !ok || !idPattern.MatchString(id) || !digestPattern.MatchString(secret) {
		return Principal{}, ErrUnauthorized
	}
	return s.check(ctx, id, 0, sha256.Sum256([]byte(key)))
}
func (s *InvidiousCredentials) ValidateGrant(ctx context.Context, id string, revision int64, digest [32]byte) (Principal, error) {
	if revision < 1 {
		return Principal{}, ErrUnauthorized
	}
	return s.check(ctx, id, revision, digest)
}

// ValidateLocalGrant checks the credential and local permission in the same identity read.
func (s *InvidiousCredentials) ValidateLocalGrant(ctx context.Context, id string, revision int64, digest [32]byte) (Principal, error) {
	if revision < 1 {
		return Principal{}, ErrUnauthorized
	}
	return s.checkAccess(ctx, id, revision, digest, true)
}
