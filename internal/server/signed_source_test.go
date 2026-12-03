package server

import (
	"directfin/internal/auth"
	"directfin/internal/config"
	"directfin/internal/library"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSignedSourceIDs(t *testing.T) {
	c := config.Config{Jellyfin: true, Emby: true, JellyfinSignedSourceIDs: true, Username: "media", Password: "long-password", TokenSecret: strings.Repeat("a", 32), ServerID: "directfin"}
	creds := auth.New(c.Username, c.Password, c.TokenSecret, library.ID(c.ServerID))
	root := t.TempDir()
	f1 := filepath.Join(root, "one.mp4")
	f2 := filepath.Join(root, "two.mkv")
	for f, b := range map[string]string{f1: "0123456789", f2: "abcdefghij"} {
		if err := os.WriteFile(f, []byte(b), 0600); err != nil {
			t.Fatal(err)
		}
	}
	movie := &library.Item{ID: library.ID("movie"), Name: "Movie", Type: "Movie", Files: []string{f1, f2}}
	other := &library.Item{ID: library.ID("other"), Name: "Other", Type: "Movie", Files: []string{f2}}
	store := &library.Store{}
	store.Store(&library.Index{Items: map[string]*library.Item{movie.ID: movie, other.ID: other}})
	jf := newMonitor(c, store)
	em := protocolListener(jf, "emby")
	call := func(h http.Handler, method, p, token string, status int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, p, nil)
		if token != "" {
			r.Header.Set("X-Emby-Token", token)
		}
		if strings.Contains(p, "/stream") {
			r.Header.Set("Range", "bytes=2-4")
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("%s got %d want %d", r.URL.Path, w.Code, status)
		}
		return w
	}
	type source struct{ Id, DirectStreamUrl string }
	type playback struct{ MediaSources []source }
	decode := func(w *httptest.ResponseRecorder) playback {
		t.Helper()
		var v playback
		if err := json.Unmarshal(w.Body.Bytes(), &v); err != nil || len(v.MediaSources) != 2 {
			t.Fatalf("invalid response: %v", err)
		}
		return v
	}
	piPath := "/Items/" + movie.ID + "/PlaybackInfo"
	p := decode(call(jf, "POST", piPath, creds.Token, 200))
	alias := p.MediaSources[1].Id
	if !strings.HasPrefix(alias, "dfsrc1.") {
		t.Fatal("missing signed source")
	}
	stream := func(id, sid string) string {
		return "/Videos/" + id + "/stream?Static=true&MediaSourceId=" + url.QueryEscape(sid)
	}
	valid := stream(movie.ID, alias)
	if w := call(jf, "GET", valid, "", 206); w.Body.String() != "cde" {
		t.Fatal("incorrect version served")
	}
	call(jf, "HEAD", valid, "", 206)
	call(jf, "GET", valid, creds.Token, 206)
	call(jf, "GET", valid, "bad-token", 401)
	call(jf, "GET", stream(other.ID, alias), "", 401)
	call(jf, "GET", stream(movie.ID, alias+"0"), "", 401)
	call(jf, "GET", valid+"&mediasourceid="+library.ID(f1), "", 401)
	call(jf, "GET", stream(movie.ID, library.ID(f2)), "", 401)
	call(jf, "GET", stream(movie.ID, "dfsrc1."+library.ID(f2)+"."+creds.StreamGrantFor("jellyfin", movie.ID, library.ID(f2), time.Now().Add(-time.Minute))), "", 401)
	call(jf, "GET", stream(movie.ID, strings.Replace(alias, library.ID(f2), library.ID(f1), 1)), "", 401)
	call(em, "GET", valid, "", 401)
	call(jf, "GET", "/Items?MediaSourceId="+url.QueryEscape(alias), "", 401)
	call(jf, "GET", "/Items/"+movie.ID+"/Images/Primary?MediaSourceId="+url.QueryEscape(alias), "", 401)
	call(jf, "POST", "/Sessions/Playing?MediaSourceId="+url.QueryEscape(alias), "", 401)
	call(jf, "POST", piPath, "", 401)
	call(jf, "GET", p.MediaSources[1].DirectStreamUrl, "", 206)
	dto := decode(call(jf, "GET", "/Items/"+movie.ID, creds.Token, 200))
	if dto.MediaSources[1].Id != library.ID(f2) {
		t.Fatal("library ID changed")
	}
	ep := decode(call(em, "GET", piPath, creds.Token, 200))
	if ep.MediaSources[1].Id != library.ID(f2) {
		t.Fatal("Emby ID changed")
	}
	c.JellyfinSignedSourceIDs = false
	off := newMonitor(c, store)
	call(off, "GET", valid, "", 401)
	op := decode(call(off, "GET", piPath, creds.Token, 200))
	if op.MediaSources[1].Id != library.ID(f2) {
		t.Fatal("default ID changed")
	}
}
