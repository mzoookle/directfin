package invidious

import (
	"context"
	"encoding/json"
	"io"
	"mime"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// WebVideo is a deliberately small, remote-only projection of search metadata.
// No upstream URLs, playback grants or credentials are returned to the browser.
type WebVideo struct {
	ID, Title, Author string
}

func webVideoID(id string) bool {
	return historyID.MatchString(id) && !localTrackPattern.MatchString(id)
}

// WebSearch is an internal capability for the session-authenticated Web router.
// The caller MUST validate the current Web session and Invidious permission.
// It is not registered on the external Invidious listener.
func (a *Adapter) WebSearch(ctx context.Context, term string, page int) ([]WebVideo, int) {
	term = strings.TrimSpace(term)
	if term == "" || len(term) > 200 || !utf8.ValidString(term) || strings.IndexFunc(term, unicode.IsControl) >= 0 || page < 1 || page > 100 {
		return nil, 400
	}
	q := url.Values{"q": {term}, "type": {"video"}, "page": {strconv.Itoa(page)}}
	body, _, status := a.webFetch(ctx, "/api/v1/search", q.Encode(), false)
	if status != 200 {
		return nil, status
	}
	var rows []json.RawMessage
	if json.Unmarshal(body, &rows) != nil || rows == nil {
		return nil, 502
	}
	out := make([]WebVideo, 0, min(len(rows), 50))
	seen := map[string]bool{}
	for _, raw := range rows {
		var v struct {
			Type     string `json:"type"`
			ID       string `json:"videoId"`
			Title    string `json:"title"`
			Author   string `json:"author"`
			Listed   *bool  `json:"isListed"`
			Private  bool   `json:"isPrivate"`
			Unlisted bool   `json:"isUnlisted"`
		}
		if json.Unmarshal(raw, &v) != nil || v.Type != "video" || !webVideoID(v.ID) || seen[v.ID] || (v.Listed != nil && !*v.Listed) || v.Private || v.Unlisted || strings.TrimSpace(v.Title) == "" || len(v.Title) > 1024 || len(v.Author) > 512 {
			continue
		}
		seen[v.ID] = true
		out = append(out, WebVideo{v.ID, v.Title, v.Author})
		if len(out) == 50 {
			break
		}
	}
	return out, 200
}

// WebThumbnail never accepts an upstream URL or arbitrary path from a client.
func (a *Adapter) WebThumbnail(ctx context.Context, id string) ([]byte, string, int) {
	if !webVideoID(id) {
		return nil, "", 404
	}
	return a.webFetch(ctx, "/vi/"+id+"/mqdefault.jpg", "", true)
}

// Share the existing fixed upstream transport, timeout and admission budget.
func (a *Adapter) webFetch(ctx context.Context, path, query string, image bool) ([]byte, string, int) {
	if a.auth == nil {
		return nil, "", 503
	}
	select {
	case a.slots <- struct{}{}:
		defer func() { <-a.slots }()
	default:
		return nil, "", 503
	}
	target := *a.origin
	target.Path, target.RawPath, target.RawQuery = path, "", query
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target.String(), nil)
	if err != nil {
		return nil, "", 502
	}
	if image {
		req.Header.Set("Accept", "image/*")
	} else {
		req.Header.Set("Accept", "application/json")
	}
	res, err := a.client.Do(req)
	if err != nil {
		return nil, "", 502
	}
	defer res.Body.Close()
	switch res.StatusCode {
	case 200:
	case 404, 429:
		return nil, "", res.StatusCode
	default:
		return nil, "", 502
	}
	typ, _, err := mime.ParseMediaType(res.Header.Get("Content-Type"))
	if err != nil || (!image && typ != "application/json") || (image && typ != "image/jpeg" && typ != "image/png" && typ != "image/webp") {
		return nil, "", 502
	}
	body, err := io.ReadAll(io.LimitReader(res.Body, maxBody+1))
	if err != nil || len(body) > maxBody || len(body) == 0 {
		return nil, "", 502
	}
	if image && http.DetectContentType(body) != typ {
		return nil, "", 502
	}
	return body, typ, 200
}
