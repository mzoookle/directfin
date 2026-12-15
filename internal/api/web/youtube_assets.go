package web

import (
	"embed"
	"net/http"
)

// The optional pinned player bundle is installed by scripts/vendor-dashjs.sh
// before the normal Go/container build. No runtime npm/CDN dependency.
//
//go:embed youtube_assets/*
var youtubeAssets embed.FS

func youtubeDashAvailable() bool {
	info, err := youtubeAssets.Open("youtube_assets/dash.all.min.js")
	if err != nil {
		return false
	}
	defer info.Close()
	stat, err := info.Stat()
	return err == nil && stat.Size() > 0
}
func serveYoutubeAsset(w http.ResponseWriter, r *http.Request) {
	var name string
	switch r.URL.Path {
	case youtubeRoot + "dash.js":
		name = "dash.all.min.js"
	case youtubeRoot + "player.js":
		name = "player.js"
	case youtubeRoot + "sponsorblock.js":
		name = "sponsorblock.js"
	case youtubeRoot + "captions.js":
		name = "captions.js"
	case youtubeRoot + "history.js":
		name = "history.js"
	case youtubeRoot + "watch-later.js":
		name = "watch-later.js"
	case youtubeRoot + "player.css":
		name = "player.css"
	default:
		http.NotFound(w, r)
		return
	}
	body, err := youtubeAssets.ReadFile("youtube_assets/" + name)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	if name == "player.css" {
		w.Header().Set("Content-Type", "text/css; charset=utf-8")
	} else {
		w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
	}
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = w.Write(body)
}
