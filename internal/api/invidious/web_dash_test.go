package invidious

import (
	"context"
	"encoding/xml"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestWebDASHManifestAndAudioRange(t *testing.T) {
	const metadata = `{"videoId":"abcdefghijk","title":"Example","author":"Channel","lengthSeconds":90,"adaptiveFormats":[{"itag":137,"bitrate":"1000000","size":"1920x1080","type":"video/mp4; codecs=\"avc1.640028\"","init":"0-700","index":"701-900","url":"/videoplayback?secret=hd"},{"itag":"401","bitrate":8000000,"size":"3840x2160","type":"video/mp4; codecs=\"av01.0.12M.08\"","init":"0-800","index":"801-999","url":"/videoplayback?secret=4k"},{"itag":"140","bitrate":128000,"type":"audio/mp4; codecs=\"mp4a.40.2\"","init":"0-500","index":"501-700","url":"/companion/videoplayback?secret=audio"},{"itag":134,"bitrate":300000,"size":"640x360","type":"video/mp4; codecs=\"avc1.4d401e\"","init":"0-700","index":"701-900","url":"https://evil.invalid/videoplayback?bad=1"},{"itag":135,"bitrate":400000,"size":"640x480","type":"video/mp4; codecs=\"avc1.4d401e\"","init":"700-0","index":"701-900","url":"/videoplayback?bad=2"}]}`
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/videos/abcdefghijk":
			if r.URL.Query().Get("local") != "true" {
				t.Error("missing local=true")
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(metadata))
		case "/companion/videoplayback":
			if r.Header.Get("Range") != "bytes=0-1" || r.URL.Query().Get("secret") != "audio" || r.Header.Get("Cookie") != "" {
				t.Error("unexpected audio request")
			}
			w.Header().Set("Content-Type", "audio/mp4")
			w.Header().Set("Content-Range", "bytes 0-1/4")
			w.Header().Set("Content-Length", "2")
			w.WriteHeader(206)
			_, _ = w.Write([]byte("ab"))
		default:
			t.Error("unexpected upstream request")
			http.NotFound(w, r)
		}
	}))
	defer upstream.Close()
	a, err := NewMultiuser(Config{Upstream: upstream.URL, AuthMode: "multiuser", GrantSecret: strings.Repeat("ab", 32), PublicURL: "https://directfin.example"}, webBrowseAuth{})
	if err != nil {
		t.Fatal(err)
	}
	user := strings.Repeat("a", 32)
	v, status := a.WebPlayback(context.Background(), "abcdefghijk", user)
	if status != 200 || !v.DASH || v.Token != "" {
		t.Fatalf("adaptive-only watch failed: %d %+v", status, v)
	}
	manifest, status := a.WebDASH(context.Background(), "abcdefghijk", user)
	if status != 200 {
		t.Fatal(status)
	}
	if strings.Contains(string(manifest), "secret") || strings.Contains(string(manifest), "evil.invalid") || strings.Contains(string(manifest), upstream.URL) || strings.Contains(string(manifest), "directfin.example") {
		t.Fatal("manifest leaks upstream references")
	}
	var mpd webMPD
	if err := xml.Unmarshal(manifest, &mpd); err != nil {
		t.Fatal(err)
	}
	if mpd.Type != "static" || mpd.Duration != "PT90S" || len(mpd.Period.Sets) != 3 {
		t.Fatalf("invalid MPD: %+v", mpd)
	}
	count := 0
	for _, set := range mpd.Period.Sets {
		for _, rep := range set.Reps {
			count++
			u, err := url.Parse(rep.Base)
			if err != nil || u.IsAbs() || u.Path != "/browse/youtube/stream" {
				t.Fatal(rep.Base)
			}
			token := u.Query().Get("df")
			if _, ok := a.openWebMedia(token, user); !ok {
				t.Fatal("invalid web grant")
			}
			if _, ok := a.openWebMedia(token, strings.Repeat("b", 32)); ok {
				t.Fatal("cross-account grant")
			}
			if _, _, err := a.openMedia(token); err == nil {
				t.Fatal("API grant confusion")
			}
			if rep.ID == "401" && rep.Height != 2160 {
				t.Fatal("missing 4K representation")
			}
			if set.Content == "audio" {
				req := httptest.NewRequest("GET", rep.Base, nil)
				req.Header.Set("Range", "bytes=0-1")
				req.Header.Set("Cookie", "private=1")
				w := httptest.NewRecorder()
				a.WebStream(w, req, user, func() bool { return true })
				if w.Code != 206 || w.Body.String() != "ab" || w.Header().Get("Content-Type") != "audio/mp4" {
					t.Fatalf("audio range: %d %q", w.Code, w.Body.String())
				}
			}
		}
	}
	if count != 3 {
		t.Fatalf("expected three valid representations, got %d", count)
	}
}

func TestWebDASHMissingAudio(t *testing.T) {
	a := &Adapter{}
	// No usable video+audio pair; do not generate a partial MPD.
	if a.buildWebDASH(nil, 90, nil, "") != nil {
		t.Fatal("empty manifest accepted")
	}
	if webRange("10-1") || webRange("0-999999999") || webRange("0-1,2-3") || !webRange("1-2") {
		t.Fatal("invalid range handling")
	}
}
