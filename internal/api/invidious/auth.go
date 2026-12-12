package invidious

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"net/http"
	"regexp"
	"time"
)

// GrantSubject is created only by the trusted server-side authorizer. The
// digest is sealed in a grant; the original reusable key is never included.
type GrantSubject struct {
	UserID   string
	Revision int64
	Digest   [32]byte
}

var userIDPattern = regexp.MustCompile(`^[a-f0-9]{32}$`)

func (s GrantSubject) valid() bool {
	return userIDPattern.MatchString(s.UserID) && s.Revision > 0 && s.Digest != ([32]byte{})
}

// Authorizer returns 0 on success or an HTTP refusal. It must check current
// account state, credentials and permissions on both paths.
type Authorizer interface {
	Authorize(context.Context, string) (GrantSubject, int)
	Validate(context.Context, GrantSubject) int
}

func validGrantSecret(s string) bool {
	b, err := hex.DecodeString(s)
	if err != nil || len(b) != 32 {
		return false
	}
	var nonzero byte
	for _, v := range b {
		nonzero |= v
	}
	clear(b)
	return nonzero != 0
}
func authFailure(w http.ResponseWriter, status int) {
	switch status {
	case 401:
		fail(w, status, "invalid or missing credentials")
	case 403:
		fail(w, status, "access denied")
	case 429:
		w.Header().Set("Retry-After", "2")
		fail(w, status, "authentication busy")
	default:
		fail(w, 503, "authentication unavailable")
	}
}
func (a *Adapter) authorize(r *http.Request) (GrantSubject, int) {
	keys := r.Header.Values(KeyHeader)
	if len(keys) != 1 || len(keys[0]) > 256 || keys[0] == "" {
		return GrantSubject{}, 401
	}
	hash := sha256.Sum256([]byte(keys[0]))
	if a.auth == nil {
		if subtle.ConstantTimeCompare(hash[:], a.key[:]) != 1 {
			return GrantSubject{}, 401
		}
		return GrantSubject{}, 0
	}
	select {
	case a.authSlots <- struct{}{}:
		defer func() { <-a.authSlots }()
	default:
		return GrantSubject{}, 429
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	subject, status := a.auth.Authorize(ctx, keys[0])
	if status != 0 {
		return GrantSubject{}, status
	}
	if !subject.valid() || subtle.ConstantTimeCompare(hash[:], subject.Digest[:]) != 1 || ctx.Err() != nil {
		return GrantSubject{}, 503
	}
	return subject, 0
}
func (a *Adapter) authorizeGrant(r *http.Request, subject GrantSubject) int {
	// Headerless playback is allowed by the scoped grant. If a client sends a
	// header, it must correspond to the original account's exact credential.
	if keys := r.Header.Values(KeyHeader); len(keys) != 0 {
		if len(keys) != 1 || len(keys[0]) > 256 {
			return 401
		}
		digest := sha256.Sum256([]byte(keys[0]))
		if subtle.ConstantTimeCompare(digest[:], subject.Digest[:]) != 1 {
			return 401
		}
	}
	select {
	case a.authSlots <- struct{}{}:
		defer func() { <-a.authSlots }()
	default:
		return 429
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	status := a.auth.Validate(ctx, subject)
	if status == 0 && ctx.Err() != nil {
		return 503
	}
	return status
}
