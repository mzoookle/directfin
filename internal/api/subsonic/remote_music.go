package subsonic

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"directfin/internal/musiccatalog"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"mime"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const remotePrefix = "yt:"
const remoteResultLimit = 30
const remoteJSONLimit = 2 << 20
const remoteArtLimit = 2 << 20
const remoteMetadataSlots = 8
const remoteStreamSlots = 8

var videoID = regexp.MustCompile(`^[A-Za-z0-9_-]{11}$`)
var singleRange = regexp.MustCompile(`^bytes=([0-9]+-[0-9]*|-[0-9]+)$`)

// RemoteMusic is an optional, read-only, same-origin Invidious provider.
// No upstream credentials, cookies, redirects, signed URL persistence or downloads.
type RemoteMusic struct {
	origin          *url.URL
	mode            string
	metadata, media *http.Client
	slots           chan struct{}
	streamSlots     chan struct{}
	catalog         *musicCatalog
	shared          *musiccatalog.Provider
}

// WithCatalogProvider is startup-only. It preserves nil/disabled providers.
func (p *RemoteMusic) WithCatalogProvider(shared *musiccatalog.Provider) *RemoteMusic {
	if p != nil && p.catalog != nil {
		p.shared = shared
	}
	return p
}

func NewRemoteMusic(origin, mode string, catalogOrigin ...string) *RemoteMusic {
	if origin == "" {
		slog.Debug("remote music disabled", "provider", "invidious")
		return nil
	}
	u, err := url.Parse(origin)
	if err != nil || u.Hostname() == "" || u.User != nil || (u.Scheme != "https" && u.Scheme != "http") || (u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return nil
	}
	slog.Info("remote music initialized", "provider", "invidious", "mode", mode)
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.Proxy = nil
	tr.DisableCompression = true
	tr.ResponseHeaderTimeout = 10 * time.Second
	tr.MaxConnsPerHost = 8
	tr.MaxIdleConnsPerHost = 4
	noRedirect := func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	// A long-running audio response must not occupy a metadata connection.
	mediaTransport := tr.Clone()
	p := &RemoteMusic{origin: u, mode: mode, metadata: &http.Client{Transport: tr, Timeout: 10 * time.Second, CheckRedirect: noRedirect}, media: &http.Client{Transport: mediaTransport, Timeout: 45 * time.Minute, CheckRedirect: noRedirect}, slots: make(chan struct{}, remoteMetadataSlots), streamSlots: make(chan struct{}, remoteStreamSlots)}
	if len(catalogOrigin) > 0 {
		p.catalog = newMusicCatalog(catalogOrigin[0])
	}
	return p
}

func remoteVideoID(id string) (string, bool) {
	v, ok := strings.CutPrefix(id, remotePrefix)
	return v, ok && videoID.MatchString(v)
}
func (p *RemoteMusic) endpoint(path string, q url.Values) *url.URL {
	u := *p.origin
	u.Path, u.RawPath, u.RawQuery = path, "", q.Encode()
	return &u
}
func acquireRemoteSlot(ctx context.Context, slots chan struct{}) bool {
	if ctx.Err() != nil {
		return false
	}
	select {
	case <-ctx.Done():
		return false
	case slots <- struct{}{}:
		return true
	default:
		return false
	}
}
func (p *RemoteMusic) acquire(ctx context.Context) bool { return acquireRemoteSlot(ctx, p.slots) }
func (p *RemoteMusic) release()                         { <-p.slots }

// Log only fixed operation names and error categories; never upstream URLs,
// response bodies, credentials, query strings, or raw transport errors.
func remoteOperation(path string) string {
	switch {
	case path == "/v1/search":
		return "catalog_search"
	case path == "/v1/artists":
		return "catalog_artists"
	case path == "/v1/albums":
		return "catalog_albums"
	case path == "/v1/artist":
		return "catalog_artist"
	case path == "/v1/album":
		return "catalog_album"
	case path == "/v1/radio":
		return "catalog_radio"
	case path == "/v1/lyrics":
		return "catalog_lyrics"
	case path == "/api/v1/search":
		return "search"
	case strings.HasPrefix(path, "/api/v1/videos/"):
		return "metadata"
	case strings.HasPrefix(path, "/vi/"):
		return "artwork"
	default:
		return "audio"
	}
}

