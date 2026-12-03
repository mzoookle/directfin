package jellyfin_test

import (
	"directfin/internal/api/jellyfin"
	"directfin/internal/auth"
	"directfin/internal/library"
	"directfin/internal/metrics"
	"directfin/internal/scanner"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAPI(t *testing.T) {
	root := t.TempDir()
	movies := filepath.Join(root, "movies")
	tv := filepath.Join(root, "tv")
	put := func(p, s string) {
		t.Helper()
		p = filepath.Join(root, p)
		if e := os.MkdirAll(filepath.Dir(p), 0755); e != nil {
			t.Fatal(e)
		}
		if e := os.WriteFile(p, []byte(s), 0644); e != nil {
			t.Fatal(e)
		}
	}
	put("movies/The Matrix (1999) [tmdbid-603]/movie.mkv", "0123456789")
	put("movies/The Matrix (1999) [tmdbid-603]/movie-1080p.mp4", "abcdefghij")
	put("movies/The Matrix (1999) [tmdbid-603]/poster.jpg", "poster")
	put("tv/Breaking Bad (2008) [tmdbid-1396]/Season 01/Breaking Bad S01E01.mkv", "episode")
	put("tv/Breaking Bad (2008) [tmdbid-1396]/tvshow.nfo", "<tvshow><title>Breaking Bad</title><uniqueid type=\"tmdb\">1396</uniqueid></tvshow>")
	x, e := scanner.Scan(movies, tv)
	if e != nil {
		t.Fatal(e)
	}
	store := &library.Store{}
	store.Store(x)
	s := &metrics.Monitor{Store: store, Handler: &jellyfin.Adapter{Store: store, Credentials: auth.Credentials{Username: "test", Password: "password", Token: "token", UserID: "0123456789abcdef0123456789abcdef", ServerID: "server"}}, Classify: jellyfin.RouteFamily}
	req := func(method, path, body, token, rangeHeader string, code int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Header.Set("X-Emby-Token", token)
		if rangeHeader != "" {
			r.Header.Set("Range", rangeHeader)
		}
		w := httptest.NewRecorder()
		s.ServeHTTP(w, r)
		if w.Code != code {
			t.Fatalf("%s %s: got %d want %d: %s", method, path, w.Code, code, w.Body.String())
		}
		return w
	}
	for _, path := range []string{"/System/Info/Public", "/System/Info"} {
		token := "token"
		if path == "/System/Info/Public" {
			token = ""
		}
		w := req("GET", path, "", token, "", 200)
		var info struct{ Version string }
		if err := json.Unmarshal(w.Body.Bytes(), &info); err != nil || info.Version != "12.0.0" {
			t.Fatalf("%s: expected Jellyfin API version 12.0.0, got %s (decode error: %v)", path, w.Body.String(), err)
		}
	}
	req("POST", "/Users/AuthenticateByName", `{"Username":"test","Pw":"wrong"}`, "", "", 401)
	req("POST", "/Users/AuthenticateByName", `{"Username":"test","Pw":"password"}`, "", "", 200)
	req("GET", "/Users/0123456789abcdef0123456789abcdef/Views", "", "", "", 401)
	req("GET", "/Users/other/Views", "", "token", "", 403)
	req("GET", "/Users/0123456789abcdef0123456789abcdef/Views", "", "token", "", 200)
	w := req("GET", "/Users/0123456789abcdef0123456789abcdef/Items?IncludeItemTypes=Movie&AnyProviderIdEquals=Tmdb.603", "", "token", "", 200)
	var result struct {
		Items []struct {
			Id           string
			MediaSources []struct{ Id string }
		}
		TotalRecordCount int
	}
	if e := json.Unmarshal(w.Body.Bytes(), &result); e != nil {
		t.Fatal(e)
	}
	if result.TotalRecordCount != 1 || len(result.Items) != 1 || len(result.Items[0].MediaSources) != 2 {
		t.Fatal(w.Body.String())
	}
	i := result.Items[0]
	w = req("GET", fmt.Sprintf("/Videos/%s/stream?MediaSourceId=%s", i.Id, i.MediaSources[0].Id), "", "token", "bytes=2-4", 206)
	if w.Body.String() != "cde" || w.Header().Get("Content-Range") != "bytes 2-4/10" {
		t.Fatal(w.Body.String(), w.Header())
	}
	req("HEAD", "/Videos/"+i.Id+"/stream", "", "token", "", 200)
	req("GET", "/Videos/"+i.Id+"/stream?MediaSourceId=bad", "", "token", "", 404)
	req("GET", "/Items/"+i.Id+"/Images/Primary", "", "token", "", 200)
	w = req("GET", "/Users/0123456789abcdef0123456789abcdef/Items?IncludeItemTypes=Episode", "", "token", "", 200)
	if !strings.Contains(w.Body.String(), `"ParentIndexNumber":1`) {
		t.Fatal(w.Body.String())
	}
	var series, season, episode *library.Item
	for _, item := range x.Items {
		switch item.Type {
		case "Series":
			series = item
		case "Season":
			season = item
		case "Episode":
			episode = item
		}
	}
	for _, path := range []string{
		"/Users/0123456789abcdef0123456789abcdef/Items?IncludeItemTypes=Episode&ParentId=" + series.ID,
		"/Users/0123456789abcdef0123456789abcdef/Items?IncludeItemTypes=Episode&ParentId=" + season.ID,
		"/Shows/" + series.ID + "/Episodes?Season=1",
		"/Shows/" + series.ID + "/Episodes?SeasonId=" + season.ID,
		"/Users/0123456789abcdef0123456789abcdef/Items?IncludeItemTypes=Episode&SeriesId=" + series.ID + "&ParentIndexNumber=1&IndexNumber=1",
	} {
		w = req("GET", path, "", "token", "", 200)
		if !strings.Contains(w.Body.String(), episode.ID) || !strings.Contains(w.Body.String(), `"TotalRecordCount":1`) {
			t.Fatal(path, w.Body.String())
		}
	}
	w = req("GET", "/Shows/"+series.ID+"/Episodes?Season=2", "", "token", "", 200)
	if !strings.Contains(w.Body.String(), `"TotalRecordCount":0`) {
		t.Fatal(w.Body.String())
	}
	req("GET", "/Shows/"+series.ID+"/Seasons", "", "token", "", 200)
	w = req("GET", "/Videos/"+episode.ID+"/stream", "", "token", "bytes=0-2", 206)
	if w.Body.String() != "epi" {
		t.Fatal(w.Body.String())
	}

	req("GET", "/Users/0123456789abcdef0123456789abcdef/Items?StartIndex=999999", "", "token", "", 200)
}
