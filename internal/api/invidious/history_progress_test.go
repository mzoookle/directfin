package invidious

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"directfin/internal/invidiousaccount"
)

type progressFake struct {
	historyFake
	progressCalls int
	op            string
	input         invidiousaccount.Progress
	status        int
}

func (f *progressFake) Progress(_ context.Context, _ GrantSubject, op, id string, p invidiousaccount.Progress) (invidiousaccount.Progress, int) {
	f.progressCalls++
	f.op = op
	f.input = p
	if f.status != 0 {
		return invidiousaccount.Progress{}, f.status
	}
	if op == "progress-start" {
		return invidiousaccount.Progress{Lease: strings.Repeat("a", 32), PositionMS: 12000, DurationMS: 30000}, 0
	}
	return invidiousaccount.Progress{PositionMS: 12000, DurationMS: 30000}, 0
}
func TestHistoryProgressAuthenticatedRoutes(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("account request escaped upstream: %s", r.URL.Path)
		http.NotFound(w, r)
	}))
	defer upstream.Close()
	auth := &fakeAuthorizer{key: "private-key", revision: 1}
	a, err := NewMultiuser(Config{Upstream: upstream.URL, PublicURL: "https://directfin.example", AuthMode: "multiuser", GrantSecret: strings.Repeat("ab", 32)}, auth)
	if err != nil {
		t.Fatal(err)
	}
	f := &progressFake{}
	if err = a.EnableHistory(f); err != nil {
		t.Fatal(err)
	}
	req := func(method, path, key, cookie, origin, contentType, body string, want int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		if key != "" {
			r.Header.Set(KeyHeader, key)
		}
		if cookie != "" {
			r.Header.Set("Cookie", cookie)
		}
		if origin != "" {
			r.Header.Set("Origin", origin)
		}
		if contentType != "" {
			r.Header.Set("Content-Type", contentType)
		}
		w := httptest.NewRecorder()
		a.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s %s: status %d want %d: %s", method, path, w.Code, want, w.Body.String())
		}
		return w
	}
	path := "/api/v1/auth/history/abcdefghijk/progress"
	req("GET", path, auth.key, "", "", "", "", 401)
	form := url.Values{"email": {"directfin"}, "password": {auth.key}}.Encode()
	login := req("POST", "/login?type=invidious", auth.key, "", "", "application/x-www-form-urlencoded", form, 302)
	cookies := login.Result().Cookies()
	if len(cookies) != 1 {
		t.Fatal("missing session")
	}
	cookie := "SID=" + cookies[0].Value
	req("GET", path, "", cookie, "", "", "", 401)
	req("GET", path, auth.key, cookie, "https://evil.example", "", "", 403)
	req("GET", path+"?page=1", auth.key, cookie, "", "", "", 400)
	req("POST", "/api/v1/auth/history/df12345678B/progress", auth.key, cookie, "", "", "", 400)
	req("PUT", path, auth.key, cookie, "", "application/json", `{"positionMs":0}`, 400)
	if f.progressCalls != 0 {
		t.Fatal("unauthorized or invalid request reached backend")
	}
	w := req("GET", path, auth.key, cookie, "", "", "", 200)
	if f.op != "progress-get" || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("read route")
	}
	w = req("POST", path, auth.key, cookie, "", "", "", 200)
	var result invidiousaccount.Progress
	if f.op != "progress-start" || json.Unmarshal(w.Body.Bytes(), &result) != nil || result.Lease != strings.Repeat("a", 32) {
		t.Fatal("start response", w.Body.String())
	}
	body := `{"positionMs":18000,"durationMs":30000,"lease":"` + result.Lease + `","sequence":1}`
	req("PUT", path, auth.key, cookie, "", "application/json", body, 204)
	if f.op != "progress-put" || f.input.PositionMS != 18000 || f.input.Sequence != 1 {
		t.Fatal("checkpoint request", f.input)
	}
	req("PUT", path, auth.key, cookie, "", "application/json", strings.Replace(body, "18000", "31000", 1), 400)
	req("PUT", path, auth.key, cookie, "", "application/json", body+" {}", 400)
	f.status = 409
	req("PUT", path, auth.key, cookie, "", "application/json", body, 409)
	auth.revision++
	req("GET", path, auth.key, cookie, "", "", "", 401)
}
