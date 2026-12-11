package identity

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"strings"
	"time"
)

// setupStore is intentionally separate from the ordinary account store. Its
// create operation must test emptiness and insert in one serialized transaction.
type setupStore interface {
	setupAvailable(context.Context) (bool, error)
	createFirstAdmin(context.Context, User) error
}

// Setup is configured only for the first-run local web flow. Its secret is
// independent of other credentials, never returned or persisted in the DB.
type Setup struct {
	service *Service
	store   setupStore
	digest  [32]byte
}

func NewSetup(s *Service, token string) (*Setup, error) {
	if s == nil || len(token) != 64 {
		return nil, ErrInvalid
	}
	b, err := hex.DecodeString(token)
	var nonzero byte
	for _, v := range b {
		nonzero |= v
	}
	clear(b)
	store, ok := s.store.(setupStore)
	if err != nil || nonzero == 0 || !ok {
		return nil, ErrInvalid
	}
	return &Setup{service: s, store: store, digest: sha256.Sum256([]byte(token))}, nil
}

func (s *Setup) Available(ctx context.Context) (bool, error) {
	ctx, release, err := s.service.beginAuthRead(ctx)
	if err != nil {
		return false, err
	}
	defer release()
	available, err := s.store.setupAvailable(ctx)
	if err != nil {
		return false, err
	}
	if err := ctx.Err(); err != nil {
		return false, err
	}
	return available, nil
}

func (s *Setup) Create(ctx context.Context, token, username, password string) error {
	if len(token) != 64 {
		return ErrUnauthorized
	}
	digest := sha256.Sum256([]byte(token))
	if subtle.ConstantTimeCompare(digest[:], s.digest[:]) != 1 {
		return ErrUnauthorized
	}
	if len(username) > 256 || len(password) < 12 || len(password) > maxPasswordBytes || strings.ContainsAny(password, "\r\n\x00") {
		return ErrInvalid
	}
	u, err := NewUser(username, NormalizeUsername(username), RoleAdmin)
	if err != nil {
		return err
	}
	available, err := s.Available(ctx)
	if err != nil {
		return err
	}
	if !available {
		return ErrConflict
	}
	if !s.service.admit() {
		return ErrBusy
	}
	select {
	case s.service.slots <- struct{}{}:
		defer func() { <-s.service.slots }()
	default:
		return ErrBusy
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	if err := ctx.Err(); err != nil {
		return err
	}
	u.PasswordHash, err = HashPassword(password)
	if err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return s.store.createFirstAdmin(ctx, u)
}

func validFirstAdmin(u User) bool {
	return validateUser(u) == nil && u.Role == RoleAdmin && !u.Disabled && u.Revision == 1 && u.PasswordHash != ""
}
