package server

import (
	"directfin/internal/config"
	"directfin/internal/library"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestClientAuthCompatibility(t *testing.T) {
	c := config.Config{Jellyfin: true, Emby: true, EmbyPublicUser: true, Username: "media", Password: "long-password", TokenSecret: strings.Repeat("a", 32), ServerID: "directfin"}
	store := &library.Store{}
	store.Store(&library.Index{Items: map[string]*library.Item{}})
	m := newMonitor(c, store)
	em := protocolListener(m, "emby")
	call := func(h http.Handler, method, path, body, token string, status int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Header.Set("Authorization", `MediaBrowser Client="Findroid", Device="test", DeviceId="test-id", Version="1.2.1", Token="`+token+`"`)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("%s %s: got %d want %d", method, path, w.Code, status)
		}
		return w
	}
	require := func(obj map[string]any, fields string) {
		t.Helper()
		for _, k := range strings.Fields(fields) {
			if v, ok := obj[k]; !ok || v == nil {
				t.Fatalf("missing required field %s", k)
			}
		}
	}
	for _, h := range []http.Handler{m, em} {
		call(h, "POST", "/Users/AuthenticateByName", `{"Username":"media","Pw":"wrong"}`, "", 401)
		w := call(h, "POST", "/Users/AuthenticateByName", `{"Username":"media","Pw":"long-password"}`, "", 200)
		var a struct {
			User        map[string]any
			SessionInfo map[string]any
			AccessToken string
			ServerId    string
		}
		if err := json.Unmarshal(w.Body.Bytes(), &a); err != nil {
			t.Fatal(err)
		}
		if a.AccessToken == "" || a.ServerId == "" {
			t.Fatal("missing authentication result")
		}
		require(a.SessionInfo, "Id UserId PlayableMediaTypes SupportedCommands LastActivityDate LastPlaybackCheckIn IsActive SupportsMediaControl SupportsRemoteControl HasCustomDeviceName")
		for _, k := range []string{"LastActivityDate", "LastPlaybackCheckIn"} {
			if _, err := time.Parse(time.RFC3339Nano, a.SessionInfo[k].(string)); err != nil {
				t.Fatal(err)
			}
		}
		policy := a.User["Policy"].(map[string]any)
		require(policy, "IsAdministrator IsHidden IsDisabled EnableUserPreferenceAccess EnableRemoteControlOfOtherUsers EnableSharedDeviceControl EnableRemoteAccess EnableLiveTvManagement EnableLiveTvAccess EnableMediaPlayback EnableAudioPlaybackTranscoding EnableVideoPlaybackTranscoding EnablePlaybackRemuxing ForceRemoteSourceTranscoding EnableContentDeletion EnableContentDownloading EnableSyncTranscoding EnableMediaConversion EnableAllDevices EnableAllChannels EnableAllFolders InvalidLoginAttemptCount LoginAttemptsBeforeLockout MaxActiveSessions EnablePublicSharing RemoteClientBitrateLimit AuthenticationProviderId PasswordResetProviderId SyncPlayAccess")
		for _, k := range []string{"IsAdministrator", "EnableVideoPlaybackTranscoding", "EnableAudioPlaybackTranscoding", "EnablePlaybackRemuxing", "EnableContentDeletion"} {
			if policy[k] != false {
				t.Fatalf("unexpected permission %s", k)
			}
		}
		require(a.User["Configuration"].(map[string]any), "PlayDefaultAudioTrack DisplayMissingEpisodes GroupedFolders SubtitleMode DisplayCollectionsView EnableLocalPassword OrderedViews LatestItemsExcludes MyMediaExcludes HidePlayedInLatest RememberAudioSelections RememberSubtitleSelections EnableNextEpisodeAutoPlay")
		call(h, "GET", "/Users/Me", "", a.AccessToken, 200)
		call(h, "GET", "/Items", "", "", 401)
	}
	if w := call(m, "GET", "/Users/Public", "", "", 200); strings.TrimSpace(w.Body.String()) != "[]" {
		t.Fatal("Jellyfin public users exposed")
	}
	for _, path := range []string{"/Users/Public", "/emby/Users/Public"} {
		w := call(em, "GET", path, "", "", 200)
		var users []map[string]any
		if err := json.Unmarshal(w.Body.Bytes(), &users); err != nil || len(users) != 1 || users[0]["Name"] != "media" || users[0]["HasPassword"] != true {
			t.Fatal("invalid Emby public user response")
		}
		if _, ok := users[0]["Policy"]; ok {
			t.Fatal("public policy leaked")
		}
		if strings.Contains(w.Body.String(), c.Password) || strings.Contains(w.Body.String(), c.TokenSecret) {
			t.Fatal("secret leaked")
		}
	}
	c.EmbyPublicUser = false
	em = protocolListener(newMonitor(c, store), "emby")
	if w := call(em, "GET", "/Users/Public", "", "", 200); strings.TrimSpace(w.Body.String()) != "[]" {
		t.Fatal("Emby public users exposed by default")
	}
}
