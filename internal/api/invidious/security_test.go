package invidious

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/sha256"
	"directfin/internal/library"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func grantToken(t *testing.T, raw, param string) string {
	t.Helper()
	u, err := url.Parse(raw)
	if err != nil || u.Query().Get(param) == "" {
		t.Fatal("missing playback grant", err)
	}
	return u.Query().Get(param)
}

func TestPlaybackGrantAudience(t *testing.T) {
	auth := &fakeAuthorizer{key: "account-key", revision: 1}
	c := Config{Upstream: "http://upstream:3000", PublicURL: "https://directfin.example", AuthMode: "multiuser", GrantSecret: strings.Repeat("ab", 32)}
	newAdapter := func(c Config) *Adapter {
		t.Helper()
		a, e := NewMultiuser(c, auth)
		if e != nil {
			t.Fatal(e)
		}
		return a
	}
	a := newAdapter(c)
	subject, _ := auth.Authorize(context.Background(), auth.key)
	media, err := a.sealMedia(&url.URL{Path: "/videoplayback", RawQuery: "sig=example"}, subject)
	if err != nil {
		t.Fatal(err)
	}
	local, err := a.sealLocal(&library.Track{ID: "track-id", Size: 123, Modified: 123}, subject)
	if err != nil {
		t.Fatal(err)
	}
	mediaToken, localToken := grantToken(t, media, "df"), grantToken(t, local, "dfl")
	sid, err := a.sealHistorySession(subject)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name    string
		config  Config
		allowed bool
	}{
		{"same configured origins", c, true},
		{"different public host", Config{Upstream: c.Upstream, PublicURL: "https://other.example", AuthMode: c.AuthMode, GrantSecret: c.GrantSecret}, false},
		{"different upstream", Config{Upstream: "http://other:3000", PublicURL: c.PublicURL, AuthMode: c.AuthMode, GrantSecret: c.GrantSecret}, false},
		{"different public scheme", Config{Upstream: c.Upstream, PublicURL: "http://directfin.example", AuthMode: c.AuthMode, GrantSecret: c.GrantSecret}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := newAdapter(tc.config)
			if _, _, err := b.openMedia(mediaToken); (err == nil) != tc.allowed {
				t.Fatal("remote grant audience", err)
			}
			if _, err := b.openLocal(localToken); (err == nil) != tc.allowed {
				t.Fatal("local grant audience", err)
			}
			if _, _, err := b.openMedia(localToken); err == nil {
				t.Fatal("local grant accepted as remote")
			}
			if _, err := b.openLocal(mediaToken); err == nil {
				t.Fatal("remote grant accepted as local")
			}
			r := httptest.NewRequest("GET", "/api/v1/auth/history", nil)
			r.AddCookie(&http.Cookie{Name: "SID", Value: sid})
			if b.validHistorySession(r, subject) != (tc.config.PublicURL == c.PublicURL) {
				t.Fatal("account cookie origin behavior changed")
			}
		})
	}
	// A pre-upgrade media grant with valid ciphertext and an unexpired lifetime
	// must not bypass the new audience binding.
	raw, _ := json.Marshal(mediaGrant{Path: "/videoplayback", Query: "sig=example", Expires: time.Now().Add(time.Hour).Unix(), Subject: subject})
	nonce := make([]byte, a.grants.NonceSize())
	old := base64.RawURLEncoding.EncodeToString(a.grants.Seal(nonce, nonce, raw, []byte("directfin-media-v1")))
	if _, _, err = a.openMedia(old); err == nil {
		t.Fatal("legacy remote grant accepted")
	}
}

func TestPreviewGrantKeyIsolation(t *testing.T) {
	c := Config{Upstream: "http://upstream:3000", PublicURL: "https://directfin.example", Key: testKey}
	a, e := New(c)
	if e != nil {
		t.Fatal(e)
	}
	b, e := New(c)
	if e != nil {
		t.Fatal(e)
	}
	raw, e := a.sealMedia(&url.URL{Path: "/videoplayback", RawQuery: "sig=example"}, GrantSubject{})
	if e != nil {
		t.Fatal(e)
	}
	token := grantToken(t, raw, "df")
	if _, _, err := a.openMedia(token); err != nil {
		t.Fatal(err)
	}
	if _, _, err := b.openMedia(token); err == nil {
		t.Fatal("preview grants shared between processes")
	}
	// The old derivation from the client-visible preview key cannot create a
	// valid grant even with the new, publicly known audience information.
	oldKey := sha256.Sum256([]byte("directfin-invidious-media-v1\x00" + testKey))
	block, e := aes.NewCipher(oldKey[:])
	if e != nil {
		t.Fatal(e)
	}
	oldAEAD, e := cipher.NewGCM(block)
	if e != nil {
		t.Fatal(e)
	}
	payload, _ := json.Marshal(mediaGrant{Path: "/videoplayback", Query: "sig=example", Expires: time.Now().Add(time.Hour).Unix()})
	nonce := make([]byte, oldAEAD.NonceSize())
	forged := base64.RawURLEncoding.EncodeToString(oldAEAD.Seal(nonce, nonce, payload, a.playbackAAD("directfin-media-v2")))
	if _, _, err := a.openMedia(forged); err == nil {
		t.Fatal("preview test key still permits grant signing")
	}
}

func TestRemoteMetadataIdentityAndReservedRoutes(t *testing.T) {
	var calls atomic.Int32
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		id := strings.TrimPrefix(r.URL.Path, "/api/v1/videos/")
		if id == "abcdefghij2" {
			fmt.Fprint(w, `{"formatStreams":[{"url":"/videoplayback?sig=example"}]}`)
			return
		}
		if id == "abcdefghij3" {
			id = videoID
		}
		fmt.Fprintf(w, `{"videoId":%q,"formatStreams":[{"url":"/videoplayback?sig=example"}]}`, id)
	}))
	defer up.Close()
	a, e := New(Config{Upstream: up.URL, PublicURL: "https://directfin.example", Key: testKey})
	if e != nil {
		t.Fatal(e)
	}
	for _, tc := range []struct {
		path   string
		status int
	}{
		{"/api/v1/videos/" + videoID, 200},
		{"/api/v1/videos/abcdefghij2", 502},
		{"/api/v1/videos/abcdefghij3", 502},
	} {
		w := previewRequest(a, "GET", tc.path, testKey, "")
		if w.Code != tc.status {
			t.Fatal(tc.path, w.Code, w.Body.String())
		}
		if tc.status != 200 && strings.Contains(w.Body.String(), "videoplayback") {
			t.Fatal("invalid metadata issued playback URL")
		}
	}
	before := calls.Load()
	for _, tc := range []struct {
		path   string
		status int
	}{
		{"/api/v1/playlists/VL" + LocalAlbumID("private-album"), 404},
		{"/api/v1/playlists/VLIVPLdf" + strings.Repeat("a", 32), 404},
		{"/ggpht/dfcatalog_" + strings.Repeat("a", 64), 404},
		{"/ggpht/dfcatalog_invalid", 404},
		{"/videoplayback?df=%ZZ", 400},
		{"/videoplayback?df=" + strings.Repeat("x", 17001), 400},
	} {
		w := previewRequest(a, "GET", tc.path, testKey, "")
		if w.Code != tc.status {
			t.Fatal(tc.path[:min(100, len(tc.path))], w.Code)
		}
	}
	if calls.Load() != before {
		t.Fatal("reserved routes or invalid media requests reached upstream")
	}
}
