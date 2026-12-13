package invidious

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"mime"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

// Construct a static, MP4-only SegmentBase MPD from the validated metadata.
// Do not relay upstream XML, URLs, or arbitrary resource references.
type webAdaptiveFormat struct {
	URL, Type, Init, Index, Size string
	Itag, Bitrate                json.RawMessage
}
type webMPD struct {
	XMLName   xml.Name  `xml:"MPD"`
	XMLNS     string    `xml:"xmlns,attr"`
	Type      string    `xml:"type,attr"`
	Profiles  string    `xml:"profiles,attr"`
	Duration  string    `xml:"mediaPresentationDuration,attr"`
	MinBuffer string    `xml:"minBufferTime,attr"`
	Period    webPeriod `xml:"Period"`
}
type webPeriod struct {
	Sets []webAdaptation `xml:"AdaptationSet"`
}
type webAdaptation struct {
	ID      string              `xml:"id,attr"`
	MIME    string              `xml:"mimeType,attr"`
	Content string              `xml:"contentType,attr"`
	Reps    []webRepresentation `xml:"Representation"`
}
type webRepresentation struct {
	ID        string         `xml:"id,attr"`
	Codecs    string         `xml:"codecs,attr"`
	Bandwidth int            `xml:"bandwidth,attr"`
	Width     int            `xml:"width,attr,omitempty"`
	Height    int            `xml:"height,attr,omitempty"`
	Base      string         `xml:"BaseURL"`
	Segment   webSegmentBase `xml:"SegmentBase"`
}
type webSegmentBase struct {
	Index string            `xml:"indexRange,attr"`
	Init  webInitialization `xml:"Initialization"`
}
type webInitialization struct {
	Range string `xml:"range,attr"`
}

var webCodec = regexp.MustCompile(`^[A-Za-z0-9.]{1,80}$`)
var webByteRange = regexp.MustCompile(`^[0-9]{1,15}-[0-9]{1,15}$`)

func webInt(raw json.RawMessage) int {
	n, err := strconv.Atoi(strings.Trim(string(raw), `"`))
	if err != nil {
		return 0
	}
	return n
}
func webRange(s string) bool {
	if !webByteRange.MatchString(s) {
		return false
	}
	a, b, _ := strings.Cut(s, "-")
	start, _ := strconv.ParseInt(a, 10, 64)
	end, _ := strconv.ParseInt(b, 10, 64)
	return end >= start && end-start < 16*1024*1024
}
func (a *Adapter) buildWebDASH(rows []webAdaptiveFormat, duration int, base *url.URL, userID string) []byte {
	if duration <= 0 || duration > 7*24*3600 || len(rows) > 256 {
		return nil
	}
	// Group by codec family, and preserve exact profile/level per representation.
	sets := []webAdaptation{}
	groups := map[string]int{}
	seen := map[int]bool{}
	video, audio := false, false
	for _, f := range rows {
		id, rate := webInt(f.Itag), webInt(f.Bitrate)
		if id <= 0 || id > 100000 || seen[id] || rate <= 0 || rate > 200000000 || !webRange(f.Init) || !webRange(f.Index) {
			continue
		}
		typ, params, err := mime.ParseMediaType(f.Type)
		codec := params["codecs"]
		if err != nil || !webCodec.MatchString(codec) {
			continue
		}
		kind := ""
		width, height := 0, 0
		switch {
		case typ == "video/mp4" && (strings.HasPrefix(codec, "avc1.") || strings.HasPrefix(codec, "av01.")):
			kind = "video"
			w, h, ok := strings.Cut(f.Size, "x")
			if !ok {
				continue
			}
			width, _ = strconv.Atoi(w)
			height, _ = strconv.Atoi(h)
			if width <= 0 || width > 8192 || height <= 0 || height > 4320 {
				continue
			}
		case typ == "audio/mp4" && codec == "mp4a.40.2":
			kind = "audio"
		default:
			continue
		}
		u, err := a.approved(f.URL, base)
		if err != nil || !mediaPath(u.Path) || u.RawQuery == "" {
			continue
		}
		token, err := a.sealWebMedia(u, userID)
		if err != nil {
			return nil
		}
		family, _, _ := strings.Cut(codec, ".")
		key := typ + ":" + family
		i, ok := groups[key]
		if !ok {
			i = len(sets)
			groups[key] = i
			sets = append(sets, webAdaptation{ID: strconv.Itoa(i + 1), MIME: typ, Content: kind})
		}
		sets[i].Reps = append(sets[i].Reps, webRepresentation{ID: strconv.Itoa(id), Codecs: codec, Bandwidth: rate, Width: width, Height: height, Base: "/browse/youtube/stream?df=" + token, Segment: webSegmentBase{Index: f.Index, Init: webInitialization{Range: f.Init}}})
		seen[id] = true
		if kind == "video" {
			video = true
		} else {
			audio = true
		}
	}
	if !video || !audio {
		return nil
	}
	out, err := xml.Marshal(webMPD{XMLNS: "urn:mpeg:dash:schema:mpd:2011", Type: "static", Profiles: "urn:mpeg:dash:profile:isoff-on-demand:2011", Duration: fmt.Sprintf("PT%dS", duration), MinBuffer: "PT2S", Period: webPeriod{Sets: sets}})
	if err != nil || len(out) > maxBody {
		return nil
	}
	return out
}

// WebDASH revalidates video eligibility and emits only same-origin Web grants.
// The HTTP caller must check the current Web session before and after this call.
func (a *Adapter) WebDASH(ctx context.Context, id, userID string) ([]byte, int) {
	_, manifest, status := a.webPlayback(ctx, id, userID)
	if status != 200 {
		return nil, status
	}
	if len(manifest) == 0 {
		return nil, 422
	}
	return manifest, 200
}
