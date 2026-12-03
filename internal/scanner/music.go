package scanner

import (
	"context"
	"directfin/internal/library"
	"directfin/internal/streaming"
	"encoding/binary"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf16"
	"unicode/utf8"
)

var discFolder = regexp.MustCompile(`(?i)^(?:cd|disc|disk)[ ._-]*(\d{1,3})$`)

var trackPrefix = regexp.MustCompile(`^\s*(\d{1,3})[ ._-]+(.+)$`)

func audio(p string) bool {
	switch strings.ToLower(filepath.Ext(p)) {
	case ".mp3", ".flac", ".m4a", ".aac", ".ogg", ".opus", ".wav", ".aiff", ".alac", ".wma":
		return true
	}
	return false
}
func firstNum(s string) int {
	s, _, _ = strings.Cut(strings.TrimSpace(s), "/")
	n, _ := strconv.Atoi(s)
	if n < 0 {
		return 0
	}
	return n
}
func yearNum(s string) int {
	if len(s) >= 4 {
		return firstNum(s[:4])
	}
	return firstNum(s)
}
func setTag(t *library.Track, k, v string) {
	v = strings.TrimSpace(strings.Trim(v, "\x00"))
	if v == "" || len(v) > 16384 {
		return
	}
	switch strings.ToUpper(k) {
	case "TITLE":
		t.Title = v
	case "ARTIST":
		t.Artist = v
	case "ALBUMARTIST", "ALBUM ARTIST":
		t.AlbumArtist = v
	case "ALBUM":
		t.Album = v
	case "GENRE":
		t.Genre = v
	case "DATE", "YEAR":
		t.Year = yearNum(v)
	case "TRACKNUMBER":
		t.Number = firstNum(v)
	case "DISCNUMBER", "DISC":
		t.Disc = firstNum(v)
	case "COMPILATION":
		t.Compilation = v == "1" || strings.EqualFold(v, "true") || strings.EqualFold(v, "yes")
	}
}
func synchsafe(b []byte) int {
	if len(b) < 4 || (b[0]|b[1]|b[2]|b[3])&128 != 0 {
		return -1
	}
	return int(b[0])<<21 | int(b[1])<<14 | int(b[2])<<7 | int(b[3])
}
func id3text(b []byte) string {
	if len(b) < 2 {
		return ""
	}
	typ := b[0]
	b = b[1:]
	switch typ {
	case 0:
		r := make([]rune, len(b))
		for i, c := range b {
			r[i] = rune(c)
		}
		return strings.SplitN(string(r), "\x00", 2)[0]
	case 3:
		return strings.SplitN(strings.ToValidUTF8(string(b), "�"), "\x00", 2)[0]
	case 1, 2:
		var order binary.ByteOrder = binary.BigEndian
		if typ == 1 && len(b) >= 2 {
			if b[0] == 0xff && b[1] == 0xfe {
				order = binary.LittleEndian
				b = b[2:]
			} else if b[0] == 0xfe && b[1] == 0xff {
				b = b[2:]
			}
		}
		a := make([]uint16, 0, len(b)/2)
		for len(b) >= 2 {
			u := order.Uint16(b)
			if u == 0 {
				break
			}
			a = append(a, u)
			b = b[2:]
		}
		return string(utf16.Decode(a))
	}
	return ""
}
func readMP3(f *os.File, t *library.Track) {
	var h [10]byte
	if _, e := io.ReadFull(f, h[:]); e != nil {
		return
	}
	var offset int64
	if string(h[:3]) == "ID3" {
		n := synchsafe(h[6:])
		if n < 0 || int64(n)+10 > t.Size {
			return
		}
		offset = int64(n) + 10
		if h[3] == 4 && h[5]&0x10 != 0 {
			offset += 10
		}
		if (h[3] == 3 || h[3] == 4) && h[5]&0x80 == 0 {
			tagVersion := h[3]
			// Extended headers have different size conventions in v2.3 and v2.4.
			remaining := n
			if h[5]&0x40 != 0 {
				var x [4]byte
				if _, e := io.ReadFull(f, x[:]); e != nil {
					return
				}
				ext := int(binary.BigEndian.Uint32(x[:]))
				if tagVersion == 4 {
					ext = synchsafe(x[:])
				} else {
					ext += 4
				}
				if ext < 6 || ext > remaining {
					return
				}
				if _, e := f.Seek(int64(ext-4), io.SeekCurrent); e != nil {
					return
				}
				remaining -= ext
			}
			keys := map[string]string{"TIT2": "TITLE", "TPE1": "ARTIST", "TPE2": "ALBUMARTIST", "TALB": "ALBUM", "TCON": "GENRE", "TYER": "YEAR", "TDRC": "DATE", "TRCK": "TRACKNUMBER", "TPOS": "DISCNUMBER", "TCMP": "COMPILATION"}
			for frames := 0; remaining >= 10 && frames < 4096; frames++ {
				if _, e := io.ReadFull(f, h[:]); e != nil || h[0] == 0 {
					break
				}
				key := string(h[:4])
				sz := int(binary.BigEndian.Uint32(h[4:8]))
				if tagVersion == 4 {
					sz = synchsafe(h[4:8])
				}
				if sz < 0 || sz > remaining-10 {
					break
				}
				remaining -= 10 + sz
				if k := keys[key]; k != "" && h[9] == 0 && sz <= 32768 {
					b := make([]byte, sz)
					if _, e := io.ReadFull(f, b); e != nil {
						break
					}
					setTag(t, k, id3text(b))
				} else {
					if key == "APIC" && h[9] == 0 {
						if pos, e := f.Seek(0, io.SeekCurrent); e == nil {
							apic(f, t, pos, int64(sz))
						}
					}
					if _, e := f.Seek(int64(sz), io.SeekCurrent); e != nil {
						break
					}
				}
			}
		}
	}
	// Inspect the first MPEG Layer III frame for duration. Xing/Info frames give a
	// frame count; otherwise the first frame bitrate is used as a CBR estimate.
	if offset >= t.Size {
		return
	}
	b := make([]byte, 8192)
	n, _ := f.ReadAt(b, offset)
	b = b[:n]
	for i := 0; i+4 <= len(b); i++ {
		x := binary.BigEndian.Uint32(b[i : i+4])
		if x&0xffe00000 != 0xffe00000 || x>>17&3 != 1 {
			continue
		}
		version := x >> 19 & 3
		br := x >> 12 & 15
		sr := x >> 10 & 3
		if version == 1 || br == 0 || br == 15 || sr == 3 {
			continue
		}
		rates := []int{44100, 48000, 32000}
		rate := rates[sr]
		samples := 1152
		bitrate := []int{0, 32, 40, 48, 56, 64, 80, 96, 112, 128, 160, 192, 224, 256, 320}[br]
		side := 32
		if x>>6&3 == 3 {
			side = 17
		}
		if version != 3 {
			rate /= 2
			if version == 0 {
				rate /= 2
			}
			samples = 576
			bitrate = []int{0, 8, 16, 24, 32, 40, 48, 56, 64, 80, 96, 112, 128, 144, 160}[br]
			side = 17
			if x>>6&3 == 3 {
				side = 9
			}
		}
		frame := samples*bitrate*1000/(8*rate) + int(x>>9&1)
		if frame < 4 || i+frame+4 > len(b) || binary.BigEndian.Uint32(b[i+frame:i+frame+4])&0xffe00000 != 0xffe00000 {
			continue
		}
		t.SampleRate = rate
		t.Channels = 2
		if x>>6&3 == 3 {
			t.Channels = 1
		}
		p := i + 4 + side
		if x>>16&1 == 0 {
			p += 2
		}
		if p+12 <= len(b) && (string(b[p:p+4]) == "Xing" || string(b[p:p+4]) == "Info") && binary.BigEndian.Uint32(b[p+4:p+8])&1 != 0 {
			count := int64(binary.BigEndian.Uint32(b[p+8 : p+12]))
			t.Duration = int(count * int64(samples) / int64(rate))
			if count > 0 {
				t.BitRate = int(float64(t.Size-offset-int64(i)) * 8 * float64(rate) / (1000 * float64(count) * float64(samples)))
			}
		} else {
			t.Duration = int((t.Size - offset - int64(i)) * 8 / int64(bitrate*1000))
			t.BitRate = bitrate
		}
		return
	}
}
func readFLAC(f *os.File, t *library.Track) {
	var head [4]byte
	if _, e := io.ReadFull(f, head[:]); e != nil || string(head[:]) != "fLaC" {
		return
	}
	for i := 0; i < 128; i++ {
		if _, e := io.ReadFull(f, head[:]); e != nil {
			return
		}
		kind := head[0] & 127
		last := head[0]&128 != 0
		n := int(head[1])<<16 | int(head[2])<<8 | int(head[3])
		if (kind == 0 && n == 34) || (kind == 4 && n <= 1<<20) {
			b := make([]byte, n)
			if _, e := io.ReadFull(f, b); e != nil {
				return
			}
			if kind == 0 {
				x := binary.BigEndian.Uint64(b[10:18])
				rate := x >> 44
				samples := x & 0xfffffffff
				t.SampleRate = int(rate)
				t.Channels = int(x>>41&7) + 1
				t.BitDepth = int(x>>36&31) + 1
				if rate > 0 {
					t.Duration = int(samples / rate)
				}
			} else {
				readComments(t, b)
			}
		} else {
			if kind == 6 {
				if pos, e := f.Seek(0, io.SeekCurrent); e == nil {
					flacPicture(f, t, pos, int64(n))
				}
			}
			if _, e := f.Seek(int64(n), io.SeekCurrent); e != nil {
				return
			}
		}
		if last {
			if pos, e := f.Seek(0, io.SeekCurrent); e == nil && pos < t.Size && t.Duration > 0 {
				t.BitRate = int((t.Size - pos) / 125 / int64(t.Duration))
			}
			return
		}
	}
}
func readComments(t *library.Track, b []byte) {
	take := func() (string, bool) {
		if len(b) < 4 {
			return "", false
		}
		n := int(binary.LittleEndian.Uint32(b))
		b = b[4:]
		if n < 0 || n > len(b) {
			return "", false
		}
		s := string(b[:n])
		b = b[n:]
		return s, true
	}
	if _, ok := take(); !ok || len(b) < 4 {
		return
	}
	n := binary.LittleEndian.Uint32(b)
	b = b[4:]
	for i := uint32(0); i < n && i < 4096; i++ {
		s, ok := take()
		if !ok {
			return
		}
		k, v, ok := strings.Cut(s, "=")
		if ok && utf8.ValidString(v) {
			setTag(t, k, v)
		}
	}
}
func tags(p string, t *library.Track) {
	if ext := strings.ToLower(filepath.Ext(p)); ext != ".mp3" && ext != ".flac" {
		return
	}
	f, e := streaming.OpenRegular(p)
	if e != nil {
		t.MetadataReadFailed = true
		return
	}
	defer f.Close()
	switch strings.ToLower(filepath.Ext(p)) {
	case ".mp3":
		readMP3(f, t)
	case ".flac":
		readFLAC(f, t)
	}
}

