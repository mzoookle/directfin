package server

import "testing"

func TestCastRouteFamily(t *testing.T) {
	for path, want := range map[string]string{
		"/browse/cast-receiver/movie/item/source":             "video",
		"/browse/cast-receiver/episode/item/source":           "video",
		"/browse/cast-receiver/local-audio/id":                "audio",
		"/browse/cast-receiver/remote-audio/yt:abcdefghijk":   "audio",
		"/browse/cast-receiver/local-artwork/id":              "image",
		"/browse/cast-receiver/remote-artwork/yt:abcdefghijk": "image",
		"/browse/cast":                               "other",
		"/browse/cast-receiver/":                     "other",
		"/browse/cast-receiver/movie/item":           "other",
		"/browse/cast-receiver/movie/item/":          "other",
		"/browse/cast-receiver/local-audio/":         "other",
		"/browse/cast-receiver/local-audio/id/extra": "other",
		"/browse/cast-receiver/unknown/id":           "other",
	} {
		if got := castRouteFamily(path); got != want {
			t.Errorf("%s: got %s, want %s", path, got, want)
		}
	}
}
