package server

import (
	"directfin/internal/auth"
	"directfin/internal/config"
	"directfin/internal/library"
	"directfin/internal/scanner"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLocalArtworkAndMediaSegments(t *testing.T) {
	root := t.TempDir()
	movies, tv := filepath.Join(root, "movies"), filepath.Join(root, "tv")
	dir := filepath.Join(movies, "Example (2020)")
	for _, d := range []string{dir, tv} {
		if err := os.MkdirAll(d, 0700); err != nil {
			t.Fatal(err)
		}
	}
	for name, data := range map[string]string{"Example (2020).mp4": "123456789", "Example (2020)-poster.webp": "poster bytes", "Example (2020)-fanart.png": "fanart bytes", "Example (2020).nfo": `<movie><title>Local Title</title><year>2020</year><uniqueid type="tmdb">123</uniqueid></movie>`} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	x, err := scanner.Scan(movies, tv)
	if err != nil {
		t.Fatal(err)
	}
	var item *library.Item
	for _, i := range x.Items {
		if i.Type == "Movie" {
			item = i
		}
	}
	if item == nil || item.Name != "Local Title" || item.Providers["Tmdb"] != "123" || !strings.HasSuffix(item.Primary, "-poster.webp") || !strings.HasSuffix(item.Backdrop, "-fanart.png") {
		t.Fatalf("unexpected index: %+v", item)
	}
	store := &library.Store{}
	store.Store(x)
	c := config.Config{Jellyfin: true, Emby: true, Username: "media", Password: "long-password", TokenSecret: strings.Repeat("a", 32), ServerID: "directfin"}
	creds := auth.New(c.Username, c.Password, c.TokenSecret, library.ID(c.ServerID))
	for _, public := range []bool{false, true} {
		c.PublicArtwork = public
		h := newMonitor(c, store)
		for _, p := range []string{"", "/emby"} {
			call := func(method, path, token string, want int) *httptest.ResponseRecorder {
				t.Helper()
				r := httptest.NewRequest(method, p+path, nil)
				if token != "" {
					r.Header.Set("X-Emby-Token", token)
				}
				w := httptest.NewRecorder()
				h.ServeHTTP(w, r)
				if w.Code != want {
					t.Fatalf("public=%v %s %s got %d want %d", public, method, r.URL.Path, w.Code, want)
				}
				return w
			}
			base := "/Items/" + item.ID + "/Images/"
			if w := call("GET", base+"Primary", creds.Token, 200); w.Body.String() != "poster bytes" {
				t.Fatal(w.Body.String())
			}
			expected := 401
			if public {
				expected = 200
			}
			w := call("GET", base+"Backdrop/0", "", expected)
			if public && w.Body.String() != "fanart bytes" {
				t.Fatal(w.Body.String())
			}
			call("HEAD", base+"Primary", "", expected)
			call("GET", base+"Primary", "wrong-token", 401)
			call("GET", base+"Primary/1", "", 401)
			call("GET", base+"Unknown", "", 401)
			call("GET", "/Items/"+item.ID, "", 401)
			call("GET", "/Videos/"+item.ID+"/stream", "", 401)
			call("POST", base+"Primary", "", 401)
			seg := call("GET", "/MediaSegments/"+item.ID, creds.Token, 200)
			var result struct {
				Items            []any
				TotalRecordCount int
			}
			if err := json.Unmarshal(seg.Body.Bytes(), &result); err != nil || result.Items == nil || len(result.Items) != 0 {
				t.Fatal(seg.Body.String(), err)
			}
			call("GET", "/MediaSegments/"+item.ID, "", 401)
			call("GET", "/MediaSegments/"+strings.Repeat("0", 32), creds.Token, 404)
		}
	}
}
