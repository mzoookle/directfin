package sponsorblock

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

const Env = "DIRECTFIN_YOUTUBE_SPONSORBLOCK_URL"
const MaxBody = 2 << 20

var videoID = regexp.MustCompile(`^[A-Za-z0-9_-]{11}$`)
var localID = regexp.MustCompile(`^df[A-Za-z0-9_-]{8}B$`)
var sponsorCategories = []string{"sponsor", "selfpromo", "interaction", "intro", "outro", "preview", "music_offtopic", "filler", "hook"}

type Segment struct {
	Start    float64 `json:"start"`
	End      float64 `json:"end"`
	Category string  `json:"category"`
	Duration float64 `json:"duration,omitempty"`
}

type Client struct {
	base   *url.URL
	client *http.Client
	slots  chan struct{}
}

// Only the operator can configure the destination. HTTP is supported for
// trusted private networks; never follow redirects or use environment proxies.
func New(raw string) (*Client, error) {
	if raw == "" {
		return nil, nil
	}
	u, err := url.Parse(raw)
	if err != nil || u == nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.RawPath != "" || u.Opaque != "" || strings.ContainsAny(raw, "\\\r\n\t") {
		return nil, errors.New("invalid " + Env)
	}
	prefix := strings.TrimSuffix(u.Path, "/")
	if prefix != "" && (path.Clean(prefix) != prefix || strings.Contains(prefix, "%")) {
		return nil, errors.New("invalid " + Env + " path")
	}
	u.Path = prefix
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.Proxy = nil
	tr.MaxConnsPerHost = 4
	tr.MaxIdleConnsPerHost = 4
	tr.ResponseHeaderTimeout = 4 * time.Second
	return &Client{base: u, client: &http.Client{Transport: tr, Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}, slots: make(chan struct{}, 4)}, nil
}

func sponsorCategoryAllowed(category string) bool {
	for _, c := range sponsorCategories {
		if c == category {
			return true
		}
	}
	return false
}

func ValidVideoID(id string) bool { return videoID.MatchString(id) && !localID.MatchString(id) }

func (s *Client) Segments(ctx context.Context, id string) ([]Segment, int) {
	if !ValidVideoID(id) {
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
	out := []Segment{}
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
	body, err := io.ReadAll(io.LimitReader(res.Body, MaxBody+1))
	if err != nil || len(body) > MaxBody {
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
	seen := map[Segment]bool{}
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
			seg := Segment{a, b, v.Category, d}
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