func remoteErrorCategory(err error) string {
	var dns *net.DNSError
	var cert *tls.CertificateVerificationError
	var unknown x509.UnknownAuthorityError
	var invalid x509.CertificateInvalidError
	var hostname x509.HostnameError
	var tlsHeader tls.RecordHeaderError
	var netErr net.Error
	var op *net.OpError
	switch {
	case errors.Is(err, context.Canceled):
		return "canceled"
	case errors.Is(err, context.DeadlineExceeded):
		return "timeout"
	case errors.As(err, &dns):
		return "dns"
	case errors.As(err, &cert), errors.As(err, &unknown), errors.As(err, &invalid), errors.As(err, &hostname):
		return "tls_certificate"
	case errors.As(err, &tlsHeader):
		return "tls_protocol"
	case errors.As(err, &netErr) && netErr.Timeout():
		return "timeout"
	case errors.As(err, &op):
		return "network"
	default:
		return "transport"
	}
}

func (p *RemoteMusic) searchAllowed(localMatches, pageMatches, offset, count int) bool {
	reason := ""
	switch {
	case p == nil:
		reason = "disabled"
	case count == 0:
		reason = "no_song_slots_requested"
	case pageMatches >= count:
		reason = "local_page_full"
	case offset >= localMatches+remoteResultLimit:
		reason = "offset_outside_remote_window"
	case p.mode == "fallback" && localMatches > 0:
		reason = "fallback_local_matches"
	}
	if reason != "" {
		slog.Debug("remote music search skipped", "reason", reason, "local_matches", localMatches, "song_count", count, "song_offset", offset)
		return false
	}
	slog.Debug("remote music search selected", "local_matches", localMatches, "song_count", count, "song_offset", offset)
	return true
}

func (p *RemoteMusic) request(ctx context.Context, client *http.Client, method string, u *url.URL, accept, byteRange string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, u.String(), nil)
	if err != nil {
		return nil, errors.New("invalid upstream request")
	}
	req.Header.Set("Accept", accept)
	req.Header.Set("Accept-Encoding", "identity")
	if byteRange != "" {
		req.Header.Set("Range", byteRange)
	}
	operation := remoteOperation(u.Path)
	if catalogArtworkURL(u.String()) != nil {
		operation = "catalog_artwork"
	}
	start := time.Now()
	resp, err := client.Do(req)
	if err != nil {
		category := remoteErrorCategory(err)
		if category == "canceled" {
			slog.Debug("remote music upstream canceled", "operation", operation)
		} else {
			slog.Warn("remote music upstream request failed", "operation", operation, "reason", category, "duration_ms", time.Since(start).Milliseconds())
		}
		return nil, errors.New("upstream request failed")
	}
	slog.Debug("remote music upstream response", "operation", operation, "status", resp.StatusCode, "duration_ms", time.Since(start).Milliseconds())
	if enc := resp.Header.Get("Content-Encoding"); enc != "" && !strings.EqualFold(enc, "identity") {
		resp.Body.Close()
		slog.Warn("remote music upstream rejected", "operation", operation, "reason", "unexpected_encoding", "status", resp.StatusCode)
		return nil, errors.New("unexpected upstream encoding")
	}
	return resp, nil
}
func (p *RemoteMusic) json(ctx context.Context, u *url.URL, out any) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if data, ok := p.shared.Detail(u, remoteJSONLimit); ok {
		if json.Unmarshal(data, out) != nil {
			return errors.New("invalid upstream metadata")
		}
		return nil
	}
	resp, err := p.request(ctx, p.metadata, http.MethodGet, u, "application/json", "")
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		slog.Warn("remote music upstream rejected", "operation", remoteOperation(u.Path), "reason", "http_status", "status", resp.StatusCode)
		return errors.New("upstream metadata unavailable")
	}
	data, err := musiccatalog.ReadBody(resp, remoteJSONLimit, false)
	if err != nil {
		slog.Warn("remote music upstream rejected", "operation", remoteOperation(u.Path), "reason", "metadata_read_or_size")
		return errors.New("invalid upstream metadata size")
	}
	if json.Unmarshal(data, out) != nil {
		slog.Warn("remote music upstream rejected", "operation", remoteOperation(u.Path), "reason", "invalid_json")
		return errors.New("invalid upstream metadata")
	}
	p.shared.RememberDetail(u, resp, data)
	return nil
}

type remoteFormat struct {
	URL     string `json:"url"`
	Type    string `json:"type"`
	Bitrate string `json:"bitrate"`
}
type remoteVideo struct {
	Type              string         `json:"type"`
	ID                string         `json:"videoId"`
	Title             string         `json:"title"`
	Author            string         `json:"author"`
	Album             string         `json:"-"`
	Catalog           bool           `json:"-"`
	ArtistID, AlbumID string         `json:"-"`
	Duration          int            `json:"lengthSeconds"`
	Live              bool           `json:"liveNow"`
	Upcoming          bool           `json:"isUpcoming"`
	Paid              bool           `json:"paid"`
	Premium           bool           `json:"premium"`
	Error             string         `json:"error"`
	Formats           []remoteFormat `json:"adaptiveFormats"`
}

