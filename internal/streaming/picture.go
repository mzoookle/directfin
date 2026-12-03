package streaming

import (
	"directfin/internal/library"
	"io"
	"net/http"
)

// Open the indexed track using the same no-symlink policy as media streaming.
// Reject stale offsets if the audio file has changed since the last scan.
func ServePicture(w http.ResponseWriter, r *http.Request, t *library.Track) {
	p := t.Picture
	f, e := OpenRegular(t.Path)
	if e != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()
	st, e := f.Stat()
	if e != nil || st.Size() != t.Size || st.ModTime().UnixNano() != t.Modified || p.Offset < 0 || p.Length <= 0 || p.Offset > st.Size() || p.Length > st.Size()-p.Offset || p.Length > 16<<20 {
		http.NotFound(w, r)
		return
	}
	switch p.MIME {
	case "image/jpeg", "image/png", "image/gif", "image/webp":
	default:
		http.NotFound(w, r)
		return
	}
	var b [512]byte
	n, _ := f.ReadAt(b[:min(int64(len(b)), p.Length)], p.Offset)
	if http.DetectContentType(b[:n]) != p.MIME {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", p.MIME)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "private, no-store")
	http.ServeContent(w, r, "cover", st.ModTime(), io.NewSectionReader(f, p.Offset, p.Length))
}
