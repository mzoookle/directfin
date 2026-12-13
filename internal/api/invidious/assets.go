package invidious

import (
	"errors"
	"net/url"
	"regexp"
	"strings"
)

var assetPath = regexp.MustCompile(`^/(api/v1/(captions|transcripts|storyboards)|companion/api/v1/captions)/[A-Za-z0-9_-]{11}$`)
var storyboardFragment = regexp.MustCompile(`^xywh=[0-9]{1,6},[0-9]{1,6},[0-9]{1,6},[0-9]{1,6}$`)
var storyboardTime = regexp.MustCompile(`^([0-9]{2,}:)?[0-9]{2}:[0-9]{2}\.[0-9]{3}[ \t]+-->[ \t]+([0-9]{2,}:)?[0-9]{2}:[0-9]{2}\.[0-9]{3}$`)
var storyboardCueID = regexp.MustCompile(`^[0-9]{1,12}$`)

// Only advertise caption/storyboard descriptors for the same video and fixed
// upstream. Keep metadata fields intact; the client supplies its normal key.
func (a *Adapter) cleanAssetPayload(payload any, base *url.URL) {
	v, ok := payload.(map[string]any)
	if !ok {
		return
	}
	id := base.Path[strings.LastIndex(base.Path, "/")+1:]
	for _, k := range []string{"captions", "storyboards", "transcripts"} {
		rows, ok := v[k].([]any)
		if !ok {
			delete(v, k)
			continue
		}
		out := make([]any, 0, len(rows))
		for _, row := range rows {
			m, ok := row.(map[string]any)
			if !ok {
				continue
			}
			raw, ok := m["url"].(string)
			if !ok || raw == "" {
				continue
			}
			u, err := a.approved(raw, base)
			if err != nil || (u.Path != "/api/v1/"+k+"/"+id && !(k == "captions" && u.Path == "/companion/api/v1/captions/"+id)) || len(u.RawQuery) > 4096 {
				continue
			}
			m["url"] = u.RequestURI()
			out = append(out, m)
		}
		v[k] = out
	}
}

// Storyboard VTT cue payloads contain image URLs, unlike subtitle text.
// Restrict to known sprite paths on the configured upstream or its alias,
// preserve the sprite crop fragment, and never emit external references.
func (a *Adapter) rewriteStoryboard(body []byte, base *url.URL) ([]byte, error) {
	lines := strings.Split(strings.ReplaceAll(string(body), "\r\n", "\n"), "\n")
	if len(lines) == 0 || strings.TrimPrefix(lines[0], "\ufeff") != "WEBVTT" {
		return nil, errors.New("invalid storyboard VTT")
	}
	lines[0] = "WEBVTT"
	waiting := false
	for i := 1; i < len(lines); i++ {
		line := strings.TrimSpace(lines[i])
		if waiting {
			u, err := url.Parse(line)
			if err != nil || u == nil || !storyboardFragment.MatchString(u.Fragment) || strings.Contains(u.RawFragment, "%") {
				return nil, errors.New("invalid sprite reference")
			}
			fragment := u.Fragment
			u.Fragment = ""
			u.RawFragment = ""
			approved, err := a.approved(u.String(), base)
			if err != nil || !strings.HasPrefix(approved.Path, "/sb/") || !imagePath.MatchString(approved.Path) || len(approved.RawQuery) > 4096 || strings.Split(approved.Path, "/")[3] != base.Path[strings.LastIndex(base.Path, "/")+1:] {
				return nil, errors.New("unapproved sprite reference")
			}
			// Preserve the crop, and use the configured client origin when available.
			path := approved.RequestURI() + "#" + fragment
			if a.public != nil {
				path = a.public.String() + path
			}
			lines[i] = path
			waiting = false
			continue
		}
		if storyboardTime.MatchString(line) {
			waiting = true
			continue
		}
		if line != "" && !storyboardCueID.MatchString(line) {
			return nil, errors.New("unsupported storyboard cue")
		}
	}
	if waiting {
		return nil, errors.New("missing sprite reference")
	}
	return []byte(strings.Join(lines, "\n")), nil
}

// Resolve only links for the YouTube catalog, not arbitrary client URLs.
func validResolveQuery(raw string) bool {
	q, err := url.ParseQuery(raw)
	if err != nil || len(q) != 1 || len(q["url"]) != 1 {
		return false
	}
	u, err := url.Parse(q.Get("url"))
	if err != nil || u.User != nil || u.Opaque != "" || u.Port() != "" || (u.Scheme != "https" && u.Scheme != "http") || strings.Contains(q.Get("url"), "\\") {
		return false
	}
	switch strings.ToLower(u.Host) {
	case "youtube.com", "www.youtube.com", "m.youtube.com", "music.youtube.com", "youtu.be":
		return true
	}
	return false
}
