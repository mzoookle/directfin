package identity

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"strings"

	"golang.org/x/crypto/argon2"
)

// Fixed versioned parameters prevent corrupted records from causing unbounded
// allocations. Authentication must add rate and concurrency limiting before use.
const passwordPrefix = "$argon2id$v=19$m=65536,t=3,p=1$"
const maxPasswordBytes = 1024

func HashPassword(password string) (string, error) {
	if len(password) < 12 || len(password) > maxPasswordBytes {
		return "", ErrInvalid
	}
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	key := argon2.IDKey([]byte(password), salt, 3, 65536, 1, 32)
	return passwordPrefix + base64.RawStdEncoding.EncodeToString(salt) + "$" + base64.RawStdEncoding.EncodeToString(key), nil
}

func decodePasswordHash(hash string) ([]byte, []byte, bool) {
	if len(hash) != len(passwordPrefix)+22+1+43 || !strings.HasPrefix(hash, passwordPrefix) {
		return nil, nil, false
	}
	saltText, keyText, ok := strings.Cut(strings.TrimPrefix(hash, passwordPrefix), "$")
	if !ok {
		return nil, nil, false
	}
	salt, e1 := base64.RawStdEncoding.Strict().DecodeString(saltText)
	key, e2 := base64.RawStdEncoding.Strict().DecodeString(keyText)
	return salt, key, e1 == nil && e2 == nil && len(salt) == 16 && len(key) == 32
}
func validPasswordHash(hash string) bool { _, _, ok := decodePasswordHash(hash); return ok }
func VerifyPassword(hash, password string) bool {
	salt, key, ok := decodePasswordHash(hash)
	if !ok || len(password) > maxPasswordBytes || len(password) < 12 {
		return false
	}
	actual := argon2.IDKey([]byte(password), salt, 3, 65536, 1, 32)
	return subtle.ConstantTimeCompare(key, actual) == 1
}
