package config

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Env returns a configured value or its default.
func Env(k, d string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return d
}

type Config struct {
	Multiuser bool
	WebAuth WebAuthConfig
	SubsonicEncryptionKey string
	DatabaseDriver, DatabaseURL, DataDir string
	MusicWorkers                                                                           int
	CacheDir                                                                               string
	Music                                                                                  string
	Subsonic                                                                               bool
	InvidiousOrigin, RemoteMusicMode, YTMusicOrigin                                        string
	Listen, Movies, TV, Username, Password, TokenSecret, ServerID, WebOrigin, MetricsToken string
	DLNAListen, DLNABase, DLNAInterface, CastBase                                          string
	DLNANetworks                                                                           []*net.IPNet
	DLNA, Web, Cast                                                                        bool
	PlexToken, EmbyListen, PlexListen                                                      string
	ScanInterval, ShutdownTimeout                                                          time.Duration
	Jellyfin, Emby, Plex, Debug, EmbyPublicUser, PublicArtwork, JellyfinSignedSourceIDs    bool
}

func APIEnabled(key string, def bool) (bool, error) {
	v, ok := os.LookupEnv(key)
	if !ok {
		return def, nil
	}
	b, e := strconv.ParseBool(v)
	if e != nil {
		return false, fmt.Errorf("%s must be true or false", key)
	}
	return b, nil
}
func JellyfinEnabled() (bool, error) { return APIEnabled("DIRECTFIN_API_JELLYFIN", true) }

