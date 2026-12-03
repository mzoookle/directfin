package server

import (
	"directfin/internal/auth"
	"directfin/internal/config"
	"directfin/internal/library"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestHomeScreenCompatibility(t *testing.T) {
	c := config.Config{Jellyfin: true, Emby: true, Username: "media", Password: "test-password", TokenSecret: strings.Repeat("a", 32), ServerID: "directfin"}
	store := &library.Store{}
	store.Store(&library.Index{Items: map[string]*library.Item{}})
	m := newMonitor(c, store)
	creds := auth.New(c.Username, c.Password, c.TokenSecret, library.ID(c.ServerID))
	dashed := creds.UserID[:8] + "-" + creds.UserID[8:12] + "-" + creds.UserID[12:16] + "-" + creds.UserID[16:20] + "-" + creds.UserID[20:]
	other := strings.Repeat("0", 32)
	for _, h := range []http.Handler{m, protocolListener(m, "emby")} {
		request := func(method, path, token string, code int) *httptest.ResponseRecorder {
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
			return w
		}
		for _, p := range []string{"/Items/Suggestions", "/UserItems/Resume", "/Items/Resume", "/Shows/NextUp", "/Users/" + creds.UserID + "/Suggestions", "/Users/" + creds.UserID + "/Items/Resume"} {
			w := request("GET", p+"?UserId="+creds.UserID, creds.Token, 200)
			var result struct {
				Items                        []json.RawMessage
				TotalRecordCount, StartIndex *int
			}
			if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil || result.Items == nil || len(result.Items) != 0 || result.TotalRecordCount == nil || *result.TotalRecordCount != 0 || result.StartIndex == nil || *result.StartIndex != 0 {
				t.Fatal(w.Body.String())
			}
			for _, id := range []string{dashed, strings.ToUpper(dashed), strings.ToUpper(creds.UserID)} {
				request("GET", p+"?userId="+id, creds.Token, 200)
			}
			request("GET", p, creds.Token, 200)
			request("GET", p+"?UserId="+other, creds.Token, 403)
			request("GET", p+"?UserId=-"+creds.UserID, creds.Token, 403)
			request("GET", p+"?UserId="+dashed[:8]+"_"+dashed[9:], creds.Token, 403)
			request("GET", p+"?UserId="+dashed, "", 401)
			request("GET", p, "", 401)
			request("GET", p+"?UserId=wrong", creds.Token, 403)
			request("POST", p, creds.Token, 405)
		}
		request("GET", "/Users/"+dashed+"/Items/Resume", creds.Token, 200)
		request("GET", "/Users/"+dashed+"/Suggestions", creds.Token, 200)
		request("GET", "/Users/"+dashed+"/Views", creds.Token, 200)
		request("GET", "/Users/"+dashed+"/Items", creds.Token, 200)
		request("GET", "/Users/"+other+"/Views", creds.Token, 403)
		request("GET", "/Users/wrong/Items/Resume", creds.Token, 403)
		request("GET", "/Users/wrong/Suggestions", creds.Token, 403)
		request("GET", "/Items/UnknownRoute", creds.Token, 404)
		request("GET", "/Items", "", 401)
		w := request("GET", "/web/index.html", "", 404)
		if !strings.Contains(w.Body.String(), "does not host") {
			t.Fatal(w.Body.String())
		}
	}
}
