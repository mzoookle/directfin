package identity

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// CastGrantTTL limits receiver URLs even when the browser session lasts longer.
const CastGrantTTL = 2 * time.Hour

type CastKind string

const (
	CastMovie         CastKind = "movie"
	CastEpisode       CastKind = "episode"
	CastLocalAudio    CastKind = "local-audio"
	CastRemoteAudio   CastKind = "remote-audio"
	CastLocalArtwork  CastKind = "local-artwork"
	CastRemoteArtwork CastKind = "remote-artwork"
	CastYouTubeVideo  CastKind = "youtube"
)

// CastResource must be derived from a server-validated library item or remote
// track, not a client-supplied media category. A future HTTP adapter must verify
// the exact resource against its current permission-filtered index on both
// issuance and redemption. Source binds a video file or an encrypted YouTube stream.
type CastResource struct {
	Kind         CastKind
	Item, Source string
}

var castRemoteID = regexp.MustCompile(`^yt:[A-Za-z0-9_-]{11}$`)
var castYouTubeID = regexp.MustCompile(`^[A-Za-z0-9_-]{11}$`)

func (r CastResource) valid() bool {
	switch r.Kind {
	case CastMovie, CastEpisode:
		return idPattern.MatchString(r.Item) && idPattern.MatchString(r.Source)
	case CastLocalAudio, CastLocalArtwork:
		return idPattern.MatchString(r.Item) && r.Source == ""
	case CastRemoteAudio, CastRemoteArtwork:
		return castRemoteID.MatchString(r.Item) && r.Source == ""
	case CastYouTubeVideo:
		return castYouTubeID.MatchString(r.Item) && !invidiousHistoryLocalID.MatchString(r.Item) && digestPattern.MatchString(r.Source)
	default:
		return false
	}
}

func (r CastResource) allowed(mask LibraryPermissions) bool {
	if !mask.Valid() || !r.valid() {
		return false
	}
	switch r.Kind {
	case CastMovie:
		return mask.Movies()
	case CastEpisode:
		return mask.TV()
	case CastLocalAudio, CastLocalArtwork:
		return mask.LocalMusic()
	case CastRemoteAudio, CastRemoteArtwork, CastYouTubeVideo:
		return mask.RemoteMusic()
	}
	return false
}

// CastGrants is a stateless, domain-separated capability signer. Only live
// web sessions may issue or redeem its grants. No raw session token is embedded.
// Every redemption rechecks the session, account revision, and library policy.
// A grant is reusable for range requests until expiry or revocation.
type CastGrants struct {
	service *Service
	key     [32]byte
}

func NewCastGrants(service *Service, secret string) (*CastGrants, error) {
	if service == nil || len(secret) < 32 {
		return nil, ErrInvalid
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte("directfin-cast-grant-v1-key"))
	g := &CastGrants{service: service}
	copy(g.key[:], mac.Sum(nil))
	return g, nil
}

func (g *CastGrants) signature(r CastResource, payload string) []byte {
	mac := hmac.New(sha256.New, g.key[:])
	mac.Write([]byte("directfin-cast-grant-v1\x00" + string(r.Kind) + "\x00" + r.Item + "\x00" + r.Source + "\x00" + payload))
	return mac.Sum(nil)
}

func (g *CastGrants) authorize(ctx context.Context, id, digest string, r CastResource) (Principal, error) {
	p, err := g.service.resolveSession(ctx, "web", id, digest)
	if err != nil {
		return Principal{}, err
	}
	mask, err := g.service.LibraryAccess(ctx, p)
	if err != nil {
		return Principal{}, err
	}
	if !mask.Valid() {
		return Principal{}, ErrInvalid
	}
	if !r.allowed(mask) {
		return Principal{}, ErrUnauthorized
	}
	if r.Kind == CastYouTubeVideo {
		// Remote music alone does not grant YouTube access. Recheck the live
		// browser session and remote-video opt-in inside the existing store transaction.
		store, ok := g.service.store.(invidiousCredentialStore)
		if !ok {
			return Principal{}, ErrInvalid
		}
		status, err := store.invidiousCredential(ctx, subsonicAccess{id, digest, p.Revision, g.service.now().Unix()}, invStatus, nil)
		if err != nil {
			return Principal{}, err
		}
		if !status.Allowed {
			return Principal{}, ErrUnauthorized
		}
	}
	return p, nil
}

func (g *CastGrants) Issue(ctx context.Context, token string, r CastResource) (string, error) {
	id, digest, ok := parseToken(token)
	if !ok || !r.valid() {
		return "", ErrUnauthorized
	}
	if _, err := g.authorize(ctx, id, digest, r); err != nil {
		return "", err
	}
	payload := "dfcast1." + id + "." + digest + "." + strconv.FormatInt(g.service.now().Add(CastGrantTTL).Unix(), 10)
	return payload + "." + hex.EncodeToString(g.signature(r, payload)), nil
}

func (g *CastGrants) Resolve(ctx context.Context, grant string, r CastResource) (Principal, error) {
	if len(grant) > 200 || !r.valid() {
		return Principal{}, ErrUnauthorized
	}
	parts := strings.Split(grant, ".")
	if len(parts) != 5 || parts[0] != "dfcast1" || !idPattern.MatchString(parts[1]) || !digestPattern.MatchString(parts[2]) || !digestPattern.MatchString(parts[4]) {
		return Principal{}, ErrUnauthorized
	}
	exp, err := strconv.ParseInt(parts[3], 10, 64)
	now := g.service.now()
	if err != nil || strconv.FormatInt(exp, 10) != parts[3] || exp <= now.Unix() || exp > now.Add(CastGrantTTL).Unix() {
		return Principal{}, ErrUnauthorized
	}
	sig, err := hex.DecodeString(parts[4])
	if err != nil || !hmac.Equal(sig, g.signature(r, strings.Join(parts[:4], "."))) {
		return Principal{}, ErrUnauthorized
	}
	return g.authorize(ctx, parts[1], parts[2], r)
}
