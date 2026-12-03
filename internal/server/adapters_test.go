package server

import (
	"directfin/internal/auth"
	"directfin/internal/config"
	"directfin/internal/library"
	"directfin/internal/scanner"
	"encoding/json"
	"encoding/xml"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMultipleAdapters(t *testing.T) {
	root := t.TempDir()
	put := func(p, content string) {
		p = filepath.Join(root, p)
		if e := os.MkdirAll(filepath.Dir(p), 0755); e != nil {
			t.Fatal(e)
		}
		if e := os.WriteFile(p, []byte(content), 0644); e != nil {
			t.Fatal(e)
		}
	}
	put("movies/Matrix (1999) [tmdbid-603]/a.mp4", "0123456789")
	put("movies/Matrix (1999) [tmdbid-603]/b.mkv", "abcdefghij")
	put("movies/Matrix (1999) [tmdbid-603]/poster.jpg", "poster")
	put("tv/Show (2008) [tmdbid-42]/Season 01/Show S01E01.mp4", "episode")
	put("tv/Show (2008) [tmdbid-42]/Season 01/Show S01E02.mp4", "episode2")
	x, e := scanner.Scan(filepath.Join(root, "movies"), filepath.Join(root, "tv"))
	if e != nil {
		t.Fatal(e)
	}
	store := &library.Store{}
	store.Store(x)
	c := config.Config{Jellyfin: true, Emby: true, Plex: true, Username: "media", Password: "long-password", TokenSecret: strings.Repeat("a", 32), ServerID: "directfin", PlexToken: strings.Repeat("p", 32)}
	creds := auth.New(c.Username, c.Password, c.TokenSecret, library.ID(c.ServerID))
	m := newMonitor(c, store)
	req := func(method, path, body, token, accept, rangeH string, want int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		if token == c.PlexToken {
			r.Header.Set("X-Plex-Token", token)
		} else if token != "" {
			r.Header.Set("X-Emby-Token", token)
		}
		r.Header.Set("Accept", accept)
		r.Header.Set("Range", rangeH)
		w := httptest.NewRecorder()
		m.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s %s: %d != %d %s", method, path, w.Code, want, w.Body.String())
		}
		return w
	}
	for _, p := range []string{"", "/jellyfin", "/emby"} {
		w := req("GET", p+"/System/Info/Public", "", "", "", "", 200)
		product := "Jellyfin Server"
		if p == "/emby" {
			product = "Emby Server"
		}
		if !strings.Contains(w.Body.String(), product) {
			t.Fatal(w.Body.String())
		}
		req("GET", p+"/System/Info", "", creds.Token, "", "", 200)
		req("GET", p+"/Items", "", "", "", "", 401)
		req("POST", p+"/Users/AuthenticateByName", `{"Username":"media","Password":"long-password"}`, "", "", "", 200)
		req("GET", p+"/Users/"+creds.UserID+"/Views", "", creds.Token, "", "", 200)
	}
	var movie, series, episode *library.Item
	for _, i := range x.Items {
		switch i.Type {
		case "Movie":
			movie = i
		case "Series":
			series = i
		case "Episode":
			if i.Number == 1 {
				episode = i
			}
		}
	}
	if movie == nil || series == nil || episode == nil {
		t.Fatal("missing fixture")
	}
	w := req("GET", "/emby/Items?IncludeItemTypes=Movie&AnyProviderIdEquals=Tmdb.603", "", creds.Token, "", "", 200)
	if !strings.Contains(w.Body.String(), movie.ID) {
		t.Fatal(w.Body.String())
	}
	req("GET", "/emby/Shows/"+series.ID+"/Episodes?Season=1", "", creds.Token, "", "", 200)
	w = req("GET", "/emby/Videos/"+episode.ID+"/stream?ApiKey="+creds.Token, "", "", "", "bytes=0-2", 206)
	if w.Body.String() != "epi" {
		t.Fatal(w.Body.String())
	}
	for _, p := range []string{"", "/plex"} {
		req("GET", p+"/identity", "", "", "application/json", "", 200)
		req("GET", p+"/library/sections", "", "", "application/json", "", 401)
		req("GET", p+"/library/sections", "", creds.Token, "application/json", "", 401)
		req("GET", p+"/library/sections", "", c.PlexToken, "application/json", "", 200)
		w = req("GET", p+"/library/all?type=1&title=Matrix", "", c.PlexToken, "application/json", "", 200)
		var result struct {
			MediaContainer struct {
				TotalSize int
				Metadata  []struct {
					RatingKey string
					Guid      []struct{ ID string }
					Media     []struct {
						Part []struct {
							Key       string
							Container string
							Size      int
						}
					}
				}
			}
		}
		if e := json.Unmarshal(w.Body.Bytes(), &result); e != nil {
			t.Fatal(e)
		}
		md := result.MediaContainer.Metadata
		if result.MediaContainer.TotalSize != 1 || len(md) != 1 || md[0].RatingKey != movie.ID || len(md[0].Media) != 2 || len(md[0].Guid) != 1 || md[0].Guid[0].ID != "tmdb://603" {
			t.Fatal(w.Body.String())
		}
		part := md[0].Media[1].Part[0]
		if part.Container != "mkv" || part.Size != 10 {
			t.Fatal(part)
		}
		w = req("GET", p+part.Key+"?X-Plex-Token="+c.PlexToken, "", "", "", "bytes=2-4", 206)
		if w.Body.String() != "cde" {
			t.Fatal(w.Body.String())
		}
		req("HEAD", p+part.Key, "", c.PlexToken, "", "", 200)
		w = req("GET", p+"/library/metadata/"+series.ID+"/allLeaves?X-Plex-Container-Size=1", "", c.PlexToken, "application/json", "", 200)
		if !strings.Contains(w.Body.String(), `"totalSize":2`) || !strings.Contains(w.Body.String(), episode.ID) {
			t.Fatal(w.Body.String())
		}
		req("GET", p+"/library/metadata/"+series.ID+"/children", "", c.PlexToken, "application/json", "", 200)
		w = req("GET", p+"/library/metadata/"+movie.ID, "", c.PlexToken, "application/xml", "", 200)
		var parsed struct {
			XMLName xml.Name
			Video   []struct {
				Title string `xml:"title,attr"`
			}
		}
		if e := xml.Unmarshal(w.Body.Bytes(), &parsed); e != nil || len(parsed.Video) != 1 || parsed.Video[0].Title != "Matrix" {
			t.Fatal(e, w.Body.String())
		}
		req("GET", p+"/library/metadata/"+movie.ID+"/thumb", "", c.PlexToken, "", "", 200)
		req("GET", p+"/library/parts/"+movie.ID+"-bad/file", "", c.PlexToken, "", "", 404)
	}
	for mask := 0; mask < 8; mask++ {
		c.Jellyfin = mask&1 != 0
		c.Emby = mask&2 != 0
		c.Plex = mask&4 != 0
		m = newMonitor(c, store)
		for _, v := range []struct {
			p       string
			enabled bool
		}{{"/jellyfin/System/Info/Public", c.Jellyfin}, {"/emby/System/Info/Public", c.Emby}, {"/plex/identity", c.Plex}} {
			code := 404
			if v.enabled {
				code = 200
			}
			req("GET", v.p, "", "", "", "", code)
		}
		req("GET", "/readyz", "", "", "", "", 200)
	}
}
