package invidious

import (
	"context"
	"directfin/internal/invidiousaccount"
	"directfin/internal/library"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type playlistFake struct {
	historyFake
	rows map[string]invidiousaccount.Playlist
}

func (f *playlistFake) Playlists(_ context.Context, _ GrantSubject, c invidiousaccount.PlaylistChange, local bool) ([]invidiousaccount.Playlist, int) {
	if !c.Valid() {
		return nil, 400
	}
	if f.rows == nil {
		f.rows = map[string]invidiousaccount.Playlist{}
	}
	p, ok := f.rows[c.ID]
	switch c.Op {
	case "list":
		out := []invidiousaccount.Playlist{}
		for _, p := range f.rows {
			out = append(out, p)
		}
		return out, 0
	case "create":
		p = invidiousaccount.Playlist{ID: c.ID, Title: c.Title, Updated: c.Updated, Entries: []invidiousaccount.Entry{}}
	case "get", "add", "remove", "delete", "rename", "reorder":
		if !ok {
			return nil, 404
		}
		if c.RemoteOnly {
			for _, e := range p.Entries {
				if invidiousaccount.LocalVideo(e.VideoID) {
					return nil, 403
				}
			}
		}
		switch c.Op {
		case "rename":
			p.Title = c.Title
		case "reorder":
			ordered, ok := c.Reordered(p.Entries)
			if !ok {
				return nil, 409
			}
			p.Entries = ordered
		case "add":
			if !local && invidiousaccount.LocalVideo(c.Entry.VideoID) {
				return nil, 403
			}
			p.Entries = append(p.Entries, c.Entry)
		case "remove":
			for i, e := range p.Entries {
				if e.ID == c.EntryID {
					p.Entries = append(p.Entries[:i], p.Entries[i+1:]...)
					break
				}
			}
		case "delete":
			delete(f.rows, c.ID)
			return nil, 0
		}
	default:
		return nil, 400
	}
	f.rows[c.ID] = p
	return []invidiousaccount.Playlist{p}, 0
}
func TestPrivatePlaylistRoutes(t *testing.T) {
	const remote = "abcdefghijk"
	const restricted = "abcdefghij2"
	calls := 0
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.Method != "GET" || r.Header.Get(KeyHeader) != "" || r.Header.Get("Cookie") != "" || r.Header.Get("Authorization") != "" {
			t.Errorf("credentials or account operation forwarded")
		}
		id := strings.TrimPrefix(r.URL.Path, "/api/v1/videos/")
		if id != remote && id != restricted {
			t.Errorf("unexpected upstream %s", r.URL.Path)
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"videoId": id, "title": "Remote song", "author": "Remote artist", "authorId": "UCabcdefghijklmnopqrstuv", "lengthSeconds": 180, "isListed": id == remote})
	}))
	defer upstream.Close()
	auth := &localTestAuth{fakeAuthorizer: fakeAuthorizer{key: "private-key", revision: 1}}
	a, err := NewMultiuser(Config{Upstream: upstream.URL, PublicURL: "https://directfin.example", AuthMode: "multiuser", GrantSecret: strings.Repeat("ab", 32)}, auth)
	if err != nil {
		t.Fatal(err)
	}
	f := &playlistFake{}
	if err = a.EnableHistory(f); err != nil {
		t.Fatal(err)
	}
	store := &library.Store{}
	store.Store(&library.Index{Music: &library.Music{Tracks: map[string]*library.Track{"track": {ID: "track", Title: "Local song", Artist: "Local artist", Duration: 180, Size: 99, Path: "/private/music/song.flac"}}}})
	if err = a.EnableLocalMusic(store); err != nil {
		t.Fatal(err)
	}
	cookie := ""
	req := func(method, path, body, origin string, want int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Header.Set(KeyHeader, auth.key)
		if cookie != "" {
			r.Header.Set("Cookie", cookie)
		}
		if origin != "" {
			r.Header.Set("Origin", origin)
		}
		if body != "" {
			r.Header.Set("Content-Type", "application/json")
			if path == "/login?type=invidious" {
				r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			}
		}
		w := httptest.NewRecorder()
		a.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s %s: got %d want %d: %s", method, path, w.Code, want, w.Body.String())
		}
		return w
	}
	root := privatePlaylistsRoot
	req("GET", root, "", "", 401)
	login := req("POST", "/login?type=invidious", "email=directfin&password=private-key", "", 302)
	cookie = "SID=" + login.Result().Cookies()[0].Value
	req("POST", root, `{"title":"Favorites","privacy":"public"}`, "", 400)
	req("POST", root, `{"title":"Favorites","privacy":"private"}`, "https://evil.example", 403)
	w := req("POST", root, `{"title":"Favorites","privacy":"private"}`, "", 201)
	var p map[string]string
	if json.Unmarshal(w.Body.Bytes(), &p) != nil || !invidiousaccount.ValidPlaylistID(p["playlistId"]) {
		t.Fatal(w.Body.String())
	}
	path := root + "/" + p["playlistId"]
	req("GET", "/api/v1/playlists/"+p["playlistId"], "", "", 404)
	req("POST", root+"/IVPLdf"+strings.Repeat("b", 32)+"/videos", `{"videoId":"`+remote+`"}`, "", 404)
	if calls != 0 {
		t.Fatal("unknown playlist caused lookup")
	}
	req("POST", path+"/videos", `{"videoId":"`+restricted+`"}`, "", 404)
	local := LocalTrackID("track")
	auth.localStatus = 403
	req("POST", path+"/videos", `{"videoId":"`+local+`"}`, "", 403)
	auth.localStatus = 0
	req("POST", path+"/videos", `{"videoId":"`+local+`"}`, "", 201)
	req("POST", path+"/videos", `{"videoId":"`+remote+`"}`, "", 201)
	req("POST", path+"/videos", `{"videoId":"`+local+`"}`, "", 201)
	if calls != 2 {
		t.Fatal(calls)
	}
	w = req("GET", path+"?page=1&local=true", "", "", 200)
	var row struct {
		Videos []struct {
			ID     string `json:"videoId"`
			Entry  string `json:"indexId"`
			Listed bool   `json:"isListed"`
		}
		Count  int  `json:"videoCount"`
		Listed bool `json:"isListed"`
	}
	if json.Unmarshal(w.Body.Bytes(), &row) != nil || row.Count != 3 || len(row.Videos) != 3 || row.Listed || row.Videos[0].Listed || row.Videos[0].ID != local || row.Videos[1].ID != remote || row.Videos[2].ID != local || row.Videos[0].Entry == row.Videos[2].Entry || strings.Contains(w.Body.String(), "/private/music") {
		t.Fatal(w.Body.String())
	}
	req("DELETE", path+"/videos/"+row.Videos[0].Entry, "", "", 204)
	w = req("GET", path, "", "", 200)
	if json.Unmarshal(w.Body.Bytes(), &row) != nil || row.Count != 2 || row.Videos[0].ID != remote || row.Videos[1].ID != local {
		t.Fatal(w.Body.String())
	}
	req("GET", root, "", "", 200)
	req("PATCH", path, `{"title":"Renamed","privacy":"public"}`, "", 400)
	req("PATCH", path, `{"title":"Renamed"}`, "https://evil.example", 403)
	req("PATCH", path, `{"title":"Renamed"}`, "", 200)
	first, second := row.Videos[0].Entry, row.Videos[1].Entry
	order, _ := json.Marshal(map[string][]string{"expectedIndexIds": {first, second}, "indexIds": {second, first}})
	req("GET", path+"?remote_only=true", "", "", 400)
	req("DELETE", path+"?remote_only=false", "", "", 400)
	req("DELETE", path+"?remote_only=true", "", "", 403)
	req("PUT", path+"/videos?remote_only=true", string(order), "", 403)
	req("PUT", path+"/videos", string(order), "", 200)
	req("PUT", path+"/videos", string(order), "", 409)
	invalid, _ := json.Marshal(map[string][]string{"expectedIndexIds": {second, first}, "indexIds": {first, first}})
	req("PUT", path+"/videos", string(invalid), "", 400)
	req("PATCH", root+"/IVPLdf"+strings.Repeat("b", 32), `{"title":"Other"}`, "", 404)
	w = req("GET", path, "", "", 200)
	if json.Unmarshal(w.Body.Bytes(), &row) != nil || row.Count != 2 || row.Videos[0].ID != local || row.Videos[1].ID != remote || !strings.Contains(w.Body.String(), `"title":"Renamed"`) {
		t.Fatal(w.Body.String())
	}
	// Populate a larger playlist without making hundreds of upstream requests.
	big := f.rows[p["playlistId"]]
	for i := 0; i < 203; i++ {
		big.Entries = append(big.Entries, invidiousaccount.Entry{ID: fmt.Sprintf("%032x", i), VideoID: remote, Title: "Remote song", Listed: true})
	}
	f.rows[big.ID] = big
	for _, tc := range []struct {
		suffix       string
		count, start int
	}{{"?page=1", 100, 0}, {"?page=2", 100, 100}, {"?page=3", 5, 200}, {"?page=4", 0, 205}, {"", 205, 0}} {
		w = req("GET", path+tc.suffix, "", "", 200)
		var page struct {
			Count  int `json:"videoCount"`
			Videos []struct {
				Index int    `json:"index"`
				ID    string `json:"indexId"`
			} `json:"videos"`
		}
		if json.Unmarshal(w.Body.Bytes(), &page) != nil || page.Count != 205 || len(page.Videos) != tc.count || page.Videos == nil {
			t.Fatalf("%s: %d/%d", tc.suffix, page.Count, len(page.Videos))
		}
		for i, e := range page.Videos {
			if e.Index != tc.start+i || e.ID != big.Entries[tc.start+i].ID {
				t.Fatal(tc.suffix, e)
			}
		}
	}
	req("GET", path+"?page=0", "", "", 400)
	req("GET", path+"?page=1&page=2", "", "", 400)
	// Guarded deletion succeeds only after all local entries are removed.
	req("DELETE", path+"?remote_only=true", "", "", 403)
	req("DELETE", path+"/videos/"+row.Videos[0].Entry, "", "", 204)
	remoteOnly := f.rows[p["playlistId"]]
	ids := make([]string, 0, len(remoteOnly.Entries))
	for _, entry := range remoteOnly.Entries {
		ids = append(ids, entry.ID)
	}
	reversed := append([]string(nil), ids...)
	for i, j := 0, len(reversed)-1; i < j; i, j = i+1, j-1 {
		reversed[i], reversed[j] = reversed[j], reversed[i]
	}
	guardedOrder, _ := json.Marshal(map[string][]string{"expectedIndexIds": ids, "indexIds": reversed})
	req("PUT", path+"/videos?remote_only=true", string(guardedOrder), "", 200)
	req("PUT", path+"/videos?remote_only=true", string(guardedOrder), "", 409)
	req("DELETE", path+"?remote_only=true", "", "", 204)
	req("GET", path, "", "", 404)
	if calls != 2 {
		t.Fatal("read or delete contacted upstream")
	}
	auth.revision++
	req("GET", root, "", "", 401)
}
