package subsonic

import (
	"context"
	"directfin/internal/library"
	"encoding/binary"
	"io"
	"log/slog"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"
	"unicode/utf8"
)

const lyricLimit = 128 << 10
const lyricTagLimit = 2 << 20

type LyricLine struct {
	Start *int   `json:"start,omitempty"`
	Value string `json:"value"`
}
type Lyrics struct {
	Synced bool        `json:"synced"`
	Lines  []LyricLine `json:"lines"`
	Source string      `json:"source,omitempty"`
}

var lrcTime = regexp.MustCompile(`^\[([0-9]{1,3}):([0-5][0-9])(?:\.([0-9]{1,3}))?\]`)
var lrcTag = regexp.MustCompile(`(?i)^\[([a-z]+):([^\]]*)\]$`)

func parseLyrics(raw string, source string) Lyrics {
	result := Lyrics{Lines: []LyricLine{}, Source: source}
	if len(raw) > lyricLimit || !utf8.ValidString(raw) {
		return result
	}
	raw = strings.TrimPrefix(raw, "\ufeff")
	var plain, timed []LyricLine
	offset := 0
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSuffix(line, "\r")
		if tag := lrcTag.FindStringSubmatch(line); tag != nil {
			if strings.EqualFold(tag[1], "offset") {
				if n, e := strconv.Atoi(strings.TrimSpace(tag[2])); e == nil && n >= -60000 && n <= 60000 {
					offset = n
				}
			}
			continue
		}
		var starts []int
		for {
			match := lrcTime.FindStringSubmatch(line)
			if match == nil {
				break
			}
			min, _ := strconv.Atoi(match[1])
			sec, _ := strconv.Atoi(match[2])
			frac, _ := strconv.Atoi(match[3] + strings.Repeat("0", 3-len(match[3])))
			starts = append(starts, min*60000+sec*1000+frac)
			line = line[len(match[0]):]
		}
		if len(starts) == 0 {
			if strings.TrimSpace(line) != "" {
				plain = append(plain, LyricLine{Value: line})
			}
		} else {
			for _, start := range starts {
				n := start
				timed = append(timed, LyricLine{Start: &n, Value: line})
			}
		}
		if len(timed)+len(plain) > 2000 {
			return result
		}
	}
	if len(timed) > 0 && len(plain) == 0 {
		result.Synced = true
		result.Lines = timed
		for i := range timed {
			*timed[i].Start = max(0, *timed[i].Start+offset)
		}
		sort.SliceStable(timed, func(i, j int) bool { return *timed[i].Start < *timed[j].Start })
	} else if len(timed) > 0 { // Mixed untimed and timed content must not silently lose words.
		result.Lines = []LyricLine{}
		for _, line := range strings.Split(raw, "\n") {
			line = strings.TrimSuffix(line, "\r")
			if lrcTag.MatchString(line) {
				continue
			}
			for {
				m := lrcTime.FindString(line)
				if m == "" {
					break
				}
				line = line[len(m):]
			}
			if strings.TrimSpace(line) != "" {
				result.Lines = append(result.Lines, LyricLine{Value: line})
			}
		}
	} else {
		result.Lines = plain
	}
	return result
}

func lyricFileError(err error) string {
	if os.IsNotExist(err) {
		return "missing"
	}
	if os.IsPermission(err) {
		return "permission_denied"
	}
	return "io_error"
}

func boundedFile(path string, limit int64) ([]byte, string) {
	// Reject symlinks and non-regular files; never open user-supplied paths.
	st, e := os.Lstat(path)
	if e != nil {
		return nil, lyricFileError(e)
	}
	if !st.Mode().IsRegular() {
		return nil, "not_regular"
	}
	if st.Size() > limit {
		return nil, "too_large"
	}
	f, e := os.Open(path)
	if e != nil {
		return nil, lyricFileError(e)
	}
	defer f.Close()
	b, e := io.ReadAll(io.LimitReader(f, limit+1))
	if e != nil {
		return nil, lyricFileError(e)
	}
	if int64(len(b)) > limit {
		return nil, "too_large"
	}
	if len(b) == 0 {
		return nil, "empty"
	}
	return b, "read"
}

