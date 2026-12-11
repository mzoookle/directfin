package identity

import (
	"context"
	"crypto/md5" // Legacy Subsonic protocol only; not used for storage.
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"net/url"
	"strings"
)

const (
	subsonicKeyStatus = subsonicRevoke + 1 + iota
	subsonicKeyRotate
	subsonicKeyRevoke
)

var (
	ErrSubsonicConflict = errors.New("conflicting Subsonic authentication parameters")
	ErrSubsonicKey      = errors.New("invalid OpenSubsonic API key")
)

// Read the account and both credentials in one consistent database snapshot.
// Only the authentication service may decrypt or compare these records.
type subsonicLoginStore interface {
	subsonicLogin(context.Context, string, string) (User, []byte, []byte, error)
}

// APIKeyConfigured returns metadata only. A raw key is never persisted.
func (s *SubsonicCredentials) APIKeyConfigured(ctx context.Context, token string) (bool, error) {
	a, err := s.access(ctx, token)
	if err != nil {
		return false, err
	}
	b, err := s.store.subsonicCredential(ctx, a, subsonicKeyStatus, nil)
	if err != nil {
		return false, err
	}
	if b != nil && len(b) != sha256.Size {
		return false, ErrInvalid
	}
	return b != nil, nil
}

// RotateAPIKey returns the new key once, replacing the old key atomically.
// The public account identifier permits a direct lookup without scanning keys.
func (s *SubsonicCredentials) RotateAPIKey(ctx context.Context, token string) (string, error) {
	a, err := s.access(ctx, token)
	if err != nil {
		return "", err
	}
	var secret [32]byte
	defer clear(secret[:])
	if _, err = rand.Read(secret[:]); err != nil {
		return "", err
	}
	key := "dfsk." + a.userID + "." + hex.EncodeToString(secret[:])
	digest := sha256.Sum256([]byte(key))
	if _, err = s.store.subsonicCredential(ctx, a, subsonicKeyRotate, digest[:]); err != nil {
		return "", err
	}
	return key, nil
}
func (s *SubsonicCredentials) RevokeAPIKey(ctx context.Context, token string) error {
	a, err := s.access(ctx, token)
	if err != nil {
		return err
	}
	_, err = s.store.subsonicCredential(ctx, a, subsonicKeyRevoke, nil)
	return err
}

// AuthenticateMusic validates exactly one credential mechanism. No Directfin
// session is issued. Adapters must call this on every protected music request.
// Callers must reject malformed URL/form encodings before passing parameters.
func (s *SubsonicCredentials) AuthenticateMusic(ctx context.Context, q url.Values) (Principal, error) {
	for k, v := range q {
		switch strings.ToLower(k) {
		case "u", "p", "t", "s", "apikey":
			if len(v) != 1 || (strings.ToLower(k) == "apikey" && k != "apiKey") || (strings.ToLower(k) != "apikey" && k != strings.ToLower(k)) {
				return Principal{}, ErrSubsonicConflict
			}
		}
	}
	store, ok := s.service.store.(subsonicLoginStore)
	if !ok {
		return Principal{}, ErrInvalid
	}
	_, hasKey := q["apiKey"]
	_, hasU := q["u"]
	_, hasP := q["p"]
	_, hasT := q["t"]
	_, hasS := q["s"]
	if hasKey {
		if hasU || hasP || hasT || hasS {
			return Principal{}, ErrSubsonicConflict
		}
		key := q.Get("apiKey")
		if len(key) != 102 || !strings.HasPrefix(key, "dfsk.") {
			return Principal{}, ErrSubsonicKey
		}
		id, secret, ok := strings.Cut(key[5:], ".")
		if !ok || !idPattern.MatchString(id) || !digestPattern.MatchString(secret) {
			return Principal{}, ErrSubsonicKey
		}
		u, _, stored, err := s.readMusicLogin(ctx, store, "", id)
		if errors.Is(err, ErrNotFound) {
			return Principal{}, ErrSubsonicKey
		}
		if err != nil {
			return Principal{}, err
		}
		digest := sha256.Sum256([]byte(key))
		if u.ID != id || u.Disabled || subtle.ConstantTimeCompare(stored, digest[:]) != 1 {
			return Principal{}, ErrSubsonicKey
		}
		return principal(u), nil
	}
	if hasP && (hasT || hasS) {
		return Principal{}, ErrSubsonicConflict
	}
	username := NormalizeUsername(q.Get("u"))
	if len(q.Get("u")) > 256 || !usernamePattern.MatchString(username) || (!hasP && !(hasT && hasS)) {
		return Principal{}, ErrUnauthorized
	}
	var provided []byte
	var salt string
	if hasP {
		p := q.Get("p")
		if strings.HasPrefix(p, "enc:") {
			if len(p) != 132 {
				return Principal{}, ErrUnauthorized
			}
			decoded, err := hex.DecodeString(p[4:])
			if err != nil {
				return Principal{}, ErrUnauthorized
			}
			p = string(decoded)
		}
		if len(p) != 64 {
			return Principal{}, ErrUnauthorized
		}
		provided = []byte(p)
	} else {
		salt = q.Get("s")
		t := q.Get("t")
		if len(salt) == 0 || len(salt) > 256 || len(t) != 32 {
			return Principal{}, ErrUnauthorized
		}
		var err error
		provided, err = hex.DecodeString(t)
		if err != nil {
			return Principal{}, ErrUnauthorized
		}
	}
	defer clear(provided)
	u, record, _, err := s.readMusicLogin(ctx, store, username, "")
	if errors.Is(err, ErrNotFound) {
		return Principal{}, ErrUnauthorized
	}
	if err != nil {
		return Principal{}, err
	}
	if u.Username != username || u.Disabled || record == nil {
		return Principal{}, ErrUnauthorized
	}
	raw, err := s.open(u.ID, record)
	if err != nil {
		return Principal{}, err
	}
	defer clear(raw)
	password := make([]byte, hex.EncodedLen(len(raw)))
	defer clear(password)
	hex.Encode(password, raw)
	if hasP {
		if subtle.ConstantTimeCompare(password, provided) != 1 {
			return Principal{}, ErrUnauthorized
		}
	} else {
		h := md5.New()
		h.Write(password)
		h.Write([]byte(salt))
		if subtle.ConstantTimeCompare(h.Sum(nil), provided) != 1 {
			return Principal{}, ErrUnauthorized
		}
	}
	return principal(u), nil
}

// Share admission with web/video session and permission reads. Only the
// database lookup is gated; credential comparisons and media I/O are outside it.
func (s *SubsonicCredentials) readMusicLogin(ctx context.Context, store subsonicLoginStore, username, id string) (User, []byte, []byte, error) {
	ctx, done, err := s.service.beginAuthRead(ctx)
	if err != nil {
		return User{}, nil, nil, err
	}
	defer done()
	u, encrypted, digest, err := store.subsonicLogin(ctx, username, id)
	if err != nil {
		return User{}, nil, nil, err
	}
	if err := ctx.Err(); err != nil {
		return User{}, nil, nil, err
	}
	return u, encrypted, digest, nil
}