func (v remoteVideo) valid() bool {
	return videoID.MatchString(v.ID) && strings.TrimSpace(v.Title) != "" && len(v.Title) <= 1000 && len(v.Author) <= 1000 && v.Duration > 0 && v.Duration <= 60*60 && !v.Live && !v.Upcoming && !v.Paid && !v.Premium && v.Error == ""
}
func remoteKey(title, artist string) string {
	artist = normalizedArtist(artist)
	title = normalizeMusicText(title)
	if artist == "" || title == "" {
		return ""
	}
	return artist + "\x00" + title
}
func (v remoteVideo) song() map[string]any {
	id := remotePrefix + v.ID
	m := map[string]any{"id": id, "title": v.Title, "artist": v.Author, "album": v.Album, "coverArt": id, "isDir": false, "isVideo": false, "type": "music", "duration": v.Duration, "suffix": "m4a", "contentType": "audio/mp4"}
	if v.Catalog {
		m["catalogSource"] = "ytmusicapi"
		if catalogArtistID.MatchString(v.ArtistID) {
			m["artistId"] = artistPrefix + v.ArtistID
		}
		if catalogAlbumID.MatchString(v.AlbumID) {
			m["albumId"] = albumPrefix + v.AlbumID
		}
	}
	return m
}

// Search augments local results; no request is made for empty queries or when
// the local page is complete. Duplicate matching is deliberately conservative.
func (p *RemoteMusic) search(ctx context.Context, query string, existing map[string]bool) []map[string]any {
	out := []map[string]any{}
	if p == nil || strings.TrimSpace(query) == "" || len(query) > 200 {
		slog.Debug("remote music search skipped", "reason", "disabled_or_invalid_query")
		return out
	}
	if !p.acquire(ctx) {
		slog.Debug("remote music search skipped", "reason", "busy_or_canceled")
		return out
	}
	defer p.release()
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	var results []remoteVideo
	source := "invidious"
	if p.catalog != nil {
		results = p.catalogSearch(ctx, query)
		if len(results) > 0 {
			source = "ytmusicapi"
		} else {
			slog.Debug("remote music catalog fallback", "reason", "unavailable_or_empty")
		}
	}
	if source == "invidious" && p.json(ctx, p.endpoint("/api/v1/search", url.Values{"q": {query + " music"}, "type": {"video"}}), &results) != nil {
		return out
	}
	seen := map[string]bool{}
	for _, v := range results {
		if v.Type != "video" || !v.valid() || seen[v.ID] {
			continue
		}
		keys := remoteMatchKeys(v.Title, v.Author)
		duplicate := false
		for _, key := range keys {
			if existing[key] || seen[key] {
				duplicate = true
				break
			}
		}
		if duplicate {
			continue
		}
		seen[v.ID] = true
		for _, key := range keys {
			seen[key] = true
		}
		out = append(out, v.song())
		if len(out) >= remoteResultLimit {
			break
		}
	}
	slog.Debug("remote music search complete", "source", source, "received", len(results), "accepted", len(out))
	return out
}
func (p *RemoteMusic) details(ctx context.Context, id string) (remoteVideo, error) {
	var v remoteVideo
	if !videoID.MatchString(id) {
		return v, errors.New("invalid remote track")
	}
	err := p.json(ctx, p.endpoint("/api/v1/videos/"+id, url.Values{"local": {"true"}}), &v)
	if err != nil || v.ID != id || !v.valid() {
		return remoteVideo{}, errors.New("remote track unavailable")
	}
	return v, nil
}

func (p *RemoteMusic) getSong(ctx context.Context, id string) (map[string]any, error) {
	if !p.acquire(ctx) {
		return nil, errors.New("remote provider busy")
	}
	defer p.release()
	v, err := p.details(ctx, id)
	if err != nil {
		return nil, err
	}
	if p.audio(v) == nil {
		return nil, errors.New("no compatible proxied M4A audio")
	}
	if p.catalog != nil {
		if hit, ok := p.catalog.lookup(id); ok {
			v.Title, v.Author, v.Album = hit.Title, hit.Artist, hit.Album
			v.Catalog, v.ArtistID, v.AlbumID = true, hit.ArtistID, hit.AlbumID
		}
	}
	return v.song(), nil
}