func Load() (Config, error) {
	c := Config{Listen: Env("DIRECTFIN_LISTEN", ":8096"), Movies: Env("DIRECTFIN_MOVIES", "/media/movies"), TV: Env("DIRECTFIN_TV", "/media/tv"), Username: Env("DIRECTFIN_USER", "media"), Password: os.Getenv("DIRECTFIN_PASSWORD"), TokenSecret: os.Getenv("DIRECTFIN_TOKEN_SECRET"), ServerID: Env("DIRECTFIN_SERVER_ID", "directfin"), WebOrigin: os.Getenv("DIRECTFIN_WEB_ORIGIN"), MetricsToken: os.Getenv("DIRECTFIN_METRICS_TOKEN"), Debug: Env("DIRECTFIN_DEBUG", "false") == "true"}
	var e error
	if c.WebOrigin != "" {
		c.WebOrigin, e = baseURL(c.WebOrigin)
		if e != nil {
			return c, fmt.Errorf("DIRECTFIN_WEB_ORIGIN: %w", e)
		}
	}
	c.Jellyfin, e = JellyfinEnabled()
	if e != nil {
		return c, e
	}
	c.Music = Env("DIRECTFIN_MUSIC", "/media/music")
	c.CacheDir = os.Getenv("DIRECTFIN_CACHE_DIR")
	if c.CacheDir != "" {
		if !filepath.IsAbs(c.CacheDir) || filepath.Clean(c.CacheDir) == "/" {
			return c, errors.New("DIRECTFIN_CACHE_DIR must be an absolute dedicated directory")
		}
		c.CacheDir = filepath.Clean(c.CacheDir)
		for _, root := range []string{c.Music, c.Movies, c.TV} {
			a, _ := filepath.Abs(root)
			if real, err := filepath.EvalSymlinks(a); err == nil {
				a = real
			}
			rel, e := filepath.Rel(a, c.CacheDir)
			if e == nil && rel != ".." && !strings.HasPrefix(rel, "../") {
				return c, errors.New("DIRECTFIN_CACHE_DIR must be outside media roots")
			}
		}
	}
	c.MusicWorkers, e = strconv.Atoi(Env("DIRECTFIN_MUSIC_SCAN_WORKERS", "4"))
	if e != nil || c.MusicWorkers < 1 || c.MusicWorkers > 32 {
		return c, errors.New("DIRECTFIN_MUSIC_SCAN_WORKERS must be 1–32")
	}
	c.Subsonic, e = APIEnabled("DIRECTFIN_API_SUBSONIC", false)
	if e != nil {
		return c, e
	}
	remoteMusic, e := APIEnabled("DIRECTFIN_REMOTE_MUSIC_ENABLED", false)
	if e != nil {
		return c, e
	}
	if remoteMusic {
		if !c.Subsonic {
			return c, errors.New("DIRECTFIN_REMOTE_MUSIC_ENABLED requires DIRECTFIN_API_SUBSONIC")
		}
		c.InvidiousOrigin, e = baseURL(os.Getenv("DIRECTFIN_INVIDIOUS_URL"))
		if e != nil {
			return c, fmt.Errorf("DIRECTFIN_INVIDIOUS_URL: %w", e)
		}
		c.RemoteMusicMode = Env("DIRECTFIN_REMOTE_MUSIC_SEARCH_MODE", "combined")
		if c.RemoteMusicMode != "combined" && c.RemoteMusicMode != "fallback" {
			return c, errors.New("DIRECTFIN_REMOTE_MUSIC_SEARCH_MODE must be combined or fallback")
		}
		if raw := os.Getenv("DIRECTFIN_YTMUSIC_API_URL"); raw != "" {
			c.YTMusicOrigin, e = baseURL(raw)
			if e != nil {
				return c, fmt.Errorf("DIRECTFIN_YTMUSIC_API_URL: %w", e)
			}
		}
	}
	c.Emby, e = APIEnabled("DIRECTFIN_API_EMBY", false)
	if e != nil {
		return c, e
	}
	c.EmbyPublicUser, e = APIEnabled("DIRECTFIN_EMBY_PUBLIC_USER", false)
	if e != nil {
		return c, e
	}
	c.JellyfinSignedSourceIDs, e = APIEnabled("DIRECTFIN_JELLYFIN_SIGNED_SOURCE_IDS", true)
	if e != nil {
		return c, e
	}
	c.PublicArtwork, e = APIEnabled("DIRECTFIN_PUBLIC_ARTWORK", false)
	if e != nil {
		return c, e
	}
	c.Plex, e = APIEnabled("DIRECTFIN_API_PLEX", false)
	if e != nil {
		return c, e
	}
	c.DLNA, e = APIEnabled("DIRECTFIN_API_DLNA", false)
	if e != nil {
		return c, e
	}
	c.Web, e = APIEnabled("DIRECTFIN_API_WEB", false)
	if e != nil {
		return c, e
	}
	c.Cast, e = APIEnabled("DIRECTFIN_API_CAST", false)
	if e != nil {
		return c, e
	}
	if c.Cast && !c.Web {
		return c, errors.New("DIRECTFIN_API_CAST requires DIRECTFIN_API_WEB=true")
	}
	c.DLNAListen = Env("DIRECTFIN_DLNA_LISTEN", ":8200")
	c.DLNAInterface = os.Getenv("DIRECTFIN_DLNA_INTERFACE")
	if c.DLNA {
		c.DLNABase, e = baseURL(os.Getenv("DIRECTFIN_DLNA_BASE_URL"))
		if e != nil {
			return c, fmt.Errorf("DIRECTFIN_DLNA_BASE_URL: %w", e)
		}
		u, _ := url.Parse(c.DLNABase)
		if u.Scheme != "http" || net.ParseIP(u.Hostname()).To4() == nil || net.ParseIP(u.Hostname()).IsUnspecified() {
			return c, errors.New("DIRECTFIN_DLNA_BASE_URL must be an HTTP URL with an advertised IPv4 address")
		}
		for _, raw := range strings.Split(os.Getenv("DIRECTFIN_DLNA_NETWORKS"), ",") {
			_, n, err := net.ParseCIDR(strings.TrimSpace(raw))
			if err != nil {
				return c, errors.New("DIRECTFIN_DLNA_NETWORKS requires explicit trusted IPv4 CIDRs")
			}
			ones, bits := n.Mask.Size()
			if ones == 0 || bits != 32 {
				return c, errors.New("DIRECTFIN_DLNA_NETWORKS requires non-default IPv4 CIDRs")
			}
			c.DLNANetworks = append(c.DLNANetworks, n)
		}
	}
	if c.Cast {
		c.CastBase, e = baseURL(os.Getenv("DIRECTFIN_CAST_MEDIA_BASE_URL"))
		if e != nil {
			return c, fmt.Errorf("DIRECTFIN_CAST_MEDIA_BASE_URL: %w", e)
		}
	}
	c.PlexToken = os.Getenv("DIRECTFIN_PLEX_TOKEN")
	c.EmbyListen = Env("DIRECTFIN_EMBY_LISTEN", ":8097")
	c.PlexListen = Env("DIRECTFIN_PLEX_LISTEN", ":32400")
	if c.Plex && (len(c.PlexToken) < 32 || placeholder(c.PlexToken)) {
		return c, errors.New("DIRECTFIN_PLEX_TOKEN must be at least 32 characters and not an example placeholder")
	}
	if e = c.loadMultiuser(); e != nil {
		return c, e
	}
	// Shared credentials are required only in legacy mode.
	if !c.Multiuser && (c.Jellyfin || c.Emby || c.Web || c.Subsonic) && (len(c.Password) < 12 || placeholder(c.Password)) {
		return c, errors.New("DIRECTFIN_PASSWORD must be at least 12 characters and not an example placeholder")
	}
	if (c.Jellyfin || c.Emby || c.Web) && (len(c.TokenSecret) < 32 || placeholder(c.TokenSecret)) {
		return c, errors.New("DIRECTFIN_TOKEN_SECRET must be at least 32 characters and not an example placeholder")
	}
	if c.MetricsToken != "" && (len(c.MetricsToken) < 32 || placeholder(c.MetricsToken)) {
		return c, errors.New("DIRECTFIN_METRICS_TOKEN must be at least 32 characters and not an example placeholder")
	}
	c.ScanInterval, e = time.ParseDuration(Env("DIRECTFIN_SCAN_INTERVAL", "5m"))
	if e != nil || c.ScanInterval < time.Second {
		return c, errors.New("invalid scan interval")
	}
	c.ShutdownTimeout, e = time.ParseDuration(Env("DIRECTFIN_SHUTDOWN_TIMEOUT", "30s"))
	if e != nil || c.ShutdownTimeout <= 0 {
		return c, errors.New("invalid shutdown timeout")
	}
	return c, nil
}

// Reject the shipped, publicly known example credentials even if long enough.
func placeholder(s string) bool {
	return s == "replace-with-a-long-unique-password" || s == "replace-with-output-of-openssl-rand-hex-32"
}

func baseURL(raw string) (string, error) {
	u, e := url.Parse(raw)
	if e != nil || u == nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || strings.ContainsAny(u.Hostname(), "* \t") || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || (u.Path != "" && u.Path != "/") || strings.ContainsAny(raw, "\r\n") {
		return "", errors.New("expected absolute HTTP(S) origin without path, credentials, query or fragment")
	}
	if p := u.Port(); p != "" {
		n, err := strconv.Atoi(p)
		if err != nil || n < 1 || n > 65535 {
			return "", errors.New("invalid origin port")
		}
	}
	return strings.TrimSuffix(u.String(), "/"), nil
}
