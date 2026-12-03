package auth

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"directfin/internal/library"
	"encoding/hex"
	"strconv"
	"strings"
	"sync"
	"time"
)

type Credentials struct{ Username, Password, Token, UserID, ServerID string }

func New(u, p, secret, serverID string) Credentials {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(u + "\x00" + p + "\x00" + serverID))
	return Credentials{u, p, hex.EncodeToString(mac.Sum(nil)), library.ID(serverID + u), serverID}
}
func (c Credentials) ValidToken(t string) bool {
	return c.Token != "" && subtle.ConstantTimeCompare([]byte(t), []byte(c.Token)) == 1
}
func (c Credentials) ValidPassword(p string) bool {
	return c.Password != "" && subtle.ConstantTimeCompare([]byte(p), []byte(c.Password)) == 1
}

type Limiter struct {
	mu          sync.Mutex
	loginTokens float64
	loginAt     time.Time
}

// Global bounded token bucket; no untrusted proxy headers or unbounded IP map.
func (o *Limiter) Allow() bool {
	o.mu.Lock()
	defer o.mu.Unlock()
	now := time.Now()
	if o.loginAt.IsZero() {
		o.loginTokens = 20
	} else {
		o.loginTokens += now.Sub(o.loginAt).Seconds() * 0.5
		if o.loginTokens > 20 {
			o.loginTokens = 20
		}
	}
	o.loginAt = now
	if o.loginTokens < 1 {
		return false
	}
	o.loginTokens--
	return true
}

// Stream grants are stateless, expire, and are scoped to one media version.
// The full account token is never included in the returned playback URL.
func (c Credentials) StreamGrant(item, source string, expires time.Time) string {
	return c.StreamGrantFor("emby", item, source, expires)
}

// StreamGrantFor binds a grant to a specific protocol as well as a file.
func (c Credentials) StreamGrantFor(protocol, item, source string, expires time.Time) string {
	exp := strconv.FormatInt(expires.Unix(), 10)
	mac := hmac.New(sha256.New, []byte(c.Token))
	mac.Write([]byte("directfin-" + protocol + "-stream-v1\x00" + item + "\x00" + source + "\x00" + exp))
	return "df1." + exp + "." + hex.EncodeToString(mac.Sum(nil))
}
func (c Credentials) ValidStreamGrant(grant, item, source string, now time.Time) bool {
	return c.ValidStreamGrantFor("emby", grant, item, source, now)
}

func (c Credentials) ValidStreamGrantFor(protocol, grant, item, source string, now time.Time) bool {
	if c.Token == "" || len(grant) > 96 {
		return false
	}
	parts := strings.Split(grant, ".")
	if len(parts) != 3 || parts[0] != "df1" || len(parts[2]) != 64 {
		return false
	}
	exp, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil || exp <= now.Unix() || exp > now.Add(12*time.Hour).Unix() {
		return false
	}
	return hmac.Equal([]byte(grant), []byte(c.StreamGrantFor(protocol, item, source, time.Unix(exp, 0))))
}
