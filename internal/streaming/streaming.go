package streaming

import (
	"mime"
	"net/http"
	"path/filepath"
	"strings"
)

func Serve(w http.ResponseWriter, r *http.Request, p string) {
	if p == "" {
		http.NotFound(w, r)
		return
	}
	f, e := OpenRegular(p)
	if e != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()
	st, e := f.Stat()
	if e != nil || !st.Mode().IsRegular() {
		http.NotFound(w, r)
		return
	}
	ct := MIME(p)
	w.Header().Set("Content-Type", ct)
	http.ServeContent(w, r, filepath.Base(p), st.ModTime(), f)
}

func MIME(p string) string {
	switch strings.ToLower(filepath.Ext(p)) {
	case ".mp3":
		return "audio/mpeg"
	case ".flac":
		return "audio/flac"
	case ".m4a", ".alac":
		return "audio/mp4"
	case ".aac":
		return "audio/aac"
	case ".ogg", ".opus":
		return "audio/ogg"
	case ".wav":
		return "audio/wav"
	case ".aiff":
		return "audio/aiff"
	case ".wma":
		return "audio/x-ms-wma"
	case ".mkv":
		return "video/x-matroska"
	case ".mp4", ".m4v":
		return "video/mp4"
	case ".webm":
		return "video/webm"
	case ".ts", ".m2ts":
		return "video/mp2t"
	case ".avi":
		return "video/x-msvideo"
	case ".mpg", ".mpeg":
		return "video/mpeg"
	case ".mov":
		return "video/quicktime"
	}
	if m := mime.TypeByExtension(filepath.Ext(p)); m != "" {
		return m
	}
	return "application/octet-stream"
}
