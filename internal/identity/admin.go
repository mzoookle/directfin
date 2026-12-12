package identity

import (
	"context"
	"errors"
	"strings"
)

const AdminPageSize = 50

type AdminAccount struct {
	ID, Username, DisplayName string
	Role                      Role
	Disabled, PasswordSet     bool
	Revision                  int64
	Permissions               LibraryPermissions
	RemoteVideo               bool
}

type AdminPage struct {
	Accounts []AdminAccount
	Next     string
}

func adminAccount(u User) AdminAccount {
	return AdminAccount{u.ID, u.Username, u.DisplayName, u.Role, u.Disabled, u.PasswordHash != "", u.Revision, LibraryAll, u.Role == RoleAdmin}
}

// The private extension keeps the base Store contract unchanged. Mutations
// recheck the actor's session and role in the same transaction as the update.
type adminStore interface {
	listAccounts(context.Context, string) (AdminPage, error)
	mutateMember(context.Context, adminMutation) error
}

type adminMutation struct {
	actorID, digest, targetID          string
	actorRevision, targetRevision, now int64
	action, hash                       string
}

func (m adminMutation) authorized(u User, rec Session) bool {
	return u.ID == m.actorID && !u.Disabled && u.Role == RoleAdmin && u.Revision == m.actorRevision && validSession(rec) && rec.UserID == u.ID && rec.Digest == m.digest && rec.Protocol == "web" && rec.Revision == u.Revision && rec.Expires > m.now
}

func (m adminMutation) apply(u User) (User, error) {
	if u.ID != m.targetID || u.ID == m.actorID || u.Role != RoleMember {
		return User{}, ErrUnauthorized
	}
	if u.Revision != m.targetRevision {
		return User{}, ErrConflict
	}
	switch m.action {
	case "disable":
		u.Disabled = true
	case "enable":
		u.Disabled = false
	case "revoke", "remote-video-enable", "remote-video-disable":
	case "reset":
		if !validPasswordHash(m.hash) {
			return User{}, ErrInvalid
		}
		u.PasswordHash = m.hash
	default:
		if _, ok := parseLibraryPermissionAction(m.action); !ok {
			return User{}, ErrInvalid
		}
	}
	if err := validateUser(u); err != nil {
		return User{}, err
	}
	u.Revision++
	if err := validateUser(u); err != nil {
		return User{}, err
	}
	return u, nil
}

func (s *Service) adminSession(ctx context.Context, token string) (Principal, error) {
	p, err := s.Resolve(ctx, "web", token)
	if err != nil {
		return Principal{}, err
	}
	if p.Role != RoleAdmin {
		return Principal{}, ErrUnauthorized
	}
	return p, nil
}

func (s *Service) AdminAccounts(ctx context.Context, token, after string) (AdminPage, error) {
	if _, err := s.adminSession(ctx, token); err != nil {
		return AdminPage{}, err
	}
	if after != "" && !usernamePattern.MatchString(after) {
		return AdminPage{}, ErrInvalid
	}
	store, ok := s.store.(adminStore)
	if !ok {
		return AdminPage{}, ErrInvalid
	}
	return store.listAccounts(ctx, after)
}

// AdminMemberAction accepts only an authenticated administrator's web session.
// The member revision is supplied by the directory and prevents stale forms
// from overwriting a concurrent account update. No role changes are exposed.
func (s *Service) AdminMemberAction(ctx context.Context, token, target string, revision int64, action, password string) error {
	p, err := s.adminSession(ctx, token)
	if err != nil {
		return err
	}
	if target == p.ID {
		return ErrUnauthorized
	}
	if !idPattern.MatchString(target) || revision < 1 {
		return ErrInvalid
	}
	store, ok := s.store.(adminStore)
	if !ok {
		return ErrInvalid
	}
	u, err := s.store.ByID(ctx, target)
	if errors.Is(err, ErrNotFound) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if u.Role != RoleMember {
		return ErrUnauthorized
	}
	if u.Revision != revision {
		return ErrConflict
	}
	m := adminMutation{actorID: p.ID, targetID: target, actorRevision: p.Revision, targetRevision: revision, action: action}
	_, m.digest, _ = parseToken(token)
	switch action {
	case "disable", "enable", "revoke", "remote-video-enable", "remote-video-disable":
		if password != "" {
			return ErrInvalid
		}
	case "reset":
		if len(password) < 12 || len(password) > maxPasswordBytes || strings.ContainsAny(password, "\r\n\x00") {
			return ErrInvalid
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
		m.hash, err = HashPassword(password)
		if err != nil {
			return err
		}
	default:
		if _, ok := parseLibraryPermissionAction(action); !ok || password != "" {
			return ErrInvalid
		}
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	m.now = s.now().Unix()
	return store.mutateMember(ctx, m)
}
