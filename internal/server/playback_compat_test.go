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

func TestLatestAndScopedJellyfinPlayback(t *testing.T) {
	c := config.Config{Jellyfin: true, Emby: true, Username: "media", Password: "long-password", TokenSecret: strings.Repeat("a", 32), ServerID: "directfin"}
	creds := auth.New(c.Username, c.Password, c.TokenSecret, library.ID(c.ServerID))
	parent := library.ID("movies")
	file := filepath.Join(t.TempDir(), "movie.mp4")
	if err := os.WriteFile(file, []byte("0123456789"), 0600); err != nil {
		t.Fatal(err)
	}
	movie := &library.Item{ID: library.ID("movie"), Parent: parent, Name: "Movie", Type: "Movie", Files: []string{file}, Modified: 20}
	older := &library.Item{ID: library.ID("older"), Parent: parent, Name: "Older", Type: "Movie", Files: []string{file}, Modified: 10}
	store := &library.Store{}
	store.Store(&library.Index{Items: map[string]*library.Item{movie.ID: movie, older.ID: older, parent: {ID: parent, Type: "CollectionFolder"}}})
	jf := newMonitor(c, store)
	em := protocolListener(jf, "emby")
	call := func(h http.Handler, path, token string, want int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest("GET", path, nil)
		if token != "" {
			r.Header.Set("X-Emby-Token", token)
		}
		if strings.Contains(path, "/stream") {
			r.Header.Set("Range", "bytes=2-4")
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s got %d want %d: %s", r.URL.Path, w.Code, want, w.Body.String())
		}
		return w
	}
	for _, h := range []http.Handler{jf, em} {
		for _, p := range []string{"/Items/Latest", "/Users/" + creds.UserID + "/Items/Latest"} {
			w := call(h, p+"?ParentId="+parent+"&Limit=1", creds.Token, 200)
			var items []map[string]any
			if err := json.Unmarshal(w.Body.Bytes(), &items); err != nil || len(items) != 1 || items[0]["Id"] != movie.ID {
				t.Fatal(w.Body.String(), err)
			}
			if w := call(h, p+"?IncludeItemTypes=Episode", creds.Token, 200); w.Body.String() != "[]\n" {
				t.Fatal(w.Body.String())
			}
			call(h, p+"?UserId="+strings.Repeat("0", 32), creds.Token, 403)
			call(h, p, "", 401)
		}
	}
	var pi struct {
		MediaSources []struct{ DirectStreamUrl string }
	}
	w := call(jf, "/Items/"+movie.ID+"/PlaybackInfo", creds.Token, 200)
	if err := json.Unmarshal(w.Body.Bytes(), &pi); err != nil || len(pi.MediaSources) != 1 {
		t.Fatal(err)
	}
	u, err := url.Parse(pi.MediaSources[0].DirectStreamUrl)
	if err != nil {
		t.Fatal(err)
	}
	grant := u.Query().Get("api_key")
	if grant == "" || grant == creds.Token {
		t.Fatal("missing scoped grant")
	}
	if w := call(jf, u.String(), "", 206); w.Body.String() != "234" {
		t.Fatal(w.Body.String())
	}
	call(jf, u.String()+"&mediasourceid="+strings.Repeat("0", 32), "", 401)
	call(jf, strings.Replace(u.String(), movie.ID, older.ID, 1), "", 401)
	call(jf, strings.Replace(u.String(), library.ID(file), strings.Repeat("0", 32), 1), "", 401)
	call(jf, "/Items?api_key="+grant, "", 401)
	call(jf, "/Items/"+movie.ID+"/Images/Primary?api_key="+grant, "", 401)
	call(em, u.String(), "", 401)
	q := u.Query()
	q.Set("api_key", creds.StreamGrantFor("jellyfin", movie.ID, library.ID(file), time.Now().Add(-time.Minute)))
	u.RawQuery = q.Encode()
	call(jf, u.String(), "", 401)
	q.Set("api_key", grant+"0")
	u.RawQuery = q.Encode()
	call(jf, u.String(), "", 401)

	for _, h := range []http.Handler{jf, em} {
		for _, path := range []string{"/Sessions/Playing", "/Sessions/Playing/Progress", "/Sessions/Playing/Stopped"} {
			for _, tc := range []struct {
				method, token, query string
				code                 int
			}{{"POST", creds.Token, "", 204}, {"POST", "", "", 401}, {"POST", grant, "", 401}, {"GET", creds.Token, "", 405}, {"POST", creds.Token, "?UserId=" + strings.Repeat("0", 32), 403}} {
				r := httptest.NewRequest(tc.method, path+tc.query, strings.NewReader(`{"PositionTicks":1234}`))
				r.Header.Set("X-Emby-Token", tc.token)
				w := httptest.NewRecorder()
				h.ServeHTTP(w, r)
				if w.Code != tc.code || (tc.code == 204 && w.Body.Len() != 0) {
					t.Fatalf("%s %s got %d want %d", tc.method, path, w.Code, tc.code)
				}
			}
		}
		call(h, "/Videos/"+movie.ID+"/stream", "", 401)
	}
}
