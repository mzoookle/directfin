package identity

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"unicode/utf8"
)

// OIDCKey is an exact, case-sensitive issuer and subject pair. Email and
// preferred_username are never used to look up an existing identity link.
type OIDCKey struct{ Issuer, Subject string }

func (k OIDCKey) valid() bool {
	u, err := url.Parse(k.Issuer)
	if err != nil || len(k.Issuer) > 1024 || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.Opaque != "" || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || strings.HasSuffix(k.Issuer, "/") || strings.ContainsAny(k.Issuer, "\x00\r\n\t ") || len(k.Subject) == 0 || len(k.Subject) > 255 {
		return false
	}
	for _, c := range k.Subject {
		if c < 0x21 || c > 0x7e {
			return false
		}
	}
	return true
}

// OIDCStore extends the base persistence contract without changing existing
// local-account consumers. Both operations creating a link are atomic.
// LinkOIDCUser is operator-only; never expose it to an unauthenticated route.
// At most one external identity can be linked to a user in schema v4.
type OIDCStore interface {
	Store
	ByOIDC(context.Context, OIDCKey) (User, error)
	CreateOIDCUser(context.Context, OIDCKey, User) error
	LinkOIDCUser(context.Context, OIDCKey, string) error
}

// OIDCClaims must come exclusively from a successfully verified ID token.
type OIDCClaims struct {
	Key            OIDCKey
	Username, Name string
	Groups         []string
}

type OIDCPolicy struct {
	Issuer                   string
	Provisioning             string // "self" or "linked-only"
	AllowedGroup, AdminGroup string
	AllowAllUsers            bool
}

type OIDCAuthenticator struct {
	service *Service
	store   OIDCStore
	policy  OIDCPolicy
}

func NewOIDCAuthenticator(service *Service, p OIDCPolicy) (*OIDCAuthenticator, error) {
	if service == nil || !(OIDCKey{p.Issuer, "validation"}).valid() || (p.Provisioning != "self" && p.Provisioning != "linked-only") || (p.Provisioning == "self" && p.AllowedGroup == "" && !p.AllowAllUsers) {
		return nil, ErrInvalid
	}
	for _, group := range []string{p.AllowedGroup, p.AdminGroup} {
		if len(group) > 256 || strings.TrimSpace(group) != group || strings.ContainsAny(group, "\x00\r\n\t") {
			return nil, ErrInvalid
		}
	}
	store, ok := service.store.(OIDCStore)
	if !ok {
		return nil, ErrInvalid
	}
	return &OIDCAuthenticator{service, store, p}, nil
}

func (a *OIDCAuthenticator) Issuer() string { return a.policy.Issuer }

func hasGroup(groups []string, required string) bool {
	for _, group := range groups {
		if group == required {
			return true
		}
	}
	return false
}

// LoginVerified is a trust boundary: callers must first validate signature,
// issuer, audience, expiry, nonce and the browser-bound authorization attempt.
// Only web sessions are issued. No password is created or copied from the IdP.
func (a *OIDCAuthenticator) LoginVerified(ctx context.Context, c OIDCClaims) (Principal, string, error) {
	if !c.Key.valid() || c.Key.Issuer != a.policy.Issuer || (a.policy.AllowedGroup != "" && !hasGroup(c.Groups, a.policy.AllowedGroup)) {
		return Principal{}, "", ErrUnauthorized
	}
	if err := ctx.Err(); err != nil {
		return Principal{}, "", err
	}
	role := RoleMember
	if a.policy.AdminGroup != "" && hasGroup(c.Groups, a.policy.AdminGroup) {
		role = RoleAdmin
	}
	u, err := a.store.ByOIDC(ctx, c.Key)
	if errors.Is(err, ErrNotFound) {
		if a.policy.Provisioning != "self" {
			return Principal{}, "", ErrUnauthorized
		}
		name := NormalizeUsername(c.Username)
		if !usernamePattern.MatchString(name) {
			return Principal{}, "", ErrUnauthorized
		}
		display := c.Name
		if len(display) > 256 || !utf8.ValidString(display) || strings.ContainsRune(display, 0) {
			display = name
		}
		if display == "" {
			display = name
		}
		u, err = NewUser(name, display, role)
		if err != nil {
			return Principal{}, "", err
		}
		if err = a.store.CreateOIDCUser(ctx, c.Key, u); err != nil {
			if !errors.Is(err, ErrConflict) {
				return Principal{}, "", err
			}
			// A simultaneous first login may have created the very same identity.
			// A username collision alone is never sufficient to link or sign in.
			u, err = a.store.ByOIDC(ctx, c.Key)
			if errors.Is(err, ErrNotFound) {
				return Principal{}, "", ErrUnauthorized
			}
		}
	}
	if err != nil {
		return Principal{}, "", err
	}
	if u.Disabled {
		return Principal{}, "", ErrUnauthorized
	}
	// If configured, the admin group is authoritative on successful SSO.
	// A role change increments the revision and invalidates prior sessions.
	if a.policy.AdminGroup != "" && u.Role != role {
		u.Role = role
		u, err = a.store.Update(ctx, u)
		if errors.Is(err, ErrConflict) || errors.Is(err, ErrNotFound) {
			return Principal{}, "", ErrUnauthorized
		}
		if err != nil {
			return Principal{}, "", err
		}
	}
	return a.service.issueSession(ctx, "web", u)
}
