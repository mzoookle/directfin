package web

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"math"
	"mime"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"sort"
	"strings"
	"time"
)

const sponsorBlockEnv = "DIRECTFIN_YOUTUBE_SPONSORBLOCK_URL"
const sponsorBlockMaxBody = 2 << 20

var sponsorVideoID = regexp.MustCompile(`^[A-Za-z0-9_-]{11}$`)
var sponsorLocalID = regexp.MustCompile(`^df[A-Za-z0-9_-]{8}B$`)
var sponsorCategories = []string{"sponsor", "selfpromo", "interaction", "intro", "outro", "preview", "music_offtopic", "filler", "hook"}

type sponsorSegment struct {
	Start    float64 `json:"start"`
	End      float64 `json:"end"`
	Category string  `json:"category"`
	Duration float64 `json:"duration,omitempty"`
}

type sponsorBlockClient struct {
	base   *url.URL
	client *http.Client
	slots  chan struct{}
}

// Only the operator can configure the destination. HTTP is supported for
// trusted private networks; never follow redirects or use environment proxies.
func newSponsorBlock(raw string) (*sponsorBlockClient, error) {
	if raw == "" {
		return nil, nil
	}
	u, err := url.Parse(raw)
	if err != nil || u == nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.RawPath != "" || u.Opaque != "" || strings.ContainsAny(raw, "\\\r\n\t") {
		return nil, errors.New("invalid " + sponsorBlockEnv)
	}
	prefix := strings.TrimSuffix(u.Path, "/")
	if prefix != "" && (path.Clean(prefix) != prefix || strings.Contains(prefix, "%")) {
		return nil, errors.New("invalid " + sponsorBlockEnv + " path")
	}
	u.Path = prefix
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.Proxy = nil
	tr.MaxConnsPerHost = 4
	tr.MaxIdleConnsPerHost = 4
	tr.ResponseHeaderTimeout = 4 * time.Second
	return &sponsorBlockClient{base: u, client: &http.Client{Transport: tr, Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}, slots: make(chan struct{}, 4)}, nil
}

func sponsorCategoryAllowed(category string) bool {
	for _, c := range sponsorCategories {
		if c == category {
			return true
		}
	}
	return false
}

func (s *sponsorBlockClient) segments(ctx context.Context, id string) ([]sponsorSegment, int) {
	if !sponsorVideoID.MatchString(id) || sponsorLocalID.MatchString(id) {
		return nil, 400
	}
	select {
	case s.slots <- struct{}{}:
		defer func() { <-s.slots }()
	default:
		return nil, 503
	}
	hash := sha256.Sum256([]byte(id))
	prefix := hex.EncodeToString(hash[:2])
	target := *s.base
	target.Path += "/api/skipSegments/" + prefix
	categories, _ := json.Marshal(sponsorCategories)
	target.RawQuery = url.Values{"categories": {string(categories)}, "actionTypes": {`["skip"]`}, "service": {"YouTube"}}.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target.String(), nil)
	if err != nil {
		return nil, 502
	}
	req.Header.Set("Accept", "application/json")
	res, err := s.client.Do(req)
	if err != nil {
		return nil, 502
	}
	defer res.Body.Close()
	out := []sponsorSegment{}
	if res.StatusCode == 404 {
		return out, 200
	}
	if res.StatusCode == 429 {
		return nil, 429
	}
	if res.StatusCode != 200 {
		return nil, 502
	}
	mt, _, err := mime.ParseMediaType(res.Header.Get("Content-Type"))
	if err != nil || mt != "application/json" {
		return nil, 502
	}
	body, err := io.ReadAll(io.LimitReader(res.Body, sponsorBlockMaxBody+1))
	if err != nil || len(body) > sponsorBlockMaxBody {
		return nil, 502
	}
	var rows []struct {
		VideoID  string `json:"videoID"`
		Segments []struct {
			Segment       []float64 `json:"segment"`
			Category      string    `json:"category"`
			ActionType    string    `json:"actionType"`
			VideoDuration float64   `json:"videoDuration"`
		} `json:"segments"`
	}
	if json.Unmarshal(body, &rows) != nil || rows == nil {
		return nil, 502
	}
	seen := map[sponsorSegment]bool{}
	for _, row := range rows {
		if row.VideoID != id {
			continue
		}
		for _, v := range row.Segments {
			if len(v.Segment) != 2 || v.ActionType != "skip" || !sponsorCategoryAllowed(v.Category) {
				continue
			}
			a, b, d := v.Segment[0], v.Segment[1], v.VideoDuration
			if math.IsNaN(a) || math.IsNaN(b) || math.IsNaN(d) || math.IsInf(a, 0) || math.IsInf(b, 0) || math.IsInf(d, 0) || a < 0 || b <= a || b > 7*86400 || d < 0 || d > 7*86400 || (d > 0 && b > d+2) {
				continue
			}
			seg := sponsorSegment{a, b, v.Category, d}
			if seen[seg] {
				continue
			}
			seen[seg] = true
			out = append(out, seg)
			if len(out) > 512 {
				return nil, 502
			}
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Start != out[j].Start {
			return out[i].Start < out[j].Start
		}
		return out[i].End < out[j].End
	})
	return out, 200
}

func (b *multiuserBrowser) serveYoutubeSponsorBlock(w http.ResponseWriter, r *http.Request, q url.Values) {
	if b.sponsorBlock == nil {
		http.NotFound(w, r)
		return
	}
	if len(q) != 1 || len(q["v"]) != 1 || !sponsorVideoID.MatchString(q.Get("v")) || sponsorLocalID.MatchString(q.Get("v")) {
		http.Error(w, "Invalid video identifier", 400)
		return
	}
	rows, status := b.sponsorBlock.segments(r.Context(), q.Get("v"))
	if !b.youtubeRecheck(w, r) {
		return
	}
	if status != 200 {
		http.Error(w, "SponsorBlock unavailable", status)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'")
	_ = json.NewEncoder(w).Encode(rows)
}
