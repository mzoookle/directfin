package invidious

import (
	"context"
	"directfin/internal/invidiousaccount"
	"directfin/internal/library"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type subscriptionFake struct {
	historyFake
	rows   []invidiousaccount.Subscription
	status int
}

func (f *subscriptionFake) Subscriptions(_ context.Context, _ GrantSubject, op string, row invidiousaccount.Subscription, local bool) ([]invidiousaccount.Subscription, int) {
	if f.status != 0 {
		return nil, f.status
	}
	switch op {
	case "add":
		for _, v := range f.rows {
			if v.AuthorID == row.AuthorID {
				return nil, 0
			}
		}
		f.rows = append(f.rows, row)
	case "delete":
		for i, v := range f.rows {
			if v.AuthorID == row.AuthorID {
				f.rows = append(f.rows[:i], f.rows[i+1:]...)
				break
			}
		}
	case "list":
		return f.rows, 0
	}
	return nil, 0
}
func TestSubscriptionRoutes(t *testing.T) {
	const id = "UCabcdefghijklmnopqrstuv"
	calls := 0
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.URL.Path != "/api/v1/channels/"+id || r.Method != "GET" || r.Header.Get(KeyHeader) != "" || r.Header.Get("Cookie") != "" || r.Header.Get("Authorization") != "" {
			t.Errorf("unexpected upstream request %s", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(invidiousaccount.Subscription{Author: "Artist", AuthorID: id})
	}))
	defer upstream.Close()
	auth := &localTestAuth{fakeAuthorizer: fakeAuthorizer{key: "private-key", revision: 1}}
	a, err := NewMultiuser(Config{Upstream: upstream.URL, PublicURL: "https://directfin.example", AuthMode: "multiuser", GrantSecret: strings.Repeat("ab", 32)}, auth)
	if err != nil {
		t.Fatal(err)
	}
	f := &subscriptionFake{}
	if err = a.EnableHistory(f); err != nil {
		t.Fatal(err)
	}
	// The existing fake authorizer also implements local music authorization.
	store := &library.Store{}
	store.Store(&library.Index{Music: &library.Music{Artists: map[string]*library.Artist{"artist": {ID: "artist", Name: "Local artist"}}}})
	if err = a.EnableLocalMusic(store); err != nil {
		t.Fatal(err)
	}
	req := func(method, path, cookie, origin, body string, want int) *httptest.ResponseRecorder {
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
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		}
		w := httptest.NewRecorder()
		a.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s %s: %d want %d: %s", method, path, w.Code, want, w.Body.String())
		}
		return w
	}
	root := subscriptionsRoot
	req("GET", root, "", "", "", 401)
	login := req("POST", "/login?type=invidious", "", "", "email=directfin&password=private-key", 302)
	cookie := "SID=" + login.Result().Cookies()[0].Value
	req("GET", root, cookie, "", "", 200)
	req("POST", root+"/"+id, cookie, "https://evil.example", "", 403)
	req("POST", root+"/"+id+"?page=2", cookie, "", "", 400)
	req("POST", root+"/"+id, cookie, "", "bad", 400)
	req("POST", root+"/invalid", cookie, "", "", 400)
	req("POST", root+"/"+id+"?local=true", cookie, "", "", 204)
	auth.localStatus = 403
	req("POST", root+"/"+LocalArtistID("artist"), cookie, "", "", 403)
	auth.localStatus = 0
	req("POST", root+"/"+LocalArtistID("artist"), cookie, "", "", 204)
	w := req("GET", root+"?local=true", cookie, "", "", 200)
	var rows []invidiousaccount.Subscription
	if json.Unmarshal(w.Body.Bytes(), &rows) != nil || len(rows) != 2 || rows[0].Author != "Artist" || rows[1].Author != "Local artist" {
		t.Fatal(w.Body.String())
	}
	req("DELETE", root+"/"+id, cookie, "", "", 204)
	req("DELETE", root+"/"+id, cookie, "", "", 204)
	req("GET", "/api/v1/auth/feed", cookie, "", "", 200)
	if calls != 1 {
		t.Fatalf("unexpected upstream calls %d", calls)
	}
	auth.revision++
	req("GET", root, cookie, "", "", 401)
}
