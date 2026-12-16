package invidious

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

type browserDeniedAuthorizer struct{}

func (browserDeniedAuthorizer) Authorize(context.Context, string) (GrantSubject, int) {
	return GrantSubject{}, 401
}
func (browserDeniedAuthorizer) Validate(context.Context, GrantSubject) int { return 401 }

type browserUnusedHistory struct{}

func (browserUnusedHistory) History(context.Context, GrantSubject, string, string, bool, string) ([]string, int) {
	panic("unauthorized account operation")
}

func TestBrowserAccountAdmission(t *testing.T) {
	const origin = "https://arvio.example.test"
	public, _ := url.Parse("https://directfin.example.test")
	a := &Adapter{browserAccountEnabled: true, history: browserUnusedHistory{}, auth: browserDeniedAuthorizer{}, authSlots: make(chan struct{}, 1), public: public, corsOrigins: map[string]struct{}{origin: {}}}
	for _, tc := range []struct {
		path, method, requestOrigin, target, headers, marker, cookie string
		status                                                       int
		cors                                                         bool
	}{
		{"history", "OPTIONS", origin, "DELETE", KeyHeader + ", " + browserAccountHeader + ", x-directfin-catalog", "", "", 204, true},
		{"history/abcdefghijk/progress", "OPTIONS", origin, "PUT", KeyHeader + ", Content-Type, " + browserAccountHeader + ", " + CatalogHeader, "", "", 204, true},
		{"feed", "OPTIONS", origin, "GET", CatalogHeader, "", "", 403, false},
		{"history", "OPTIONS", origin, "GET", KeyHeader + ", " + browserAccountHeader, "", "", 204, true},
		{"history/abcdefghijk/progress", "OPTIONS", origin, "PUT", KeyHeader + ", Content-Type, " + browserAccountHeader, "", "", 204, true},
		{"playlists", "OPTIONS", origin, "POST", KeyHeader + ", Content-Type, " + browserAccountHeader, "", "", 204, true},
		{"history", "OPTIONS", "https://untrusted.test", "GET", KeyHeader, "", "", 403, false},
		{"history", "OPTIONS", origin, "PATCH", KeyHeader, "", "", 403, false},
		{"history", "OPTIONS", origin, "GET", "Authorization", "", "", 403, false},
		{"login", "OPTIONS", origin, "POST", KeyHeader, "", "", 404, false},
		{"history", "GET", "", "", "", "1", "", 403, false},
		{"history", "GET", origin, "", "", "1", "SID=abc", 400, false},
		{"history", "GET", origin, "", "", "", "", 403, true},
		{"history", "GET", origin, "", "", "1", "", 401, true},
		{"history?page=1&page=2", "GET", origin, "", "", "1", "", 400, true},
	} {
		r := httptest.NewRequest(tc.method, browserAccountRoot+tc.path, nil)
		for k, v := range map[string]string{"Origin": tc.requestOrigin, "Access-Control-Request-Method": tc.target, "Access-Control-Request-Headers": tc.headers, browserAccountHeader: tc.marker, "Cookie": tc.cookie, KeyHeader: "invalid"} {
			if v != "" {
				r.Header.Set(k, v)
			}
		}
		w := httptest.NewRecorder()
		a.serveBrowserAccount(w, r)
		if tc.status == 204 && strings.Contains(strings.ToLower(tc.headers), "x-directfin-catalog") && !strings.Contains(w.Header().Get("Access-Control-Allow-Headers"), CatalogHeader) {
			t.Fatal("missing catalog preflight permission")
		}
		if w.Code != tc.status || (w.Header().Get("Access-Control-Allow-Origin") == origin) != tc.cors || w.Header().Get("Access-Control-Allow-Credentials") != "" || w.Header().Get("Set-Cookie") != "" {
			t.Errorf("%+v: status=%d headers=%v", tc, w.Code, w.Header())
		}
	}
	a.browserAccountEnabled = false
	r := httptest.NewRequest(http.MethodOptions, browserAccountRoot+"history", nil)
	r.Header.Set("Origin", origin)
	w := httptest.NewRecorder()
	a.serveBrowserAccount(w, r)
	if w.Code != 404 || w.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Fatal("enabled by default")
	}
}

// Run against the real adapter and shared history dispatch in the repository.
type browserTestAuthorizer struct{}

func (browserTestAuthorizer) Authorize(_ context.Context, key string) (GrantSubject, int) {
	if key != "first" && key != "second" {
		return GrantSubject{}, 401
	}
	id := "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	if key == "second" {
		id = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	}
	return GrantSubject{UserID: id, Revision: 1, Digest: sha256.Sum256([]byte(key))}, 0
}
func (browserTestAuthorizer) Validate(context.Context, GrantSubject) int { return 0 }

type browserTestHistory struct{}

func (browserTestHistory) History(_ context.Context, subject GrantSubject, op, id string, local bool, view string) ([]string, int) {
	if op != "list" || view != "video" {
		return nil, 403
	}
	if subject.UserID == "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa" {
		return []string{"abcdefghijk"}, 0
	}
	if subject.UserID == "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb" {
		return []string{"ABCDEFGHIJK"}, 0
	}
	return nil, 403
}
func TestBrowserAccountSharedHistoryIsolation(t *testing.T) {
	const origin = "https://arvio.example.test"
	public, _ := url.Parse("https://directfin.example.test")
	a := &Adapter{browserAccountEnabled: true, history: browserTestHistory{}, auth: browserTestAuthorizer{}, authSlots: make(chan struct{}, 2), accountSlots: make(chan struct{}, 2), public: public, corsOrigins: map[string]struct{}{origin: {}}}
	for _, tc := range []struct{ key, want string }{{"first", "abcdefghijk"}, {"second", "ABCDEFGHIJK"}} {
		r := httptest.NewRequest(http.MethodGet, browserAccountRoot+"history?page=1&max_results=25", nil)
		r.Header.Set("Origin", origin)
		r.Header.Set(KeyHeader, tc.key)
		r.Header.Set(CatalogHeader, "video")
		r.Header.Set(browserAccountHeader, "1")
		w := httptest.NewRecorder()
		a.serveBrowserAccount(w, r)
		var rows []string
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &rows) != nil || len(rows) != 1 || rows[0] != tc.want {
			t.Fatalf("history isolation failed: status=%d", w.Code)
		}
	}
	r := httptest.NewRequest(http.MethodGet, "/api/v1/auth/history", nil)
	r.Header.Set("Origin", origin)
	r.Header.Set(KeyHeader, "first")
	r.Header.Set(browserAccountHeader, "1")
	subject, _ := a.authorize(r)
	w := httptest.NewRecorder()
	a.serveHistory(w, r, subject)
	if w.Code != 403 {
		t.Fatalf("native cross-origin admitted: %d", w.Code)
	}
	r.Header.Del("Origin")
	w = httptest.NewRecorder()
	a.serveHistory(w, r, subject)
	if w.Code != 401 {
		t.Fatalf("native SID bypass: %d", w.Code)
	}
}
