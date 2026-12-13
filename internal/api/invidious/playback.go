package invidious

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"encoding/xml"
	"errors"
	"io"
	"mime"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var videoPath = regexp.MustCompile(`^/api/v1/videos/[A-Za-z0-9_-]{11}$`)
var dashPath = regexp.MustCompile(`^/api/manifest/dash/id/[A-Za-z0-9_-]{11}$`)
var regionPattern = regexp.MustCompile(`^[A-Za-z]{2}$`)
var rangePattern = regexp.MustCompile(`^bytes=([0-9]{1,19}-[0-9]{0,19}|-[0-9]{1,19})$`)
var contentRangePattern = regexp.MustCompile(`^bytes [0-9]+-[0-9]+/([0-9]+|\*)$`)

const grantTTL = 2 * time.Hour
const maxMediaQuery = 8192

func playbackOrigin(raw string) (*url.URL, error) {
	u, e := url.Parse(raw)
	if e != nil || u == nil || (u.Scheme != "https" && u.Scheme != "http") || u.Hostname() == "" || u.User != nil || (u.Path != "" && u.Path != "/") || u.RawPath != "" || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.Opaque != "" {
		return nil, errors.New("invalid Invidious playback origin")
	}
	u.Path = ""
	return u, nil
}
func (a *Adapter) initPlayback(c Config) error {
	if c.PublicURL == "" {
		if c.UpstreamPublicURL != "" {
			return errors.New("upstream public URL requires DIRECTFIN_INVIDIOUS_PUBLIC_URL")
		}
		return nil
	}
	var err error
	if a.public, err = playbackOrigin(c.PublicURL); err != nil {
		return err
	}
	if c.UpstreamPublicURL != "" {
		if a.alias, err = playbackOrigin(c.UpstreamPublicURL); err != nil {
			return err
		}
	}
	// Preview keys are shared with clients; never derive a grant signing key
	// from one. Preview grants are deliberately invalidated on restart.
	var key [32]byte
	if a.auth != nil {
		key = sha256.Sum256([]byte("directfin-invidious-multiuser-media-v1\x00" + c.GrantSecret))
	} else if _, err := rand.Read(key[:]); err != nil {
		return errors.New("could not initialize preview playback grants")
	}
	defer clear(key[:])
	block, err := aes.NewCipher(key[:])
	if err != nil {
		return err
	}
	a.grants, err = cipher.NewGCM(block)
	if err != nil {
		return err
	}
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.Proxy = nil
	tr.MaxConnsPerHost = 8
	tr.MaxIdleConnsPerHost = 8
	tr.ResponseHeaderTimeout = 20 * time.Second
	tr.DisableCompression = true
	a.mediaClient = &http.Client{Transport: tr, Timeout: 2 * time.Hour, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	a.mediaSlots = make(chan struct{}, 8)
	return nil
}
func sameOrigin(a, b *url.URL) bool {
	return a != nil && b != nil && strings.EqualFold(a.Scheme, b.Scheme) && strings.EqualFold(a.Host, b.Host)
}
func mediaPath(p string) bool {
	return p == "/videoplayback" || p == "/companion/videoplayback" || p == "/api/manifest/dash/id/videoplayback"
}

// Only exact query-style upstream routes are supported. No client-selected host,
// path traversal, or redirect to external origins is permitted.
func (a *Adapter) approved(raw string, base *url.URL) (*url.URL, error) {
	u, e := url.Parse(raw)
	if e != nil || u == nil || u.User != nil || u.Fragment != "" || u.Opaque != "" || strings.Contains(raw, "\\") {
		return nil, errors.New("invalid media reference")
	}
	u = base.ResolveReference(u)
	if (!sameOrigin(u, a.origin) && !sameOrigin(u, a.alias)) || u.RawPath != "" || strings.Contains(u.EscapedPath(), "%") || len(u.RawQuery) > maxMediaQuery {
		return nil, errors.New("unapproved media reference")
	}
	return u, nil
}
func (a *Adapter) upstream(u *url.URL) string {
	v := *a.origin
	v.Path = u.Path
	v.RawPath = ""
	v.RawQuery = u.RawQuery
	v.ForceQuery = false
	return v.String()
}

// Bind playback grants to their configured destination, not the request Host
// or proxy headers. Leave the account cookie encryption domain unchanged.
func (a *Adapter) playbackAAD(domain string) []byte {
	return []byte(domain + "\x00" + a.public.Scheme + "://" + a.public.Host + "\x00" + a.origin.Scheme + "://" + a.origin.Host)
}

type mediaGrant struct {
	Path, Query string
	Expires     int64
	Subject     GrantSubject `json:"subject,omitempty"`
}

func (a *Adapter) sealMedia(u *url.URL, subject GrantSubject) (string, error) {
	if !mediaPath(u.Path) || u.RawQuery == "" {
		return "", errors.New("unsupported media path")
	}
	raw, e := json.Marshal(mediaGrant{Path: u.Path, Query: u.RawQuery, Expires: time.Now().Add(grantTTL).Unix(), Subject: subject})
	if e != nil {
		return "", e
	}
	nonce := make([]byte, a.grants.NonceSize())
	if _, e = rand.Read(nonce); e != nil {
		return "", e
	}
	token := base64.RawURLEncoding.EncodeToString(a.grants.Seal(nonce, nonce, raw, a.playbackAAD("directfin-media-v2")))
	v := *a.public
	v.Path = "/videoplayback"
	v.RawQuery = "df=" + token
	return v.String(), nil
}
func (a *Adapter) openMedia(token string) (*url.URL, GrantSubject, error) {
	invalid := errors.New("invalid or expired media grant")
	if len(token) > 16000 {
		return nil, GrantSubject{}, invalid
	}
	b, e := base64.RawURLEncoding.DecodeString(token)
	if e != nil || len(b) < a.grants.NonceSize()+a.grants.Overhead() {
		return nil, GrantSubject{}, invalid
	}
	n := a.grants.NonceSize()
	raw, e := a.grants.Open(nil, b[:n], b[n:], a.playbackAAD("directfin-media-v2"))
	if e != nil {
		return nil, GrantSubject{}, invalid
	}
	var g mediaGrant
	if json.Unmarshal(raw, &g) != nil || g.Expires <= time.Now().Unix() || !mediaPath(g.Path) || g.Query == "" || len(g.Query) > maxMediaQuery {
		return nil, GrantSubject{}, invalid
	}
	if (a.auth != nil && !g.Subject.valid()) || (a.auth == nil && g.Subject != (GrantSubject{})) {
		return nil, GrantSubject{}, invalid
	}
	return &url.URL{Path: g.Path, RawQuery: g.Query}, g.Subject, nil
}
func (a *Adapter) rewriteMedia(raw string, base *url.URL, subject GrantSubject) (string, error) {
	u, e := a.approved(raw, base)
	if e != nil {
		return "", e
	}
	return a.sealMedia(u, subject)
}
func (a *Adapter) servePlaybackMetadata(w http.ResponseWriter, r *http.Request, subject GrantSubject) {
	select {
	case a.slots <- struct{}{}:
		defer func() { <-a.slots }()
	default:
		fail(w, 503, "upstream busy")
		return
	}
	target := *a.origin
	target.Path = r.URL.Path
	target.RawQuery = "local=true"
	if region := r.URL.Query().Get("region"); len(region) == 2 && regionPattern.MatchString(region) {
		target.RawQuery += "&region=" + region
	}
	isDash := dashPath.MatchString(r.URL.Path)
	if isDash && r.URL.Query().Get("unique_res") == "true" {
		target.RawQuery += "&unique_res=true"
	}
	var res *http.Response
	for i := 0; i < 2; i++ {
		req, e := http.NewRequestWithContext(r.Context(), http.MethodGet, a.upstream(&target), nil)
		if e != nil {
			fail(w, 502, "upstream unavailable")
			return
		}
		if isDash {
			req.Header.Set("Accept", "application/dash+xml")
		} else {
			req.Header.Set("Accept", "application/json")
		}
		res, e = a.client.Do(req)
		if e != nil {
			fail(w, 502, "upstream unavailable")
			return
		}
		if isDash && i == 0 && (res.StatusCode == 301 || res.StatusCode == 302 || res.StatusCode == 307 || res.StatusCode == 308) {
			next, e := a.approved(res.Header.Get("Location"), &target)
			res.Body.Close()
			if e != nil || next.Path != "/companion"+r.URL.Path || next.Query().Get("local") != "true" {
				fail(w, 502, "unsupported manifest redirect")
				return
			}
			target = *next
			continue
		}
		break
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		switch res.StatusCode {
		case 404:
			fail(w, 404, "upstream resource not found")
		case 429:
			fail(w, 429, "upstream rate limited")
		default:
			fail(w, 502, "upstream playback metadata failed")
		}
		return
	}
	typ, _, e := mime.ParseMediaType(res.Header.Get("Content-Type"))
	if e != nil || (!isDash && typ != "application/json") || (isDash && typ != "application/dash+xml" && typ != "application/xml" && typ != "text/xml") {
		fail(w, 502, "unexpected upstream content")
		return
	}
	body, e := io.ReadAll(io.LimitReader(res.Body, maxBody+1))
	if e != nil || len(body) > maxBody {
		fail(w, 502, "invalid upstream response")
		return
	}
	if isDash {
		body, e = a.rewriteDASH(body, &target, subject)
		typ = "application/dash+xml"
	} else {
		body, e = a.rewriteVideo(body, &target, r.URL.Path, subject)
		if e == nil && res.Header.Get("Retry-After") == "" {
			body = a.enrichRemoteRecommendations(r, subject, body)
		}
	}
	if e != nil || len(body) > maxBody {
		fail(w, 502, "unsupported playback metadata")
		return
	}
	w.Header().Set("Content-Type", typ)
	_, _ = w.Write(body)
}
func (a *Adapter) rewriteVideo(body []byte, base *url.URL, path string, subject GrantSubject) ([]byte, error) {
	var v map[string]any
	if json.Unmarshal(body, &v) != nil || v == nil || stringField(v, "videoId") != strings.TrimPrefix(path, "/api/v1/videos/") {
		return nil, errors.New("invalid video JSON")
	}
	formats := map[string]any{}
	for _, k := range []string{"adaptiveFormats", "formatStreams"} {
		out := []any{}
		if rows, ok := v[k].([]any); ok {
			for _, row := range rows {
				m, ok := row.(map[string]any)
				if !ok {
					continue
				}
				raw, _ := m["url"].(string)
				rewritten, e := a.rewriteMedia(raw, base, subject)
				if e != nil {
					continue
				}
				m["url"] = rewritten
				out = append(out, m)
			}
		}
		formats[k] = out
	}
	// Drop upstream format/manifest URLs from the general payload; restore only
	// validated direct playback rows and a Directfin DASH route. HLS is out of scope.
	sanitize(v, a.origin, a.alias)
	a.cleanAssetPayload(v, base)
	// A remote recommendation cannot assign a synthetic local identity.
	if rows, ok := v["recommendedVideos"].([]any); ok {
		clean := make([]any, 0, len(rows))
		for _, row := range rows {
			if m, ok := row.(map[string]any); ok && localTrackPattern.MatchString(stringField(m, "videoId")) {
				continue
			}
			clean = append(clean, row)
		}
		v["recommendedVideos"] = clean
	}
	for k, x := range formats {
		v[k] = x
	}
	if len(formats["adaptiveFormats"].([]any)) > 0 {
		u := *a.public
		u.Path = "/api/manifest/dash/id/" + strings.TrimPrefix(path, "/api/v1/videos/")
		u.RawQuery = "local=true"
		v["dashUrl"] = u.String()
	}
	return json.Marshal(v)
}

// Static, single-file SegmentBase manifests only. Reject dynamic/template and
// external-resource features instead of forwarding unvalidated URLs.
func (a *Adapter) rewriteDASH(body []byte, base *url.URL, subject GrantSubject) ([]byte, error) {
	d := xml.NewDecoder(bytes.NewReader(body))
	var out bytes.Buffer
	e := xml.NewEncoder(&out)
	depth, count := 0, 0
	root := false
	// RawToken retains original prefixes; encoder needs literal qualified names
	// to preserve the MPD default namespace without duplicating declarations.
	name := func(n xml.Name) xml.Name {
		if n.Space != "" {
			return xml.Name{Local: n.Space + ":" + n.Local}
		}
		return n
	}
	for {
		t, err := d.RawToken()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		switch x := t.(type) {
		case xml.Directive:
			return nil, errors.New("unsupported XML directive")
		case xml.ProcInst:
			if x.Target != "xml" {
				return nil, errors.New("unsupported XML instruction")
			}
			continue
		case xml.StartElement:
			if depth == 0 {
				if root || x.Name.Local != "MPD" {
					return nil, errors.New("invalid MPD root")
				}
				root = true
			}
			depth++
			if depth > 32 {
				return nil, errors.New("MPD nesting")
			}
			switch x.Name.Local {
			case "SegmentTemplate", "SegmentList", "Location", "PatchLocation", "UTCTiming", "ContentProtection", "EventStream":
				return nil, errors.New("unsupported MPD feature")
			}
			for i, at := range x.Attr {
				n := strings.ToLower(at.Name.Local)
				if (n == "type" && at.Value == "dynamic") || n == "href" || n == "sourceurl" || n == "media" || n == "initialization" || n == "index" || n == "url" || n == "base" {
					return nil, errors.New("unsupported MPD URL attribute")
				}
				x.Attr[i].Name = name(at.Name)
			}
			original := x.Name
			x.Name = name(x.Name)
			if err = e.EncodeToken(x); err != nil {
				return nil, err
			}
			if original.Local == "BaseURL" {
				var buf strings.Builder
				for {
					z, err := d.RawToken()
					if err != nil {
						return nil, err
					}
					switch y := z.(type) {
					case xml.CharData:
						buf.Write(y)
					case xml.EndElement:
						if y.Name != original {
							return nil, errors.New("invalid BaseURL")
						}
						goto done
					default:
						return nil, errors.New("invalid BaseURL")
					}
				}
			done:
				u, err := a.rewriteMedia(strings.TrimSpace(buf.String()), base, subject)
				if err != nil {
					return nil, err
				}
				if err = e.EncodeToken(xml.CharData(u)); err != nil {
					return nil, err
				}
				if err = e.EncodeToken(x.End()); err != nil {
					return nil, err
				}
				depth--
				count++
			}
		case xml.EndElement:
			depth--
			x.Name = name(x.Name)
			if depth < 0 {
				return nil, errors.New("invalid MPD")
			}
			if err = e.EncodeToken(x); err != nil {
				return nil, err
			}
		case xml.CharData:
			if err = e.EncodeToken(x); err != nil {
				return nil, err
			}
		}
	}
	if !root || depth != 0 || count == 0 {
		return nil, errors.New("empty or invalid MPD")
	}
	if err := e.Flush(); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}
func (a *Adapter) serveMedia(w http.ResponseWriter, r *http.Request) {
	if strings.Contains(r.URL.EscapedPath(), "%") {
		fail(w, 400, "invalid media path")
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		fail(w, 405, "method not allowed")
		return
	}
	q, queryErr := url.ParseQuery(r.URL.RawQuery)
	if queryErr != nil || len(r.URL.RawQuery) > 17000 || len(q["df"]) != 1 || r.URL.RawPath != "" {
		fail(w, 400, "invalid media request")
		return
	}
	for k, v := range q {
		if k != "df" && (k != "local" || len(v) != 1 || v[0] != "true") {
			fail(w, 400, "invalid media request")
			return
		}
	}
	u, subject, e := a.openMedia(q.Get("df"))
	if e != nil {
		fail(w, 401, "invalid or expired media grant")
		return
	}
	if a.auth != nil {
		if status := a.authorizeGrant(r, subject); status != 0 {
			authFailure(w, status)
			return
		}
	}
	a.serveMediaResponse(w, r, u, nil)
}

// Web playback shares the streaming budget and range handling, but uses its own
// grant and session checks. A non-nil recheck also restricts the response MIME.
func (a *Adapter) serveMediaResponse(w http.ResponseWriter, r *http.Request, u *url.URL, recheck func() bool) {
	ranges := r.Header.Values("Range")
	if len(ranges) > 1 || (len(ranges) == 1 && !rangePattern.MatchString(ranges[0])) {
		fail(w, 400, "unsupported byte range")
		return
	}
	select {
	case a.mediaSlots <- struct{}{}:
		defer func() { <-a.mediaSlots }()
	default:
		fail(w, 503, "media upstream busy")
		return
	}
	if u.Path == "/api/manifest/dash/id/videoplayback" {
		u.Path = "/videoplayback"
	}
	req, e := http.NewRequestWithContext(r.Context(), r.Method, a.upstream(u), nil)
	if e != nil {
		fail(w, 502, "upstream unavailable")
		return
	}
	req.Header.Set("Accept-Encoding", "identity")
	if len(ranges) == 1 {
		req.Header.Set("Range", ranges[0])
	}
	res, e := a.mediaClient.Do(req)
	if e != nil {
		fail(w, 502, "media upstream unavailable")
		return
	}
	defer res.Body.Close()
	if recheck != nil && !recheck() {
		return
	}
	if res.StatusCode == 416 {
		if cr := res.Header.Get("Content-Range"); strings.HasPrefix(cr, "bytes */") {
			if _, e := strconv.ParseUint(strings.TrimPrefix(cr, "bytes */"), 10, 64); e == nil {
				w.Header().Set("Content-Range", cr)
			}
		}
		fail(w, 416, "range not satisfiable")
		return
	}
	if res.StatusCode != 200 && res.StatusCode != 206 {
		fail(w, 502, "media upstream rejected request")
		return
	}
	typ, _, e := mime.ParseMediaType(res.Header.Get("Content-Type"))
	if e != nil || !(strings.HasPrefix(typ, "audio/") || strings.HasPrefix(typ, "video/") || typ == "application/octet-stream") || (res.Header.Get("Content-Encoding") != "" && res.Header.Get("Content-Encoding") != "identity") {
		fail(w, 502, "unexpected media content")
		return
	}
	if recheck != nil && typ != "video/mp4" && typ != "audio/mp4" && typ != "application/octet-stream" {
		fail(w, 502, "unexpected web video content")
		return
	}
	if res.StatusCode == 206 && !contentRangePattern.MatchString(res.Header.Get("Content-Range")) {
		fail(w, 502, "invalid upstream range")
		return
	}
	w.Header().Set("Content-Type", typ)
	for _, k := range []string{"Content-Range", "Accept-Ranges", "Content-Length"} {
		if x := res.Header.Get(k); x != "" {
			w.Header().Set(k, x)
		}
	}
	w.WriteHeader(res.StatusCode)
	if r.Method == http.MethodGet {
		_, _ = io.Copy(w, res.Body)
	}
}
