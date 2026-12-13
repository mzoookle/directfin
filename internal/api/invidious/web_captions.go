package invidious

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// WebCaption is a display-only projection. Upstream URL and Companion check
// values never leave the server.
type WebCaption struct {
	Label        string `json:"label"`
	LanguageCode string `json:"languageCode"`
}

func webCaptionLabel(label string) bool {
	return utf8.ValidString(label) && len(label) <= 512 && strings.TrimSpace(label) != "" && strings.IndexFunc(label, unicode.IsControl) < 0
}

func (a *Adapter) WebCaptions(ctx context.Context, id string) ([]WebCaption, int) {
	if !webVideoID(id) {
		return nil, 400
	}
	body, _, status := a.webFetch(ctx, "/api/v1/captions/"+id, "", false)
	if status != 200 {
		return nil, status
	}
	var response struct {
		Captions []WebCaption `json:"captions"`
	}
	if json.Unmarshal(body, &response) != nil || response.Captions == nil {
		return nil, 502
	}
	rows := make([]WebCaption, 0, min(64, len(response.Captions)))
	seen := map[string]bool{}
	for _, row := range response.Captions {
		if !webCaptionLabel(row.Label) || len(row.LanguageCode) > 64 || !languageCodePattern.MatchString(row.LanguageCode) || seen[row.Label] {
			continue
		}
		seen[row.Label] = true
		rows = append(rows, row)
		if len(rows) == 64 {
			break
		}
	}
	return rows, 200
}

// WebCaptionVTT uses only the configured origin and exact label. Reuse the
// canonical caption/Companion recovery, under one existing metadata slot.
func (a *Adapter) WebCaptionVTT(ctx context.Context, id, label string) ([]byte, int) {
	if !webVideoID(id) || !webCaptionLabel(label) {
		return nil, 400
	}
	if a.auth == nil || a.origin == nil {
		return nil, 503
	}
	select {
	case a.slots <- struct{}{}:
		defer func() { <-a.slots }()
	default:
		return nil, 503
	}
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	target := *a.origin
	target.Path = "/api/v1/captions/" + id
	target.RawQuery = url.Values{"label": {label}}.Encode()
	body := a.readCaptionAsset(ctx, &target, "text/vtt", "text/vtt")
	if emptyCaptionVTT(body, label) {
		body = a.companionCaptions(ctx, &target, label)
	}
	result := webPlainVTT(body, label)
	if result == nil {
		return nil, 502
	}
	return result, 200
}

var webCueTag = regexp.MustCompile(`<[^>]*>`)
var webCueEscape = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;")

func webCueTime(ms int64) string {
	return fmt.Sprintf("%02d:%02d:%02d.%03d", ms/3600000, ms/60000%60, ms/1000%60, ms%1000)
}

// Re-emit bounded plain-text cues only. Drop STYLE, REGION, cue positioning,
// markup and other upstream directives; never serve arbitrary HTML or CSS.
func webPlainVTT(body []byte, label string) []byte {
	raw := transcriptFromVTT(body, label)
	if raw == nil {
		return nil
	}
	var parsed struct {
		Transcript struct {
			Body []transcriptCue `json:"body"`
		} `json:"transcript"`
	}
	if json.Unmarshal(raw, &parsed) != nil {
		return nil
	}
	var out strings.Builder
	out.WriteString("WEBVTT\n\n")
	count := 0
	for _, cue := range parsed.Transcript.Body {
		text := html.UnescapeString(webCueTag.ReplaceAllString(cue.Line, ""))
		text = strings.Join(strings.Fields(text), " ")
		if text == "" || strings.ContainsRune(text, 0) {
			continue
		}
		fmt.Fprintf(&out, "%s --> %s\n%s\n\n", webCueTime(cue.Start), webCueTime(cue.End), webCueEscape.Replace(text))
		if out.Len() > maxBody {
			return nil
		}
		count++
	}
	if count == 0 {
		return nil
	}
	return []byte(out.String())
}
