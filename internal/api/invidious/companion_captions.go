package invidious

import (
	"context"
	"html"
	"io"
	"mime"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

// This is a deliberately limited scanner for Invidious's generated player
// markup, not a general HTML parser. Quoted attributes are consumed as a unit;
// comments and raw-text elements cannot supply track candidates. All extracted
// URLs are independently validated before any request is made.
var playerTag = regexp.MustCompile(`(?is)<!--[\s\S]*?-->|<![^>]*>|<(/?)([a-z][a-z0-9:-]*)([\s](?:"[^"]*"|'[^']*'|[^<>"'])*)?[\s]*/?>`)
var playerAttr = regexp.MustCompile(`(?is)^\s+([^\s=<>/"']+)(?:\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s<>"'=]+)))?`)

func playerAttributes(raw string) (map[string]string, bool) {
	attrs := make(map[string]string)
	for strings.TrimSpace(raw) != "" && strings.TrimSpace(raw) != "/" {
		m := playerAttr.FindStringSubmatch(raw)
		if m == nil {
			return nil, false
		}
		name := strings.ToLower(m[1])
		if _, exists := attrs[name]; exists {
			return nil, false
		}
		attrs[name] = html.UnescapeString(m[2] + m[3] + m[4])
		raw = raw[len(m[0]):]
	}
	return attrs, true
}

func emptyCaptionVTT(body []byte, label string) bool {
	if body == nil || !utf8.Valid(body) || len(body) > maxBody {
		return false
	}
	s := strings.TrimPrefix(strings.ReplaceAll(string(body), "\r", ""), "\ufeff")
	if strings.TrimSpace(s) == "" {
		return true
	}
	first, _, _ := strings.Cut(s, "\n")
	return (first == "WEBVTT" || strings.HasPrefix(first, "WEBVTT ") || strings.HasPrefix(first, "WEBVTT\t")) && transcriptFromVTT(body, label) == nil
}

// Match only a label-selected canonical caption request; listings and other
// query shapes must not acquire signed Companion tracks.
func captionLabel(target *url.URL) (string, bool) {
	if !strings.HasPrefix(target.Path, "/api/v1/captions/") {
		return "", false
	}
	u := *target
	u.Path = strings.Replace(u.Path, "/captions/", "/transcripts/", 1)
	return transcriptLabel(&u)
}

// Preserve the signed query's original encoding. Invidious's HTML template
// sometimes writes literal spaces or UTF-8 in labels instead of percent escapes.
func encodeCaptionReference(s string) string {
	const digits = "0123456789ABCDEF"
	var out strings.Builder
	for i := 0; i < len(s); i++ {
		b := s[i]
		if b <= ' ' || b >= 127 {
			out.WriteByte('%')
			out.WriteByte(digits[b>>4])
			out.WriteByte(digits[b&15])
		} else {
			out.WriteByte(b)
		}
	}
	return out.String()
}

func (a *Adapter) companionCaptionTarget(body []byte, watch *url.URL, id, label string) *url.URL {
	if !utf8.Valid(body) || len(body) > maxBody {
		return nil
	}
	page := string(body)
	// ASCII case-folding preserves byte offsets even in non-ASCII page text.
	lowerBytes := []byte(page)
	for i, b := range lowerBytes {
		if b >= 'A' && b <= 'Z' {
			lowerBytes[i] = b + ('a' - 'A')
		}
	}
	lower := string(lowerBytes)
	var chosen *url.URL
	inPlayer := false
	playerCount := 0
	for pos := 0; pos < len(page); {
		idx := playerTag.FindStringSubmatchIndex(page[pos:])
		if idx == nil {
			break
		}
		start := pos
		pos += idx[1]
		if idx[4] < 0 { // comment or declaration
			continue
		}
		name := strings.ToLower(page[start+idx[4] : start+idx[5]])
		closing := idx[2] >= 0 && idx[3] > idx[2]
		// Skip script/style and other raw-text or inert elements in the page.
		if !closing && (name == "script" || name == "style" || name == "textarea" || name == "title" || name == "template" || name == "noscript" || name == "iframe" || name == "xmp") {
			end := strings.Index(lower[pos:], "</"+name+">")
			if end < 0 {
				return nil
			}
			pos += end + len(name) + 3
			continue
		}
		if name != "video" && name != "track" {
			continue
		}
		if closing {
			if name == "video" {
				inPlayer = false
			}
			continue
		}
		raw := ""
		if idx[6] >= 0 {
			raw = page[start+idx[6] : start+idx[7]]
		}
		attrs, ok := playerAttributes(raw)
		if !ok {
			return nil
		}
		if name == "video" {
			inPlayer = attrs["id"] == "player"
			if inPlayer {
				playerCount++
				if playerCount > 1 {
					return nil
				}
			}
			continue
		}
		if !inPlayer || attrs["label"] != label || (attrs["kind"] != "captions" && attrs["kind"] != "subtitles") {
			continue
		}
		src := attrs["src"]
		if src == "" || len(src) > 8192 || strings.ContainsAny(src, "\r\n\t\x00\\") {
			continue
		}
		u, err := url.Parse(encodeCaptionReference(src))
		if err != nil || u.Path != "/companion/api/v1/captions/"+id {
			continue
		}
		u, err = a.approved(u.String(), watch)
		if err != nil || len(u.RawQuery) > 4096 {
			continue
		}
		q, err := url.ParseQuery(u.RawQuery)
		if err != nil || len(q) != 2 || len(q["label"]) != 1 || q.Get("label") != label || len(q["check"]) != 1 || q.Get("check") == "" {
			continue
		}
		if chosen != nil && chosen.RequestURI() != u.RequestURI() {
			return nil
		}
		chosen = u
	}
	return chosen
}

func (a *Adapter) readCaptionAsset(ctx context.Context, target *url.URL, accept, expected string) []byte {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, a.upstream(target), nil)
	if err != nil {
		return nil
	}
	req.Header.Set("Accept", accept)
	res, err := a.client.Do(req)
	if err != nil {
		return nil
	}
	defer res.Body.Close()
	typ, _, err := mime.ParseMediaType(res.Header.Get("Content-Type"))
	if res.StatusCode != 200 || res.Header.Get("Retry-After") != "" || err != nil || typ != expected {
		return nil
	}
	body, err := io.ReadAll(io.LimitReader(res.Body, maxBody+1))
	if err != nil || len(body) > maxBody {
		return nil
	}
	return body
}

// Called only for an empty, successful WebVTT response. No /watch route is
// exposed to clients, and the upstream's signed check is never returned.
func (a *Adapter) companionCaptions(ctx context.Context, target *url.URL, label string) []byte {
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	id := target.Path[strings.LastIndex(target.Path, "/")+1:]
	if !videoPath.MatchString("/api/v1/videos/" + id) {
		return nil
	}
	watch := *a.origin
	watch.Path = "/watch"
	watch.RawQuery = url.Values{"v": {id}}.Encode()
	body := a.readCaptionAsset(ctx, &watch, "text/html", "text/html")
	if body == nil {
		return nil
	}
	track := a.companionCaptionTarget(body, &watch, id, label)
	if track == nil {
		return nil
	}
	vtt := a.readCaptionAsset(ctx, track, "text/vtt", "text/vtt")
	if transcriptFromVTT(vtt, label) == nil {
		return nil
	}
	return vtt
}