func syncSafe(b []byte) int {
	if len(b) != 4 {
		return -1
	}
	n := 0
	for _, v := range b {
		if v&128 != 0 {
			return -1
		}
		n = n<<7 | int(v)
	}
	return n
}
func decodeUSLT(b []byte) string {
	if len(b) < 5 {
		return ""
	}
	enc := b[0]
	b = b[4:]
	if enc == 0 || enc == 3 {
		i := strings.IndexByte(string(b), 0)
		if i < 0 {
			return ""
		}
		b = b[i+1:]
		if enc == 3 {
			return strings.TrimRight(string(b), "\x00")
		}
		r := make([]rune, len(b))
		for i, c := range b {
			r[i] = rune(c)
		}
		return strings.TrimRight(string(r), "\x00")
	}
	if enc != 1 && enc != 2 {
		return ""
	}
	var order binary.ByteOrder = binary.BigEndian
	if enc == 1 {
		if len(b) < 2 {
			return ""
		}
		if b[0] == 255 && b[1] == 254 {
			order = binary.LittleEndian
		} else if b[0] != 254 || b[1] != 255 {
			return ""
		}
		b = b[2:]
	}
	for len(b) >= 2 && order.Uint16(b[:2]) != 0 {
		b = b[2:]
	}
	if len(b) < 2 {
		return ""
	}
	b = b[2:]
	if len(b) >= 2 {
		if b[0] == 255 && b[1] == 254 {
			order = binary.LittleEndian
			b = b[2:]
		} else if b[0] == 254 && b[1] == 255 {
			order = binary.BigEndian
			b = b[2:]
		}
	}
	r := []uint16{}
	for len(b) >= 2 {
		r = append(r, order.Uint16(b[:2]))
		b = b[2:]
	}
	return strings.TrimRight(string(utf16.Decode(r)), "\x00")
}
func embeddedLyrics(path string) string {
	st, e := os.Stat(path)
	if e != nil || !st.Mode().IsRegular() {
		return ""
	}
	f, e := os.Open(path)
	if e != nil {
		return ""
	}
	defer f.Close()
	h := make([]byte, 10)
	if _, e = io.ReadFull(f, h); e != nil {
		return ""
	}
	if string(h[:3]) == "ID3" && (h[3] == 3 || h[3] == 4) && h[5] == 0 {
		n := syncSafe(h[6:10])
		if n < 0 || n > lyricTagLimit {
			return ""
		}
		b := make([]byte, n)
		if _, e = io.ReadFull(f, b); e != nil {
			return ""
		}
		for len(b) >= 10 {
			size := int(binary.BigEndian.Uint32(b[4:8]))
			if h[3] == 4 {
				size = syncSafe(b[4:8])
			}
			if size <= 0 || size > len(b)-10 {
				break
			}
			if string(b[:4]) == "USLT" && b[8] == 0 && b[9] == 0 {
				return decodeUSLT(b[10 : 10+size])
			}
			b = b[10+size:]
		}
	}
	if string(h[:4]) == "fLaC" {
		if _, e = f.Seek(4, io.SeekStart); e != nil {
			return ""
		}
		budget := lyricTagLimit
		for budget >= 4 {
			if _, e = io.ReadFull(f, h[:4]); e != nil {
				return ""
			}
			n := int(h[1])<<16 | int(h[2])<<8 | int(h[3])
			budget -= n + 4
			if budget < 0 {
				return ""
			}
			if h[0]&127 == 4 {
				b := make([]byte, n)
				if _, e = io.ReadFull(f, b); e != nil {
					return ""
				}
				return vorbisLyrics(b)
			}
			if h[0]&128 != 0 {
				break
			}
			if _, e = f.Seek(int64(n), io.SeekCurrent); e != nil {
				return ""
			}
		}
	}
	return ""
}
func vorbisLyrics(b []byte) string {
	take := func() []byte {
		if len(b) < 4 {
			b = nil
			return nil
		}
		n := uint64(binary.LittleEndian.Uint32(b[:4]))
		b = b[4:]
		if n > uint64(len(b)) {
			b = nil
			return nil
		}
		v := b[:int(n)]
		b = b[int(n):]
		return v
	}
	if take() == nil || len(b) < 4 {
		return ""
	}
	n := binary.LittleEndian.Uint32(b[:4])
	b = b[4:]
	var plain string
	for i := uint32(0); i < n && i < 10000; i++ {
		v := take()
		if v == nil {
			break
		}
		k, s, ok := strings.Cut(string(v), "=")
		if !ok {
			continue
		}
		switch strings.ToUpper(k) {
		case "SYNCEDLYRICS":
			return s
		case "LYRICS", "UNSYNCEDLYRICS":
			plain = s
		}
	}
	return plain
}

