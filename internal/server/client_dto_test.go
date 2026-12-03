package server

import (
	"directfin/internal/auth"
	"directfin/internal/config"
	"directfin/internal/library"
	"directfin/internal/scanner"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func TestClientDTOAndURLAuth(t *testing.T) {
	root := t.TempDir()
	movies, tv := filepath.Join(root, "movies"), filepath.Join(root, "tv")
	dir := filepath.Join(movies, "Movie (2020)")
	for _, p := range []string{dir, tv} {
		if err := os.MkdirAll(p, 0755); err != nil {
			t.Fatal(err)
		}
	}
	for name, data := range map[string]string{"movie.mp4": "0123456789", "poster.jpg": "poster", "fanart.jpg": "backdrop"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0644); err != nil {
			t.Fatal(err)
		}
	}
	x, err := scanner.Scan(movies, tv)
	if err != nil {
		t.Fatal(err)
	}
	store := &library.Store{}
	store.Store(x)
	c := config.Config{Jellyfin: true, Emby: true, Username: "media", Password: "long-password", TokenSecret: strings.Repeat("a", 32), ServerID: "directfin"}
	creds := auth.New(c.Username, c.Password, c.TokenSecret, library.ID(c.ServerID))
	m := newMonitor(c, store)
	em := protocolListener(m, "emby")
	call := func(h http.Handler, path, header, rangeHeader string, want int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest("GET", path, nil)
		if header != "" {
			r.Header.Set("X-Emby-Token", header)
		}
		r.Header.Set("Range", rangeHeader)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("unexpected status %d want %d (path %s)", w.Code, want, r.URL.Path)
		}
		return w
	}
	idRE := regexp.MustCompile(`^[0-9a-f]{32}$`)
	dashed := func(id string) string {
		return id[:8] + "-" + id[8:12] + "-" + id[12:16] + "-" + id[16:20] + "-" + id[20:]
	}
	type result struct {
		Items            []map[string]any
		TotalRecordCount int
	}
	var views result
	if err := json.Unmarshal(call(m, "/UserViews", creds.Token, "", 200).Body.Bytes(), &views); err != nil || len(views.Items) != 2 {
		t.Fatal(err, views)
	}
	for _, v := range views.Items {
		if _, ok := v["ParentId"]; ok {
			t.Fatal("root ParentId must be omitted")
		}
		if !idRE.MatchString(v["Id"].(string)) {
			t.Fatal("invalid root UUID")
		}
		u := v["UserData"].(map[string]any)
		if u["ItemId"] != v["Id"] || u["Key"] != v["Id"] || u["PlayCount"] != float64(0) {
			t.Fatal("incomplete UserData")
		}
	}
	var movie *library.Item
	for _, i := range x.Items {
		if i.Type == "Movie" {
			movie = i
		}
	}
	if movie == nil {
		t.Fatal("missing movie")
	}
	for _, p := range []string{"/Items?ParentId=" + dashed(movie.Parent), "/Items?Ids=" + strings.ToUpper(dashed(movie.ID))} {
		var r result
		if err := json.Unmarshal(call(m, p, creds.Token, "", 200).Body.Bytes(), &r); err != nil || r.TotalRecordCount != 1 {
			t.Fatal(err, r)
		}
	}
	var dto map[string]any
	if err := json.Unmarshal(call(em, "/Items/"+dashed(movie.ID), creds.Token, "", 200).Body.Bytes(), &dto); err != nil {
		t.Fatal(err)
	}
	if dto["ParentId"] != movie.Parent {
		t.Fatal("movie parent missing")
	}
	ms := dto["MediaSources"].([]any)[0].(map[string]any)
	for _, k := range strings.Fields("ReadAtNativeFramerate IgnoreDts IgnoreIndex GenPtsInput IsInfiniteStream RequiresOpening RequiresClosing RequiresLooping SupportsProbing HasSegments SupportsTranscoding") {
		if ms[k] != false {
			t.Fatalf("wrong or missing flag %s", k)
		}
	}
	if ms["TranscodingSubProtocol"] != "http" {
		t.Fatal("missing transport protocol")
	}
	stream := ms["DirectStreamUrl"].(string)
	if !strings.HasPrefix(stream, "/emby/Videos/") {
		t.Fatal("missing Emby prefix")
	}
	for _, name := range []string{"X-Emby-Token", "x-emby-token", "X-MediaBrowser-Token", "api_key", "ApiKey"} {
		q := url.Values{name: {creds.Token}}
		w := call(em, stream+"&"+q.Encode(), "", "bytes=2-4", 206)
		if w.Body.String() != "234" {
			t.Fatal("incorrect range")
		}
		for _, img := range []string{"Primary", "Backdrop", "Backdrop/0"} {
			call(em, "/emby/Items/"+movie.ID+"/Images/"+img+"?"+q.Encode(), "", "", 200)
		}
		q.Set(name, "wrong")
		call(em, stream+"&"+q.Encode(), "", "", 401)
	}
	call(em, stream, "", "", 401)
	call(em, "/emby/Items/"+movie.ID+"/Images/Backdrop", "", "", 401)
	call(m, "/Videos/"+dashed(movie.ID)+"/stream?MediaSourceId="+dashed(ms["Id"].(string)), creds.Token, "bytes=0-1", 206)
}