// ScanMusic walks the directory on each refresh, but reuses tag metadata for unchanged files.
// Cover files are checked once per directory per scan and not loaded into the index.
type MusicScanStats struct {
	Hits, Misses          int64
	Walk, Metadata, Index time.Duration
}

func ScanMusic(ctx context.Context, root string, previous *library.Music) (*library.Music, error) {
	return ScanMusicWithOptions(ctx, root, previous, 1, nil)
}

// ScanMusicWithOptions bounds concurrent file reads; directory enumeration and
// index assembly remain single-owner operations. Workers only mutate their own tracks.
func ScanMusicWithOptions(ctx context.Context, root string, previous *library.Music, workers int, stats *MusicScanStats) (*library.Music, error) {
	if stats == nil {
		stats = &MusicScanStats{}
	}
	*stats = MusicScanStats{}
	workers = max(1, min(workers, 32))

	root, e := filepath.Abs(root)
	if e != nil {
		return nil, e
	}
	root, e = filepath.EvalSymlinks(root)
	if e != nil {
		return nil, e
	}
	start := time.Now()
	var hits, misses, completed, metadataNanos atomic.Int64
	jobs := make(chan *library.Track, workers*2)
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for t := range jobs {
				if ctx.Err() != nil {
					continue
				}
				begin := time.Now()
				tags(t.Path, t)
				finishTrack(t)
				metadataNanos.Add(time.Since(begin).Nanoseconds())
				n := completed.Add(1)
				if n%5000 == 0 {
					slog.Info("music metadata scan progress", "tracks_processed", n, "cache_hits", hits.Load(), "elapsed_ms", time.Since(start).Milliseconds())
				}
			}
		}()
	}

	m := &library.Music{Tracks: map[string]*library.Track{}, Albums: map[string]*library.Album{}, Artists: map[string]*library.Artist{}}
	covers := map[string]string{}
	e = filepath.WalkDir(root, func(p string, d fs.DirEntry, e error) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if e != nil {
			return e
		}
		if !d.Type().IsRegular() || !audio(p) {
			return nil
		}
		st, e := d.Info()
		if e != nil {
			return e
		}
		id := library.ID("music:track:" + p)
		dir := filepath.Dir(p)
		cover, ok := covers[dir]
		if !ok {
			cover = image(dir, "cover", "folder", "album", "poster", "front", "Cover", "Folder", "Front")
			if cover == "" && dir != root && filepath.Dir(dir) != root && discFolder.MatchString(filepath.Base(dir)) {
				cover = image(filepath.Dir(dir), "cover", "folder", "album", "poster", "front", "Cover", "Folder", "Front")
			}
			covers[dir] = cover
		}
		t := &library.Track{ID: id, Path: p, Size: st.Size(), Modified: st.ModTime().UnixNano(), Cover: cover}
		var old *library.Track
		if previous != nil {
			old = previous.Tracks[id]
		}
		if old != nil && !old.MetadataReadFailed && old.Path == p && old.Modified == t.Modified && old.Size == t.Size {
			hits.Add(1)
			*t = *old
			t.Cover = cover
		} else {
			t.Title = strings.TrimSuffix(filepath.Base(p), filepath.Ext(p))
			if a := trackPrefix.FindStringSubmatch(t.Title); a != nil {
				t.Number = firstNum(a[1])
				t.Title = a[2]
			}
			albumDir := dir
			if d := discFolder.FindStringSubmatch(filepath.Base(dir)); d != nil && dir != root && filepath.Dir(dir) != root {
				t.Disc = firstNum(d[1])
				albumDir = filepath.Dir(dir)
			}
			t.Album = filepath.Base(albumDir)
			t.Artist = filepath.Base(filepath.Dir(albumDir))
			if dir == root {
				t.Album = "Unknown Album"
				t.Artist = "Unknown Artist"
			} else if filepath.Dir(albumDir) == root {
				t.Artist = "Unknown Artist"
			}
			misses.Add(1)
			select {
			case jobs <- t:
			case <-ctx.Done():
				return ctx.Err()
			}
		}
		m.Tracks[id] = t
		return nil
	})
	close(jobs)
	wg.Wait()
	stats.Walk = time.Since(start)
	stats.Metadata = time.Duration(metadataNanos.Load())
	stats.Hits = hits.Load()
	stats.Misses = misses.Load()
	if e != nil {
		return nil, e
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	indexStart := time.Now()
	// Iterate deterministically to choose consistent album art and metadata.
	ids := make([]string, 0, len(m.Tracks))
	for id := range m.Tracks {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		t := m.Tracks[id]
		ar := m.Artists[t.ArtistID]
		if ar == nil {
			ar = &library.Artist{ID: t.ArtistID, Name: t.AlbumArtist}
			m.Artists[ar.ID] = ar
		}
		a := m.Albums[t.AlbumID]
		if a == nil {
			a = &library.Album{ID: t.AlbumID, ArtistID: t.ArtistID, Name: t.Album, Artist: t.AlbumArtist, Genre: t.Genre, Year: t.Year}
			m.Albums[a.ID] = a
			ar.Albums = append(ar.Albums, a)
		}
		a.Tracks = append(a.Tracks, t)
		a.Duration += t.Duration
		if t.Modified > a.Modified {
			a.Modified = t.Modified
		}
		if a.Cover == "" {
			a.Cover = t.Cover
		}
		if t.Picture.Rank > 0 && (a.PictureTrack == nil || t.Picture.Rank > a.PictureTrack.Picture.Rank) {
			a.PictureTrack = t
		}
		if a.Year == 0 {
			a.Year = t.Year
		}
		if a.Genre == "" {
			a.Genre = t.Genre
		}
	}
	for _, a := range m.Albums {
		sort.Slice(a.Tracks, func(i, j int) bool {
			x, y := a.Tracks[i], a.Tracks[j]
			if max(x.Disc, 1) != max(y.Disc, 1) {
				return max(x.Disc, 1) < max(y.Disc, 1)
			}
			if x.Number != y.Number {
				return x.Number < y.Number
			}
			if x.Title != y.Title {
				return x.Title < y.Title
			}
			return x.ID < y.ID
		})
	}
	for _, a := range m.Artists {
		sort.Slice(a.Albums, func(i, j int) bool { return a.Albums[i].Name < a.Albums[j].Name })
	}
	stats.Index = time.Since(indexStart)
	return m, nil
}

func finishTrack(t *library.Track) {
	if t.AlbumArtist == "" {
		if t.Compilation {
			t.AlbumArtist = "Various Artists"
		} else {
			t.AlbumArtist = t.Artist
		}
	}
	t.ArtistID = library.ID("music:artist:" + strings.ToLower(t.AlbumArtist))
	t.AlbumID = library.ID("music:album:" + t.ArtistID + ":" + strings.ToLower(t.Album))
}