// LyricsFor prefers indexed local lyrics, then a conservatively matched catalog
// recording. Remote tracks use their validated video ID. No text is persisted or logged.
func (p *RemoteMusic) LyricsFor(ctx context.Context, id string, m *library.Music) Lyrics {
	empty := Lyrics{Lines: []LyricLine{}}
	if m != nil {
		if t := m.Tracks[id]; t != nil {
			stem := strings.TrimSuffix(t.Path, filepath.Ext(t.Path))
			// Prefer the conventional sidecar, then common uppercase and
			// full-filename variants. All paths derive from the indexed audio.
			candidates := []struct{ path, variant string }{
				{stem + ".lrc", "basename"},
				{stem + ".LRC", "basename_upper"},
				{t.Path + ".lrc", "full_filename"},
				{t.Path + ".LRC", "full_filename_upper"},
			}
			for _, candidate := range candidates {
				b, reason := boundedFile(candidate.path, lyricLimit)
				if len(b) > 0 {
					if l := parseLyrics(string(b), "Local .lrc"); len(l.Lines) > 0 {
						slog.Debug("local music lyrics loaded", "source", "lrc", "variant", candidate.variant, "synced", l.Synced, "lines", len(l.Lines))
						return l
					}
					reason = "invalid_or_empty_lyrics"
				}
				slog.Debug("local music lyrics sidecar skipped", "variant", candidate.variant, "reason", reason)
			}
			l := parseLyrics(embeddedLyrics(t.Path), "Embedded lyrics")
			if len(l.Lines) > 0 {
				slog.Debug("local music lyrics loaded", "source", "embedded", "synced", l.Synced, "lines", len(l.Lines))
				return l
			}
			slog.Debug("local music lyrics unavailable", "reason", "no_supported_embedded_lyrics")
			if !p.HasCatalog() {
				return empty
			}
			// Explicit lyrics requests may use the catalog in either search mode.
			// Reuse radio's unique recording matcher, never the first search hit.
			ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
			defer cancel()
			raw, _, err := p.radioSeed(ctx, id, m)
			if err != nil {
				slog.Debug("local music lyrics catalog fallback", "result", "match_unavailable")
				return empty
			}
			l = p.remoteLyrics(ctx, raw)
			if len(l.Lines) == 0 {
				slog.Debug("local music lyrics catalog fallback", "result", "lyrics_unavailable")
				return empty
			}
			// Preserve any attribution returned by the lyrics provider.
			if l.Source != "" {
				l.Source = "YouTube Music fallback · " + l.Source
			} else {
				l.Source = "YouTube Music fallback"
			}
			slog.Debug("local music lyrics loaded", "source", "catalog", "synced", l.Synced, "lines", len(l.Lines))
			return l
		}
	}
	raw, ok := remoteVideoID(id)
	if !ok {
		slog.Debug("local music lyrics unavailable", "reason", "track_not_indexed")
		return empty
	}
	return p.remoteLyrics(ctx, raw)
}

