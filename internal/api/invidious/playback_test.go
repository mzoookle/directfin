package invidious

import (
	"encoding/base64"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const videoID = "abcdefghijk"

func previewRequest(a *Adapter, method, path, key, byteRange string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, nil)
	if key != "" {
		r.Header.Set(KeyHeader, key)
	}
	r.Header.Set("Cookie", "secret=1")
	r.Header.Set("Authorization", "secret")
	if byteRange != "" {
		r.Header.Set("Range", byteRange)
	}
	w := httptest.NewRecorder()
	a.ServeHTTP(w, r)
	return w
}
func TestPlayback(t *testing.T) {
	var calls atomic.Int32
	const alias = "https://upstream.example"
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Header.Get(KeyHeader) != "" || r.Header.Get("Cookie") != "" || r.Header.Get("Authorization") != "" {
			t.Error("credential leak")
		}
		switch r.URL.Path {
		case "/api/v1/videos/" + videoID:
			if r.URL.Query().Get("local") != "true" || r.URL.Query().Has("fields") {
				t.Error("metadata not forced local/full")
			}
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprintf(w, `{"videoId":%q,"formatStreams":[{"url":%q,"itag":"18"},{"url":"https://bad.example/videoplayback?x=1"}],"adaptiveFormats":[{"url":%q,"type":"audio/mp4"}],"hlsUrl":"https://bad.example/live.m3u8","dashUrl":"https://bad.example/a.mpd"}`, videoID, alias+"/companion/videoplayback?sig=secret%2B&x=1&x=2", "/videoplayback?sig=audio")
		case "/api/manifest/dash/id/" + videoID:
			http.Redirect(w, r, alias+"/companion/api/manifest/dash/id/"+videoID+"?local=true", 302)
		case "/companion/api/manifest/dash/id/" + videoID:
			w.Header().Set("Content-Type", "application/dash+xml")
			fmt.Fprintf(w, `<?xml version="1.0"?><MPD xmlns="urn:mpeg:dash:schema:mpd:2011" type="static"><Period><AdaptationSet><Representation><BaseURL>%s/companion/videoplayback?sig=secret%%2B&amp;x=1&amp;x=2</BaseURL><SegmentBase indexRange="0-1"><Initialization range="0-1"/></SegmentBase></Representation></AdaptationSet></Period></MPD>`, alias)
		case "/companion/videoplayback":
			if r.URL.RawQuery != "sig=secret%2B&x=1&x=2" {
				t.Errorf("query changed: %s", r.URL.RawQuery)
			}
			if r.Header.Get("Range") != "bytes=0-1" {
				t.Error("range lost")
			}
			w.Header().Set("Content-Type", "video/mp4")
			w.Header().Set("Content-Range", "bytes 0-1/10")
			w.Header().Set("Accept-Ranges", "bytes")
			w.Header().Set("Content-Length", "2")
			w.WriteHeader(206)
			if r.Method != "HEAD" {
				w.Write([]byte("ab"))
			}
		case "/videoplayback":
			w.Header().Set("Content-Type", "audio/mp4")
			w.Write([]byte("audio"))
		default:
			t.Errorf("unexpected upstream path %s", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer up.Close()
	a, err := New(Config{Upstream: up.URL, Key: testKey, PublicURL: "https://directfin.example", UpstreamPublicURL: alias})
	if err != nil {
		t.Fatal(err)
	}
	path := "/api/v1/videos/" + videoID
	if w := previewRequest(a, "GET", path, "", ""); w.Code != 401 {
		t.Fatal(w.Code)
	}
	w := previewRequest(a, "GET", path+"?local=false&fields=videoId", testKey, "")
	if w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	if strings.Contains(w.Body.String(), "secret") || strings.Contains(w.Body.String(), "bad.example") || strings.Contains(w.Body.String(), alias) {
		t.Fatal("upstream URL leaked")
	}
	var v struct {
		FormatStreams, AdaptiveFormats []struct{ URL string }
		DashURL                        string
	}
	if err = json.Unmarshal(w.Body.Bytes(), &v); err != nil || len(v.FormatStreams) != 1 || len(v.AdaptiveFormats) != 1 {
		t.Fatal(err, v)
	}
	parse := func(raw string) string {
		u, e := url.Parse(raw)
		if e != nil || u.Host != "directfin.example" {
			t.Fatal(raw, e)
		}
		return u.RequestURI()
	}
	stream := parse(v.FormatStreams[0].URL)
	audio := parse(v.AdaptiveFormats[0].URL)
	for _, method := range []string{"GET", "HEAD"} {
		w = previewRequest(a, method, stream, "", "bytes=0-1")
		if w.Code != 206 || w.Header().Get("Content-Range") != "bytes 0-1/10" || (method == "GET" && w.Body.String() != "ab") {
			t.Fatal(w.Code, w.Body.String())
		}
	}
	w = previewRequest(a, "GET", audio, "", "")
	if w.Code != 200 || w.Body.String() != "audio" {
		t.Fatal(w.Code, w.Body.String())
	}
	w = previewRequest(a, "GET", parse(v.DashURL), testKey, "")
	if w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	if strings.Contains(w.Body.String(), alias) || strings.Contains(w.Body.String(), "secret") {
		t.Fatal("manifest leaked upstream")
	}
	d := xml.NewDecoder(w.Body)
	var base string
	for {
		tok, e := d.Token()
		if e == io.EOF {
			break
		}
		if e != nil {
			t.Fatal(e)
		}
		if s, ok := tok.(xml.StartElement); ok {
			if s.Name.Space != "urn:mpeg:dash:schema:mpd:2011" {
				t.Fatalf("namespace lost: %v", s.Name)
			}
			if s.Name.Local == "BaseURL" {
				if e = d.DecodeElement(&base, &s); e != nil {
					t.Fatal(e)
				}
			}
		}
	}
	w = previewRequest(a, "GET", parse(base)+"&local=true", "", "bytes=0-1")
	if w.Code != 206 {
		t.Fatal(w.Code, w.Body.String())
	}
	before := calls.Load()
	for _, tc := range []struct {
		path, rng string
		status    int
	}{{stream + "&host=evil", "", 400}, {stream + "&df=x", "", 400}, {stream, "bytes=0-1,3-4", 400}, {"/videoplayback?df=invalid", "", 401}, {"/api/v1/auth/history", "", 404}, {"/videoplayback", "", 404}} {
		w = previewRequest(a, "GET", tc.path, testKey, tc.rng)
		if w.Code != tc.status {
			t.Errorf("got %d want %d", w.Code, tc.status)
		}
	}
	if calls.Load() != before {
		t.Fatal("rejected request reached upstream")
	}
	// Tamper with authenticated ciphertext, not merely a trailing base64 pad bit.
	u, _ := url.Parse(stream)
	token := u.Query().Get("df")
	b, _ := base64.RawURLEncoding.DecodeString(token)
	b[len(b)/2] ^= 1
	w = previewRequest(a, "GET", "/videoplayback?df="+base64.RawURLEncoding.EncodeToString(b), "", "")
	if w.Code != 401 {
		t.Fatal(w.Code)
	}
}
func TestPlaybackRejections(t *testing.T) {
	a, err := New(Config{Upstream: "http://upstream:3000", PublicURL: "https://directfin.example", Key: testKey})
	if err != nil {
		t.Fatal(err)
	}
	for _, raw := range []string{"https://evil.example/videoplayback?x=1", "/login?x=1", "/companion/admin?x=1", "/videoplayback", "/videoplayback%2f?x=1"} {
		if _, e := a.rewriteMedia(raw, a.origin, GrantSubject{}); e == nil {
			t.Errorf("accepted %s", raw)
		}
	}
	for _, body := range []string{`<!DOCTYPE MPD><MPD/>`, `<MPD type="dynamic"><BaseURL>/videoplayback?x=1</BaseURL></MPD>`, `<MPD><BaseURL>https://evil.example/videoplayback?x=1</BaseURL></MPD>`, `<MPD><SegmentTemplate media="https://evil.example/$Number$"/></MPD>`, `<MPD><Period xlink:href="https://evil.example"/></MPD>`} {
		if _, e := a.rewriteDASH([]byte(body), a.origin, GrantSubject{}); e == nil {
			t.Errorf("accepted MPD %s", body)
		}
	}
	raw, _ := json.Marshal(mediaGrant{Path: "/videoplayback", Query: "x=1", Expires: time.Now().Add(-time.Minute).Unix()})
	nonce := make([]byte, a.grants.NonceSize())
	token := base64.RawURLEncoding.EncodeToString(a.grants.Seal(nonce, nonce, raw, a.playbackAAD("directfin-media-v2")))
	if _, _, e := a.openMedia(token); e == nil {
		t.Fatal("expired grant accepted")
	}
}
