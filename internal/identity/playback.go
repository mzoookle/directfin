package identity

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"strconv"
	"strings"
	"time"
)

const playbackTTL = 12 * time.Hour

// PlaybackGrants signs a session reference, not the bearer token. The token's
// digest is not itself a credential. Every redemption checks the live session.
// The signing secret is separate from the user password and must be private.
type PlaybackGrants struct {
	service *Service
	key     [32]byte
}

func NewPlaybackGrants(service *Service, secret string) (*PlaybackGrants, error) {
	if service == nil || len(secret) < 32 {
		return nil, ErrInvalid
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte("directfin-playback-grant-v3-key"))
	g := &PlaybackGrants{service: service}
	copy(g.key[:], mac.Sum(nil))
	return g, nil
}

func (g *PlaybackGrants) signature(protocol, item, source, payload string) []byte {
	mac := hmac.New(sha256.New, g.key[:])
	mac.Write([]byte("directfin-playback-grant-v3\x00" + protocol + "\x00" + item + "\x00" + source + "\x00" + payload))
	return mac.Sum(nil)
}

func (g *PlaybackGrants) Issue(ctx context.Context, protocol, token, item, source string) (string, error) {
	id, digest, ok := parseToken(token)
	if !ok || !validMediaProtocol(protocol) || !idPattern.MatchString(item) || !idPattern.MatchString(source) {
		return "", ErrUnauthorized
	}
	if _, err := g.service.resolveSession(ctx, protocol, id, digest); err != nil {
		return "", err
	}
	payload := "df3." + id + "." + digest + "." + strconv.FormatInt(g.service.now().Add(playbackTTL).Unix(), 10)
	return payload + "." + hex.EncodeToString(g.signature(protocol, item, source, payload)), nil
}

func (g *PlaybackGrants) Resolve(ctx context.Context, protocol, grant, item, source string) (Principal, error) {
	if len(grant) > 200 || !validMediaProtocol(protocol) || !idPattern.MatchString(item) || !idPattern.MatchString(source) {
		return Principal{}, ErrUnauthorized
	}
	parts := strings.Split(grant, ".")
	if len(parts) != 5 || parts[0] != "df3" || !idPattern.MatchString(parts[1]) || !digestPattern.MatchString(parts[2]) || !digestPattern.MatchString(parts[4]) {
		return Principal{}, ErrUnauthorized
	}
	exp, err := strconv.ParseInt(parts[3], 10, 64)
	now := g.service.now()
	if err != nil || exp <= now.Unix() || exp > now.Add(playbackTTL).Unix() || strconv.FormatInt(exp, 10) != parts[3] {
		return Principal{}, ErrUnauthorized
	}
	sig, err := hex.DecodeString(parts[4])
	if err != nil || !hmac.Equal(sig, g.signature(protocol, item, source, strings.Join(parts[:4], "."))) {
		return Principal{}, ErrUnauthorized
	}
	return g.service.resolveSession(ctx, protocol, parts[1], parts[2])
}
