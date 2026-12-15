// Package invidious provides a bounded Invidious compatibility listener.
package invidious

import (
	"crypto/cipher"
	"crypto/sha256"
	"directfin/internal/musiccatalog"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const KeyHeader = "X-Directfin-API-Key"
const maxBody = 4 << 20

type Config struct {
	Listen            string
	Upstream          string
	Key               string
	PublicURL         string
	UpstreamPublicURL string
	AuthMode          string
	GrantSecret       string
	CatalogURL        string
	CatalogProvider   *musiccatalog.Provider
	LocalMusicEnabled bool
	HistoryEnabled    bool

	CORSAllowedOrigins string

	BrowserAccountEnabled bool
}

// Load is opt-in and independent of the OpenSubsonic remote music feature.
func Load(getenv func(string) string) (Config, bool, error) {
	raw := getenv("DIRECTFIN_API_INVIDIOUS")
	if raw == "" {
		return Config{}, false, nil
	}
	enabled, err := strconv.ParseBool(raw)
	if err != nil {
		return Config{}, false, errors.New("DIRECTFIN_API_INVIDIOUS must be true or false")
	}
	if !enabled {
		return Config{}, false, nil
	}
	c := Config{Listen: getenv("DIRECTFIN_INVIDIOUS_LISTEN"), Upstream: getenv("DIRECTFIN_INVIDIOUS_URL"), Key: getenv("DIRECTFIN_INVIDIOUS_TEST_KEY")}
	c.AuthMode = getenv("DIRECTFIN_INVIDIOUS_AUTH_MODE")
	if raw := getenv("DIRECTFIN_INVIDIOUS_LOCAL_MUSIC"); raw != "" {
		c.LocalMusicEnabled, err = strconv.ParseBool(raw)
		if err != nil {
			return Config{}, false, errors.New("DIRECTFIN_INVIDIOUS_LOCAL_MUSIC must be true or false")
		}
		if c.LocalMusicEnabled && c.AuthMode != "multiuser" {
			return Config{}, false, errors.New("local Invidious music requires multiuser mode")
		}
	}
	if raw := getenv("DIRECTFIN_INVIDIOUS_HISTORY"); raw != "" {
		c.HistoryEnabled, err = strconv.ParseBool(raw)
		if err != nil || (c.HistoryEnabled && c.AuthMode != "multiuser") {
			return Config{}, false, errors.New("DIRECTFIN_INVIDIOUS_HISTORY requires multiuser mode and a boolean value")
		}
	}
	c.GrantSecret = getenv("DIRECTFIN_INVIDIOUS_GRANT_SECRET")
	c.CatalogURL = getenv("DIRECTFIN_YTMUSIC_API_URL")
	c.PublicURL = getenv("DIRECTFIN_INVIDIOUS_PUBLIC_URL")
	c.UpstreamPublicURL = getenv("DIRECTFIN_INVIDIOUS_UPSTREAM_PUBLIC_URL")
	c.CORSAllowedOrigins = getenv("DIRECTFIN_INVIDIOUS_CORS_ALLOWED_ORIGINS")
	if raw := getenv(browserAccountEnv); raw != "" {
		c.BrowserAccountEnabled, err = strconv.ParseBool(raw)
		if err != nil || (c.BrowserAccountEnabled && (c.AuthMode != "multiuser" || !c.HistoryEnabled || c.CORSAllowedOrigins == "")) {
			return Config{}, false, errors.New(browserAccountEnv + " requires multiuser history and explicit CORS origins")
		}
	}
	if c.Listen == "" {
		c.Listen = "127.0.0.1:8098"
	}
	if _, _, err := net.SplitHostPort(c.Listen); err != nil {
		return Config{}, false, errors.New("invalid DIRECTFIN_INVIDIOUS_LISTEN")
	}
	return c, true, nil
}

type Adapter struct {
	sponsorBlock  *adapterSponsorBlock
	corsOrigins   map[string]struct{}
	metrics       adapterMetrics
	catalog       *musicCatalog
	local         *localMusic
	history       HistoryBackend
	accountSlots  chan struct{}
	feed          *subscriptionFeed
	auth          Authorizer
	authSlots     chan struct{}
	origin        *url.URL
	key           [32]byte
	client        *http.Client
	slots         chan struct{}
	public, alias *url.URL
	grants        cipher.AEAD
	mediaClient   *http.Client
	mediaSlots    chan struct{}

	browserAccountEnabled bool
}

func New(c Config) (*Adapter, error) {
	return newAdapter(c, nil)
}

func NewMultiuser(c Config, auth Authorizer) (*Adapter, error) {
	if auth == nil || c.AuthMode != "multiuser" {
		return nil, errors.New("multiuser Invidious authorization required")
	}
	return newAdapter(c, auth)
}

func newAdapter(c Config, auth Authorizer) (*Adapter, error) {
	u, err := url.Parse(c.Upstream)
	if err != nil || u == nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil || (u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.Opaque != "" {
		return nil, errors.New("DIRECTFIN_INVIDIOUS_URL must be an HTTP(S) origin")
	}
	if c.AuthMode == "multiuser" {
		if auth == nil || c.Key != "" || !validGrantSecret(c.GrantSecret) {
			return nil, errors.New("multiuser Invidious requires an authorizer, a dedicated 64-character hex grant secret and no preview key")
		}
	} else if c.AuthMode == "" || c.AuthMode == "preview" {
		if auth != nil || c.GrantSecret != "" || len(c.Key) < 32 || len(c.Key) > 256 || strings.IndexFunc(c.Key, func(r rune) bool { return r < 33 || r > 126 }) >= 0 {
			return nil, errors.New("preview Invidious requires a 32-256 character test key and no multiuser grant secret")
		}
	} else {
		return nil, errors.New("invalid DIRECTFIN_INVIDIOUS_AUTH_MODE")
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = nil
	transport.MaxIdleConnsPerHost = 8
	transport.MaxConnsPerHost = 8
	a := &Adapter{auth: auth, authSlots: make(chan struct{}, 16), origin: u, key: sha256.Sum256([]byte(c.Key)), client: &http.Client{Transport: transport, Timeout: 15 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}, slots: make(chan struct{}, 8)}
	a.corsOrigins, err = parseMetadataCORSOrigins(c.CORSAllowedOrigins)
	if err != nil {
		return nil, err
	}
	if a.catalog, err = newMusicCatalog(c.CatalogURL); err != nil {
		return nil, err
	}
	if a.catalog != nil {
		a.catalog.shared = c.CatalogProvider
	}
	if err := a.initSponsorBlock(); err != nil {
		return nil, err
	}
	if err := a.initPlayback(c); err != nil {
		return nil, err
	}
	if c.BrowserAccountEnabled {
		if auth == nil || !c.HistoryEnabled || len(a.corsOrigins) == 0 || a.public == nil || a.public.Scheme != "https" {
			return nil, errors.New(browserAccountEnv + " requires multiuser history, HTTPS and explicit CORS origins")
		}
		a.browserAccountEnabled = true
	}
	return a, nil
}

var metadataPath = regexp.MustCompile(`^/api/v1/(search(/suggestions)?|trending|popular|resolveurl|comments/[A-Za-z0-9_-]{11}|channels/UC[A-Za-z0-9_-]{22}(/(videos|shorts|streams|playlists|releases|search|latest))?|playlists/[A-Za-z0-9_-]{1,150}|mixes/[A-Za-z0-9_-]{1,150})$`)
var imagePath = regexp.MustCompile(`^/(vi/[A-Za-z0-9_-]{11}/[A-Za-z0-9_-]{1,80}\.(jpg|webp)|ggpht/(ytc/)?[A-Za-z0-9_=,-]{1,512}|(s_p|pl_c|tvfilm_banner)/[A-Za-z0-9_-]{1,150}/[A-Za-z0-9_=-][A-Za-z0-9_.=-]{0,149}|sb/i[0-9]?/[A-Za-z0-9_-]{11}/[A-Za-z0-9_-]{1,80}/[A-Za-z0-9_-][A-Za-z0-9_.-]{0,79})$`)

func fail(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": msg})
}

func (a *Adapter) serveHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if strings.HasPrefix(r.URL.Path, browserAccountRoot) {
		a.serveBrowserAccount(w, r)
		return
	}
	if a.handleMetadataCORS(w, r) {
		return
	}
	if r.URL.Path == "/videoplayback" {
		// Bound and validate before decoding query parameters, even without a key.
		if len(r.URL.RawQuery) > 17000 {
			fail(w, 400, "invalid media request")
			return
		}
		q, err := url.ParseQuery(r.URL.RawQuery)
		if err != nil {
			fail(w, 400, "invalid media request")
			return
		}
		if q.Has("dfl") {
			a.serveLocalMedia(w, r)
			return
		}
		if a.public != nil && q.Has("df") {
			a.serveMedia(w, r)
			return
		}
	}
	if strings.HasPrefix(r.URL.Path, sponsorBlockPath) {
		a.serveSponsorBlock(w, r)
		return
	}
	subject, status := a.authorize(r)
	if status != 0 {
		authFailure(w, status)
		return
	}
	if a.history != nil && (r.URL.Path == "/login" || strings.HasPrefix(r.URL.Path, "/api/v1/auth/")) {
		a.serveHistory(w, r, subject)
		return
	}
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", "GET")
		fail(w, 405, "method not allowed")
		return
	}
	if r.URL.RawPath != "" || strings.Contains(r.URL.EscapedPath(), "%") || len(r.URL.RawQuery) > 4096 {
		fail(w, 400, "invalid request")
		return
	}
	// Private Directfin playlist IDs are never sent to the upstream.
	if strings.Contains(r.URL.Path, "/IVPLdf") || strings.Contains(r.URL.Path, "/VLIVPLdf") {
		fail(w, 404, "playlist unavailable")
		return
	}
	if a.serveLocalRoute(w, r, subject) {
		return
	}
	localRows, handled := a.prepareLocalSearch(w, r, subject)
	if handled {
		return
	}
	if a.public != nil && (videoPath.MatchString(r.URL.Path) || dashPath.MatchString(r.URL.Path)) {
		a.servePlaybackMetadata(w, r, subject)
		return
	}
	if r.URL.Path == "/api/v1/stats" {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"software": map[string]string{"name": "invidious", "version": "directfin-preview", "branch": "directfin"}})
		return
	}
	if r.URL.Path == "/api/v1/resolveurl" && !validResolveQuery(r.URL.RawQuery) {
		fail(w, 400, "invalid YouTube URL")
		return
	}
	if strings.HasPrefix(r.URL.Path, "/ggpht/dfcatalog_") {
		if a.catalog == nil || !catalogArtPath.MatchString(r.URL.Path) {
			fail(w, 404, "catalog artwork unavailable")
			return
		}
		a.catalog.serveArtwork(w, r)
		return
	}
	isImage := imagePath.MatchString(r.URL.Path)
	isAsset := assetPath.MatchString(r.URL.Path)
	if !isImage && !isAsset && !metadataPath.MatchString(r.URL.Path) {
		fail(w, 404, "unsupported compatibility route")
		return
	}
	// Fixed upstream and fresh request: no client cookies, authorization, or headers.
	target := *a.origin
	target.Path = r.URL.Path
	target.RawQuery = r.URL.RawQuery
	select {
	case a.slots <- struct{}{}:
		defer func() { <-a.slots }()
	default:
		fail(w, 503, "upstream busy")
		return
	}
	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, target.String(), nil)
	if err != nil {
		fail(w, 502, "upstream unavailable")
		return
	}
	if isImage {
		req.Header.Set("Accept", "image/*")
	} else if isAsset {
		req.Header.Set("Accept", "application/json, text/vtt")
	} else {
		req.Header.Set("Accept", "application/json")
	}
	res, err := a.client.Do(req)
	if err != nil {
		if len(localRows) > 0 && r.Context().Err() == nil {
			if status := a.localAllowed(r, subject); status != 0 {
				authFailure(w, status)
				return
			}
			writeLocalSearch(w, localRows)
			return
		}
		fail(w, 502, "upstream unavailable")
		return
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		if len(localRows) > 0 && res.Header.Get("Retry-After") == "" && (res.StatusCode == 500 || res.StatusCode == 502 || res.StatusCode == 503 || res.StatusCode == 504) {
			typ, _, _ := mime.ParseMediaType(res.Header.Get("Content-Type"))
			if typ == "application/json" {
				if status := a.localAllowed(r, subject); status != 0 {
					authFailure(w, status)
					return
				}
				writeLocalSearch(w, localRows)
				return
			}
		}
		// Recover only extraction failures for a specifically selected track.
		// Close the failed response before reusing the existing metadata slot.
		if (res.StatusCode == 500 || res.StatusCode == 502) && res.Header.Get("Retry-After") == "" {
			if label, ok := transcriptLabel(&target); ok {
				res.Body.Close()
				if body := a.captionTranscript(r.Context(), &target, label); body != nil {
					w.Header().Set("Content-Type", "application/json")
					_, _ = w.Write(body)
					return
				}
			}
		}
		if a.catalog != nil && res.Header.Get("Retry-After") == "" && (res.StatusCode == 404 || res.StatusCode == 500 || res.StatusCode == 502) {
			typ, _, _ := mime.ParseMediaType(res.Header.Get("Content-Type"))
			if typ == "application/json" {
				res.Body.Close()
				if recovered := a.catalog.detail(r.Context(), r, nil); recovered != nil {
					if body, e := json.Marshal(recovered); e == nil && len(body) <= maxBody {
						w.Header().Set("Content-Type", "application/json")
						_, _ = w.Write(body)
						return
					}
				}
			}
		}
		// Do not expose upstream redirects, auth pages, or bodies.
		switch res.StatusCode {
		case 404:
			fail(w, 404, "upstream resource not found")
		case 429:
			fail(w, 429, "upstream rate limited")
		default:
			fail(w, 502, "upstream request failed")
		}
		return
	}
	typ, _, err := mime.ParseMediaType(res.Header.Get("Content-Type"))
	if err != nil || (isImage && typ != "image/jpeg" && typ != "image/png" && typ != "image/webp") || (!isImage && typ != "application/json" && !(isAsset && typ == "text/vtt" && !strings.Contains(r.URL.Path, "/transcripts/"))) {
		fail(w, 502, "unexpected upstream content")
		return
	}
	body, err := io.ReadAll(io.LimitReader(res.Body, maxBody+1))
	if err != nil || len(body) > maxBody {
		fail(w, 502, "invalid upstream response")
		return
	}
	// A successful but empty canonical caption response is not playable.
	// Resolve the signed track internally without exposing the watch page.
	if typ == "text/vtt" && res.Header.Get("Retry-After") == "" {
		if label, ok := captionLabel(&target); ok && emptyCaptionVTT(body, label) {
			res.Body.Close()
			if recovered := a.companionCaptions(r.Context(), &target, label); recovered != nil {
				body = recovered
			}
		}
	}
	if typ == "application/json" {
		var payload any
		if json.Unmarshal(body, &payload) != nil {
			fail(w, 502, "invalid upstream JSON")
			return
		}
		// Convert same-origin artwork links to relative paths. Do not proxy or expose
		// playback URLs in this browsing-only preview.
		payload = sanitize(payload, a.origin, a.alias)
		if a.catalog != nil && musicSearchRequest(r) {
			// Keep the ordinary first page when the optional catalog is down.
			if rows, ok := payload.([]any); ok {
				if merged := a.catalog.mergeDiscovery(r.Context(), r.URL.Query(), rows); merged != nil {
					if encoded, e := json.Marshal(merged); e == nil && len(encoded) <= maxBody {
						payload = merged
					}
				}
			}
		}
		// The reserved local namespaces are authoritative only in the local
		// index; do not accept upstream rows that impersonate them.
		if r.URL.Path == "/api/v1/search" {
			if rows, ok := payload.([]any); ok {
				payload = filterReservedSearchRows(rows)
			}
		}
		if len(localRows) > 0 {
			// Recheck local permission after potentially slow upstream discovery.
			if status := a.localAllowed(r, subject); status != 0 {
				authFailure(w, status)
				return
			}
			if rows, ok := payload.([]any); ok {
				payload = mergeLocalSearch(localRows, rows)
			}
		}
		if a.catalog != nil && res.Header.Get("Retry-After") == "" {
			if m, ok := payload.(map[string]any); ok {
				if enriched := a.catalog.detail(r.Context(), r, m); enriched != nil {
					payload = enriched
				}
			}
		}
		// Only canonical, successful album responses can be reconciled.
		// The catalog fallback deliberately remains remote-only.
		if res.Header.Get("Retry-After") == "" {
			if m, ok := payload.(map[string]any); ok {
				if status := a.reconcileAlbum(r, subject, m); status != 0 {
					authFailure(w, status)
					return
				}
			}
		}
		if isAsset {
			a.cleanAssetPayload(payload, &target)
		}
		body, err = json.Marshal(payload)
		if err != nil || len(body) > maxBody {
			fail(w, 502, "invalid upstream JSON")
			return
		}
	} else if typ == "text/vtt" && strings.Contains(r.URL.Path, "/storyboards/") {
		body, err = a.rewriteStoryboard(body, &target)
		if err != nil || len(body) > maxBody {
			fail(w, 502, "unsupported storyboard response")
			return
		}
	}
	w.Header().Set("Content-Type", typ)
	_, _ = w.Write(body)
}

func sanitize(v any, origins ...*url.URL) any {
	switch x := v.(type) {
	case map[string]any:
		for k, value := range x {
			switch strings.ToLower(k) {
			case "adaptiveformats", "formatstreams", "dashurl", "hlsurl", "dashmanifesturl", "hlsmanifesturl":
				delete(x, k)
			default:
				x[k] = sanitize(value, origins...)
			}
		}
	case []any:
		for i, item := range x {
			x[i] = sanitize(item, origins...)
		}
	case string:
		u, err := url.Parse(x)
		if err == nil && u.IsAbs() && u.User == nil && u.Fragment == "" && u.RawPath == "" && imagePath.MatchString(u.Path) {
			for _, origin := range origins {
				if sameOrigin(u, origin) {
					return u.RequestURI()
				}
			}
		}
	}
	return v
}
