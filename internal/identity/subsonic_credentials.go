package identity

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/hex"
	"errors"
)

// SubsonicCredentials manages independent legacy app passwords. Only a newly
// generated password is returned; no public method retrieves a stored secret.
// The operator supplies a dedicated random 256-bit key, not the signing key.
// This service is not mounted in the live server until the music API is migrated.
type SubsonicCredentials struct {
	service *Service
	store   subsonicCredentialStore
	aead    cipher.AEAD
}

const subsonicSecretSize = 32
const subsonicRecordSize = 1 + 12 + subsonicSecretSize + 16
const subsonicRecordVersion byte = 1

const (
	subsonicStatus = iota
	subsonicRotate
	subsonicRevoke
)

type subsonicAccess struct {
	userID, digest string
	revision, now  int64
}

func (a subsonicAccess) authorized(u User, rec Session) bool {
	return u.ID == a.userID && !u.Disabled && u.Revision == a.revision &&
		validSession(rec) && rec.UserID == u.ID && rec.Digest == a.digest &&
		rec.Protocol == "web" && rec.Revision == u.Revision && rec.Expires > a.now
}

// Store implementations must check the active browser session and account in
// the same transaction as the credential read or mutation. No plaintext is
// passed into the persistence layer. One record per user is sufficient.
type subsonicCredentialStore interface {
	subsonicCredential(context.Context, subsonicAccess, int, []byte) ([]byte, error)
}

func NewSubsonicCredentials(service *Service, keyHex string) (*SubsonicCredentials, error) {
	if service == nil || len(keyHex) != 64 {
		return nil, ErrInvalid
	}
	key, err := hex.DecodeString(keyHex)
	if err != nil {
		return nil, ErrInvalid
	}
	defer clear(key)
	var nonzero byte
	for _, b := range key {
		nonzero |= b
	}
	if nonzero == 0 {
		return nil, ErrInvalid
	}
	store, ok := service.store.(subsonicCredentialStore)
	if !ok {
		return nil, ErrInvalid
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	return &SubsonicCredentials{service: service, store: store, aead: aead}, nil
}

func subsonicAAD(userID string) []byte {
	return []byte("directfin/subsonic/app-password/v1\x00" + userID)
}

func validSubsonicRecord(b []byte) bool {
	return len(b) == subsonicRecordSize && b[0] == subsonicRecordVersion
}

func (s *SubsonicCredentials) seal(userID string, secret []byte) ([]byte, error) {
	if !idPattern.MatchString(userID) || len(secret) != subsonicSecretSize {
		return nil, ErrInvalid
	}
	// The record contains a format version, random nonce and authenticated ciphertext.
	b := make([]byte, 1+s.aead.NonceSize(), subsonicRecordSize)
	b[0] = subsonicRecordVersion
	if _, err := rand.Read(b[1:]); err != nil {
		return nil, err
	}
	return s.aead.Seal(b, b[1:], secret, subsonicAAD(userID)), nil
}

func (s *SubsonicCredentials) open(userID string, b []byte) ([]byte, error) {
	if !idPattern.MatchString(userID) || !validSubsonicRecord(b) {
		return nil, ErrInvalid
	}
	n := 1 + s.aead.NonceSize()
	plain, err := s.aead.Open(nil, b[1:n], b[n:], subsonicAAD(userID))
	if err != nil || len(plain) != subsonicSecretSize {
		clear(plain)
		return nil, errors.New("Subsonic credential cannot be decrypted")
	}
	return plain, nil
}

func (s *SubsonicCredentials) access(ctx context.Context, token string) (subsonicAccess, error) {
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

// Configured verifies the encrypted record without exposing its contents.
func (s *SubsonicCredentials) Configured(ctx context.Context, token string) (bool, error) {
	a, err := s.access(ctx, token)
	if err != nil {
		return false, err
	}
	b, err := s.store.subsonicCredential(ctx, a, subsonicStatus, nil)
	if err != nil || b == nil {
		return false, err
	}
	secret, err := s.open(a.userID, b)
	clear(secret)
	return err == nil, err
}

// Rotate generates a new 256-bit password, encoded as 64 lowercase hex digits.
// A successful replacement invalidates the previous app password. It does not
// modify the account's primary password or session revision. Simultaneous
// rotations are serialized; only the last committed password remains valid.
func (s *SubsonicCredentials) Rotate(ctx context.Context, token string) (string, error) {
	a, err := s.access(ctx, token)
	if err != nil {
		return "", err
	}
	var secret [subsonicSecretSize]byte
	defer clear(secret[:])
	if _, err = rand.Read(secret[:]); err != nil {
		return "", err
	}
	b, err := s.seal(a.userID, secret[:])
	if err != nil {
		return "", err
	}
	if _, err = s.store.subsonicCredential(ctx, a, subsonicRotate, b); err != nil {
		return "", err
	}
	return hex.EncodeToString(secret[:]), nil
}

// Revoke deletes the user's app password. It is idempotent and does not affect
// Jellyfin, Emby or browser sessions.
func (s *SubsonicCredentials) Revoke(ctx context.Context, token string) error {
	a, err := s.access(ctx, token)
	if err != nil {
		return err
	}
	_, err = s.store.subsonicCredential(ctx, a, subsonicRevoke, nil)
	return err
}
