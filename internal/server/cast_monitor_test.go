package server

import (
	"directfin/internal/config"
	"directfin/internal/library"
	"testing"
)

func TestCastMonitorClassification(t *testing.T) {
	m := newMonitor(config.Config{Multiuser: true}, &library.Store{})
	for path, want := range map[string]string{
		"/browse/cast-receiver/movie/id/source":               "video",
		"/browse/cast-receiver/episode/id/source":             "video",
		"/browse/cast-receiver/local-audio/id":                "audio",
		"/browse/cast-receiver/remote-audio/yt:abcdefghijk":   "audio",
		"/browse/cast-receiver/local-artwork/id":              "image",
		"/browse/cast-receiver/remote-artwork/yt:abcdefghijk": "image",
		"/browse/audio/id":                                    "audio",
		"/browse/media/id/source":                             "video",
		"/browse/cast":                                        "other",
	} {
		if got := m.Classify(path); got != want {
			t.Errorf("%s: got %s, want %s", path, got, want)
		}
	}
}
