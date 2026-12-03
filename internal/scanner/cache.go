package scanner

import (
	"context"
	"directfin/internal/library"
	"directfin/internal/streaming"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// Bump whenever tag interpretation or the persisted record format changes.
const cacheVersion = 1
const cacheLimit = 256 << 20
const cacheName = "music-metadata-v1.json"

type cacheData struct {
	Version int
	Root    string
	Tracks  map[string]*library.Track
}

func canonicalRoot(root string) (string, error) {
	p, e := filepath.Abs(root)
	if e != nil {
		return "", e
	}
	return filepath.EvalSymlinks(p)
}

// LoadMusicCache returns only candidate records, never a published library.
// The scan revalidates each path, size and mtime and rebuilds cover paths.
func LoadMusicCache(dir, root string) (*library.Music, error) {
	root, e := canonicalRoot(root)
	if e != nil {
		return nil, e
	}
	f, e := streaming.OpenRegular(filepath.Join(dir, cacheName))
	if e != nil {
		return nil, e
	}
	defer f.Close()
	st, e := f.Stat()
	if e != nil {
		return nil, e
	}
	if st.Size() > cacheLimit {
		return nil, errors.New("music cache too large")
	}
	var c cacheData
	dec := json.NewDecoder(io.LimitReader(f, cacheLimit+1))
	if e = dec.Decode(&c); e != nil {
		return nil, e
	}
	var extra any
	if dec.Decode(&extra) != io.EOF {
		return nil, errors.New("trailing music cache data")
	}
	if c.Version != cacheVersion || c.Root != root || c.Tracks == nil {
		return nil, errors.New("music cache version or root mismatch")
	}
	for id, t := range c.Tracks {
		if t == nil || t.ID != id || id != library.ID("music:track:"+t.Path) || t.Size < 0 {
			return nil, errors.New("invalid music cache record")
		}
		rel, err := filepath.Rel(root, t.Path)
		if err != nil || !filepath.IsAbs(t.Path) || filepath.Clean(t.Path) != t.Path || rel == "." || rel == ".." || strings.HasPrefix(rel, "../") || !audio(t.Path) {
			return nil, errors.New("music cache record outside library or unsupported format")
		}
		for _, value := range []string{t.Title, t.Artist, t.AlbumArtist, t.Album, t.Genre} {
			if len(value) > 16384 {
				return nil, errors.New("music cache metadata too large")
			}
		}
		t.Cover = ""
		finishTrack(t)
		if t.Picture.Offset < 0 || t.Picture.Length < 0 || t.Picture.Offset > t.Size || t.Picture.Length > t.Size-t.Picture.Offset || t.Picture.Length > 16<<20 {
			t.Picture = library.Picture{}
		}
	}
	return &library.Music{Tracks: c.Tracks}, nil
}

// SaveMusicCache atomically replaces a private, disposable cache after a successful scan.
func SaveMusicCache(ctx context.Context, dir, root string, m *library.Music) error {
	root, e := canonicalRoot(root)
	if e != nil {
		return e
	}
	if m == nil {
		return errors.New("no music snapshot")
	}
	// Use an explicitly mounted, trusted directory; never create it inside media.
	resolved, e := filepath.EvalSymlinks(dir)
	if e != nil {
		return e
	}
	if resolved != filepath.Clean(dir) {
		return errors.New("cache directory must not traverse symlinks")
	}
	rel, e := filepath.Rel(root, resolved)
	if e != nil {
		return e
	}
	if rel != ".." && !strings.HasPrefix(rel, "../") {
		return errors.New("cache directory is inside music root")
	}
	stDir, e := os.Stat(dir)
	if e != nil {
		return e
	}
	if !stDir.IsDir() {
		return errors.New("cache path is not a directory")
	}
	f, e := os.CreateTemp(dir, ".music-cache-*")
	if e != nil {
		return e
	}
	name := f.Name()
	defer os.Remove(name)
	defer f.Close()
	tracks := make(map[string]*library.Track, len(m.Tracks))
	for id, t := range m.Tracks {
		if !t.MetadataReadFailed {
			tracks[id] = t
		}
	}
	if e = json.NewEncoder(&boundedCacheWriter{w: f, remaining: cacheLimit}).Encode(cacheData{cacheVersion, root, tracks}); e != nil {
		return e
	}
	st, e := f.Stat()
	if e != nil {
		return e
	}
	if st.Size() > cacheLimit {
		return errors.New("music cache too large")
	}
	if e = ctx.Err(); e != nil {
		return e
	}
	if e = f.Sync(); e != nil {
		return e
	}
	if e = f.Close(); e != nil {
		return e
	}
	return os.Rename(name, filepath.Join(dir, cacheName))
}

// Prevent a large cache write from consuming more disk than the read limit.
// JSON encoding may still allocate memory proportional to the index.
type boundedCacheWriter struct {
	w         io.Writer
	remaining int
}

func (w *boundedCacheWriter) Write(p []byte) (int, error) {
	if len(p) > w.remaining {
		return 0, errors.New("music cache too large")
	}
	n, err := w.w.Write(p)
	w.remaining -= n
	return n, err
}