// Accept only advertised audio-only MP4 formats on the configured origin and
// the exact known media proxy paths. Never reconstruct or expose signed URLs.
func (p *RemoteMusic) mediaURL(raw string) *url.URL {
	u, e := url.Parse(raw)
	if e != nil || u.User != nil || u.Fragment != "" || u.Opaque != "" {
		return nil
	}
	u = p.origin.ResolveReference(u)
	if u.Scheme != p.origin.Scheme || !strings.EqualFold(u.Host, p.origin.Host) || u.User != nil || u.RawPath != "" || (u.Path != "/videoplayback" && u.Path != "/companion/videoplayback") {
		return nil
	}
	return u
}
func (p *RemoteMusic) audio(v remoteVideo) *url.URL {
	var chosen *url.URL
	best := -1
	for _, f := range v.Formats {
		mt, params, e := mime.ParseMediaType(f.Type)
		if e != nil || mt != "audio/mp4" {
			continue
		}
		if codec := params["codecs"]; codec != "" && !strings.HasPrefix(codec, "mp4a.") {
			continue
		}
		u := p.mediaURL(f.URL)
		if u == nil {
			continue
		}
		bitrate, _ := strconv.Atoi(f.Bitrate)
		if bitrate > best {
			best, chosen = bitrate, u
		}
	}
	return chosen
}

func (p *RemoteMusic) stream(w http.ResponseWriter, r *http.Request, id string) error {
	byteRange := r.Header.Get("Range")
	if byteRange != "" && (len(byteRange) > 128 || !singleRange.MatchString(byteRange)) {
		http.Error(w, "Unsupported range", http.StatusRequestedRangeNotSatisfiable)
		return nil
	}
	if !acquireRemoteSlot(r.Context(), p.streamSlots) {
		return errors.New("remote stream capacity reached")
	}
	defer func() { <-p.streamSlots }()
	// Hold a metadata permit only while resolving the fresh upstream URL.
	if !p.acquire(r.Context()) {
		return errors.New("remote provider busy")
	}
	v, err := p.details(r.Context(), id)
	p.release()
	if err != nil {
		return err
	}
	u := p.audio(v)
	if u == nil {
		return errors.New("no compatible proxied M4A audio")
	}
	method := http.MethodGet
	if r.Method == http.MethodHead {
		method = http.MethodHead
	}
	resp, err := p.request(r.Context(), p.media, method, u, "audio/mp4", byteRange)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusRequestedRangeNotSatisfiable {
		if s := resp.Header.Get("Content-Range"); strings.HasPrefix(s, "bytes */") {
			w.Header().Set("Content-Range", s)
		}
		w.WriteHeader(resp.StatusCode)
		return nil
	}
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusPartialContent {
		return errors.New("remote stream unavailable")
	}
	mt, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	if mt != "audio/mp4" && mt != "application/octet-stream" {
		return errors.New("unexpected upstream audio type")
	}
	if resp.StatusCode == http.StatusPartialContent && (byteRange == "" || !strings.HasPrefix(resp.Header.Get("Content-Range"), "bytes ")) {
		return errors.New("invalid upstream range")
	}
	w.Header().Set("Content-Type", "audio/mp4")
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	for _, k := range []string{"Content-Length", "Content-Range", "Accept-Ranges"} {
		if v := resp.Header.Get(k); v != "" {
			w.Header().Set(k, v)
		}
	}
	w.WriteHeader(resp.StatusCode)
	if method != http.MethodHead {
		_, _ = io.Copy(w, resp.Body)
	} // headers committed; never append an XML error to audio
	return nil
}
func (p *RemoteMusic) cover(w http.ResponseWriter, r *http.Request, id string) error {
	if p.HasCatalog() && p.serveCatalogArtwork(w, r, remotePrefix+id) == nil {
		return nil
	}
	if !p.acquire(r.Context()) {
		return errors.New("remote provider busy")
	}
	defer p.release()
	resp, err := p.request(r.Context(), p.metadata, http.MethodGet, p.endpoint("/vi/"+id+"/mqdefault.jpg", nil), "image/jpeg,image/png,image/webp", "")
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return errors.New("remote artwork unavailable")
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, remoteArtLimit+1))
	if err != nil || len(data) > remoteArtLimit {
		return errors.New("invalid artwork size")
	}
	mt := http.DetectContentType(data)
	if mt != "image/jpeg" && mt != "image/png" && mt != "image/webp" {
		return errors.New("invalid artwork type")
	}
	w.Header().Set("Content-Type", mt)
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	w.Header().Set("Cache-Control", "private, max-age=300")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if r.Method != http.MethodHead {
		_, _ = w.Write(data)
	}
	return nil
}
