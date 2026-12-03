package server

import (
	"directfin/internal/auth"
	"directfin/internal/config"
	"directfin/internal/library"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestWholphinOptionalEndpoints(t *testing.T) {
	c := config.Config{Jellyfin: true, Emby: true, Username: "media", Password: "long-password", TokenSecret: strings.Repeat("a", 32), ServerID: "directfin"}
	creds := auth.New(c.Username, c.Password, c.TokenSecret, library.ID(c.ServerID))
	id := library.ID("movie")
	store := &library.Store{}
	store.Store(&library.Index{Items: map[string]*library.Item{id: {ID: id, Name: "Movie", Type: "Movie"}}})
	h := newMonitor(c, store)
	call := func(method, path, token string, code int) string {
		t.Helper()
		r := httptest.NewRequest(method, path, nil)
		if token != "" {
			r.Header.Set("X-Emby-Token", token)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != code {
			t.Fatalf("%s %s got %d want %d: %s", method, path, w.Code, code, w.Body.String())
		}
		return w.Body.String()
	}
	p := "/DisplayPreferences/default?client=Wholphin&userId=" + creds.UserID
	var pref map[string]any
	if err := json.Unmarshal([]byte(call("GET", p, creds.Token, 200)), &pref); err != nil || pref["Id"] != "default" || pref["Client"] != "Wholphin" || pref["CustomPrefs"] == nil || pref["SortOrder"] != "Ascending" {
		t.Fatal(pref, err)
	}
	for _, path := range []string{"/DisplayPreferences/default", "/Items/" + id + "/SpecialFeatures", "/Items/" + id + "/Similar", "/Items/" + id + "/ThemeSongs", "/Items/" + id + "/Intros"} {
		call("GET", path, "", 401)
		call("GET", path+"?UserId="+strings.Repeat("0", 32), creds.Token, 403)
		call("POST", path, creds.Token, 405)
	}
	for _, prefix := range []string{"/Items/", "/Users/" + creds.UserID + "/Items/"} {
		for _, end := range []string{"SpecialFeatures", "LocalTrailers"} {
			if got := call("GET", prefix+id+"/"+end, creds.Token, 200); got != "[]\n" {
				t.Fatal(got)
			}
		}
		for _, end := range []string{"Similar", "Intros", "ThemeSongs", "ThemeVideos"} {
			var result struct {
				Items                        []json.RawMessage
				TotalRecordCount, StartIndex *int
				OwnerId                      string
			}
			if err := json.Unmarshal([]byte(call("GET", prefix+id+"/"+end, creds.Token, 200)), &result); err != nil || result.Items == nil || len(result.Items) != 0 || result.TotalRecordCount == nil || *result.TotalRecordCount != 0 || result.StartIndex == nil || *result.StartIndex != 0 {
				t.Fatal(result, err)
			}
			if strings.HasPrefix(end, "Theme") && result.OwnerId != id {
				t.Fatal(result)
			}
		}
		var theme map[string]json.RawMessage
		if err := json.Unmarshal([]byte(call("GET", prefix+id+"/ThemeMedia", creds.Token, 200)), &theme); err != nil || len(theme) != 3 {
			t.Fatal(theme, err)
		}
	}
	call("GET", "/Items/"+library.ID("missing")+"/Intros", creds.Token, 404)
	call("GET", "/Items/"+id+"/Unknown", creds.Token, 404)
	call("GET", "/Videos/"+id+"/stream", "", 401)
}
