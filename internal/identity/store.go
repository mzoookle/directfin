// Package identity provides the optional multiuser persistence foundation.
// It is not wired into any live authentication path yet.
package identity

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"regexp"
	"strings"
	"unicode/utf8"
)

var (
	ErrNotFound     = errors.New("identity not found")
	ErrConflict     = errors.New("identity already exists or has changed")
	ErrInvalid      = errors.New("invalid identity")
	usernamePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_.-]{0,63}$`)
	idPattern       = regexp.MustCompile(`^[a-f0-9]{32}$`)
)

type Role string

const (
	RoleMember Role = "member"
	RoleAdmin  Role = "admin"
)

// User is a storage record. The password hash is excluded from public JSON.
// A zero password hash means no local password has been configured.
// IDs and usernames are immutable in schema v1.
type User struct {
	ID           string `json:"id"`
	Username     string `json:"username"`
	DisplayName  string `json:"displayName"`
	Role         Role   `json:"role"`
	Disabled     bool   `json:"disabled"`
	PasswordHash string `json:"-"`
	Revision     int64  `json:"revision"`
}

func NormalizeUsername(s string) string { return strings.ToLower(strings.TrimSpace(s)) }

func NewUser(username, displayName string, role Role) (User, error) {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return User{}, err
	}
	// UUIDv4-compatible 32-character, hyphenless media user ID.
	raw[6] = raw[6]&0x0f | 0x40
	raw[8] = raw[8]&0x3f | 0x80
	u := User{ID: hex.EncodeToString(raw[:]), Username: NormalizeUsername(username), DisplayName: displayName, Role: role, Revision: 1}
	return u, validateUser(u)
}

func validateUser(u User) error {
	if !idPattern.MatchString(u.ID) || !usernamePattern.MatchString(u.Username) || u.Revision < 1 || u.Revision == 1<<63-1 || !utf8.ValidString(u.DisplayName) || len(u.DisplayName) > 256 || strings.ContainsRune(u.DisplayName, 0) || (u.Role != RoleAdmin && u.Role != RoleMember) {
		return ErrInvalid
	}
	if u.PasswordHash != "" && !validPasswordHash(u.PasswordHash) {
		return ErrInvalid
	}
	return nil
}

// Store is the common transactional contract. Update uses optimistic revision
// checks so concurrent password/profile changes cannot silently overwrite one
// another. List and deletion are intentionally deferred until admin policy is
// defined. Callers must never treat a storage error as successful authentication.
type Store interface {
	Create(context.Context, User) error
	ByID(context.Context, string) (User, error)
	ByUsername(context.Context, string) (User, error)
	Update(context.Context, User) (User, error)
	// CreateSession atomically checks the account revision and active state,
	// removes stale sessions, and enforces the per-account session cap.
	CreateSession(context.Context, Session, int64) error
	BySession(context.Context, string, string) (Session, error)
	DeleteSession(context.Context, string, string, string) error
	Close() error
}
