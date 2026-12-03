package server

import (
	"crypto/hmac"
	"crypto/sha256"
	"directfin/internal/config"
	"directfin/internal/library"
	"encoding/hex"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAPIEnablementAndLegacyIdentity(t *testing.T) {
	c := config.Config{Jellyfin: true, Username: "media", Password: "test-password", TokenSecret: strings.Repeat("a", 32), ServerID: "directfin", MetricsToken: strings.Repeat("b", 32)}
	store := &library.Store{}
	store.Store(&library.Index{Items: map[string]*library.Item{}})
	req := func(enabled bool, method, path, body, token string, want int) *httptest.ResponseRecorder {
		t.Helper()
		c.Jellyfin = enabled
		m := newMonitor(c, store)
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		m.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s %s enabled=%v: %d != %d", method, path, enabled, w.Code, want)
		}
		return w
	}
	for _, p := range []string{"/System/Info/Public", "/jellyfin/System/Info/Public", "/Items", "/Videos/a/stream"} {
		req(false, "GET", p, "", "", 404)
	}
	req(false, "POST", "/Users/AuthenticateByName", `{}`, "", 404)
	req(false, "OPTIONS", "/Items", "", "", 404)
	req(false, "GET", "/healthz", "", "", 200)
	req(false, "GET", "/readyz", "", "", 200)
	req(false, "GET", "/metrics", "", c.MetricsToken, 200)
	w := req(true, "GET", "/System/Info/Public", "", "", 200)
	if !strings.Contains(w.Body.String(), `"ServerName":"Directfin"`) || !strings.Contains(w.Body.String(), `"ProductName":"Jellyfin Server"`) {
		t.Fatal(w.Body.String())
	}
	req(true, "GET", "/jellyfin/System/Info/Public", "", "", 200)
	hash := sha256.Sum256([]byte(c.ServerID))
	sid := hex.EncodeToString(hash[:16])
	mac := hmac.New(sha256.New, []byte(c.TokenSecret))
	mac.Write([]byte(c.Username + "\x00" + c.Password + "\x00" + sid))
	token := hex.EncodeToString(mac.Sum(nil))
	w = req(true, "POST", "/Users/AuthenticateByName", `{"Username":"media","Pw":"test-password"}`, "", 200)
	var login struct{ AccessToken, ServerId string }
	if e := json.Unmarshal(w.Body.Bytes(), &login); e != nil || login.AccessToken != token || login.ServerId != sid {
		t.Fatal("legacy identity/token changed")
	}
	req(true, "GET", "/Items", "", token, 200)
}