// remoteLyrics shares the same validation for native remote and matched local tracks.
func (p *RemoteMusic) remoteLyrics(ctx context.Context, raw string) Lyrics {
	empty := Lyrics{Lines: []LyricLine{}}
	if !p.HasCatalog() || !videoID.MatchString(raw) {
		return empty
	}
	var result Lyrics
	if p.catalogRequest(ctx, "/v1/lyrics", url.Values{"id": {raw}}, &result, 8*time.Second) != nil {
		return empty
	}
	if len(result.Lines) > 2000 || len(result.Source) > 1000 {
		return empty
	}
	size := 0
	for _, l := range result.Lines {
		size += len(l.Value)
		if size > lyricLimit || !utf8.ValidString(l.Value) || result.Synced != (l.Start != nil) || l.Start != nil && (*l.Start < 0 || *l.Start > 24*60*60*1000) {
			return empty
		}
	}
	if result.Synced {
		sort.SliceStable(result.Lines, func(i, j int) bool { return *result.Lines[i].Start < *result.Lines[j].Start })
	}
	if result.Lines == nil {
		result.Lines = []LyricLine{}
	}
	return result
}
func (l Lyrics) structured(title, artist string) []M {
	out := []M{}
	if len(l.Lines) == 0 {
		return out
	}
	lines := []M{}
	for _, v := range l.Lines {
		row := M{"value": v.Value}
		if v.Start != nil {
			row["start"] = *v.Start
		}
		lines = append(lines, row)
	}
	return append(out, M{"displayTitle": title, "displayArtist": artist, "lang": "und", "synced": l.Synced, "line": lines})
}
func (a *Adapter) legacyLyrics(ctx context.Context, m *library.Music, artist, title string) M {
	res := M{"artist": artist, "title": title, "value": ""}
	if strings.TrimSpace(artist) == "" || strings.TrimSpace(title) == "" {
		return res
	}
	var id string
	for _, t := range m.Tracks {
		if strings.EqualFold(t.Artist, artist) && strings.EqualFold(t.Title, title) {
			if id != "" {
				return res
			}
			id = t.ID
		}
	}
	if id == "" && a.Remote.HasCatalog() {
		var response struct {
			Songs []catalogSong `json:"songs"`
		}
		q := strings.TrimSpace(artist + " " + title)
		if len(q) > 200 {
			return res
		}
		if a.Remote.catalogRequest(ctx, "/v1/search", url.Values{"q": {q}, "limit": {"10"}}, &response, 4*time.Second) == nil {
			for _, s := range response.Songs {
				if s.valid() && strings.EqualFold(s.Title, title) && strings.EqualFold(s.Artist, artist) {
					if id != "" && id != remotePrefix+s.ID {
						return res
					}
					id = remotePrefix + s.ID
				}
			}
		}
	}
	if id != "" {
		l := a.Remote.LyricsFor(ctx, id, m)
		values := []string{}
		for _, v := range l.Lines {
			values = append(values, v.Value)
		}
		res["value"] = strings.Join(values, "\n")
	}
	return res
}

func (a *Adapter) structuredLyrics(ctx context.Context, id string, m *library.Music) []M {
	title, artist := "", ""
	if t := m.Tracks[id]; t != nil {
		title, artist = t.Title, t.Artist
	} else if raw, ok := remoteVideoID(id); ok && a.Remote.HasCatalog() {
		if hit, ok := a.Remote.catalog.lookup(raw); ok {
			title, artist = hit.Title, hit.Artist
		}
	}
	return a.Remote.LyricsFor(ctx, id, m).structured(title, artist)
}
