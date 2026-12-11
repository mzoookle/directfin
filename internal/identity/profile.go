package identity

import (
	"context"
	"errors"
	"strings"
)

// AccountProfile exposes only non-secret information about the signed-in account.
type AccountProfile struct {
	Principal
	PasswordSet bool
}

func (s *Service) profileUser(ctx context.Context, token string) (User, error) {
	p, err := s.Resolve(ctx, "web", token)
	if err != nil {
		return User{}, err
	}
	u, err := s.store.ByID(ctx, p.ID)
	if errors.Is(err, ErrNotFound) {
		return User{}, ErrUnauthorized
	}
	if err != nil {
		return User{}, err
	}
	if u.Disabled || u.Revision != p.Revision {
		return User{}, ErrUnauthorized
	}
	return u, nil
}

// Profile accepts only a live web session, not a user ID or media token.
func (s *Service) Profile(ctx context.Context, token string) (AccountProfile, error) {
	u, err := s.profileUser(ctx, token)
	if err != nil {
		return AccountProfile{}, err
	}
	return AccountProfile{Principal: principal(u), PasswordSet: u.PasswordHash != ""}, nil
}

// ChangeMediaPassword uses the authenticated account only. Setting the first
// local password requires a web session; replacing one requires the old password.
// Store.Update uses revision CAS and invalidates all outstanding sessions.
func (s *Service) ChangeMediaPassword(ctx context.Context, token, current, next string) error {
	if len(next) < 12 || len(next) > maxPasswordBytes || strings.ContainsAny(next, "\r\n\x00") || len(current) > maxPasswordBytes {
		return ErrInvalid
	}
	u, err := s.profileUser(ctx, token)
	if err != nil {
		return err
	}
	if !s.admit() {
		return ErrBusy
	}
	select {
	case s.slots <- struct{}{}:
		defer func() { <-s.slots }()
	default:
		return ErrBusy
	}
	if u.PasswordHash != "" {
		if !VerifyPassword(u.PasswordHash, current) {
			return ErrUnauthorized
		}
	} else if current != "" {
		return ErrInvalid
	}
	hash, err := HashPassword(next)
	if err != nil {
		return err
	}
	// Recheck authorization after expensive hashing. The revision CAS protects
	// against concurrent account updates, including disable and password changes.
	latest, err := s.profileUser(ctx, token)
	if err != nil {
		return err
	}
	if latest.ID != u.ID || latest.Revision != u.Revision {
		return ErrConflict
	}
	u.PasswordHash = hash
	_, err = s.store.Update(ctx, u)
	return err
}
