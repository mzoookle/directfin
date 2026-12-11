package mediabrowser

import (
	"directfin/internal/auth"
	"directfin/internal/identity"
	"directfin/internal/library"
	"directfin/internal/streaming"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

type M = map[string]any
type Adapter struct {
	Debug                     bool
	PublicUser, PublicArtwork bool
	SignedSourceIDs           bool
	ProductName, Version      string
	SharedLimiter             *auth.Limiter
	Store                     *library.Store
	Credentials               auth.Credentials
	Origin                    string
	Limiter                   auth.Limiter
	multiuser                 *identity.Service
	videoViews                *library.VideoViewCache
	tokenOnly                 bool
	playbackGrants            *identity.PlaybackGrants
	issuePlaybackGrant        func(item, source string) (string, error)
}

func num(s string) int { n, _ := strconv.Atoi(s); return n }
func (s *Adapter) dto(x *library.Index, i *library.Item) M {
	m := M{"Id": i.ID, "Name": i.Name, "Type": i.Type, "ServerId": s.Credentials.ServerID, "IsFolder": len(i.Files) == 0, "ProviderIds": i.Providers, "ImageTags": M{}, "BackdropImageTags": []string{}, "UserData": M{"Played": false, "PlaybackPositionTicks": 0, "IsFavorite": false, "PlayCount": 0, "Key": i.ID, "ItemId": i.ID}}
	if i.Parent != "" {
		m["ParentId"] = i.Parent
	}
	if i.Year > 0 {
		m["ProductionYear"] = i.Year
	}
	if i.Primary != "" {
		m["ImageTags"] = M{"Primary": library.ID(i.Primary)}
	}
	if i.Backdrop != "" {
		m["BackdropImageTags"] = []string{library.ID(i.Backdrop)}
	}
	if i.Type == "CollectionFolder" {
		m["CollectionType"] = i.Path
	}
	if i.Series != "" {
		m["SeriesId"] = i.Series
		m["SeriesName"] = x.Items[i.Series].Name
		if series := x.Items[i.Series]; series.Primary != "" {
			m["SeriesPrimaryImageTag"] = library.ID(series.Primary)
		}
	}
	if i.Season != "" {
		m["SeasonId"] = i.Season
		m["ParentIndexNumber"] = i.SeasonNumber
		m["SeasonName"] = x.Items[i.Season].Name
	}
	if i.Type == "Episode" || i.Type == "Season" {
		m["IndexNumber"] = i.Number
	}
	if len(i.Files) > 0 {
		m["MediaType"] = "Video"
		m["LocationType"] = "File"
		m["MediaSources"] = s.sources(i)
		m["MediaSourceCount"] = len(i.Files)
		m["Container"] = strings.TrimPrefix(filepath.Ext(i.Files[0]), ".")
	}
	return m
}
func (s *Adapter) sources(i *library.Item) []M {
	a := []M{}
	for _, p := range i.Files {
		sid := library.ID(p)
		m := M{"Id": sid, "Name": filepath.Base(p), "Protocol": "File", "Type": "Default", "Container": strings.TrimPrefix(strings.ToLower(filepath.Ext(p)), "."), "SupportsDirectPlay": true, "SupportsDirectStream": true, "SupportsTranscoding": false, "IsRemote": false, "MediaStreams": []M{}, "DirectStreamUrl": "/Videos/" + i.ID + "/stream?MediaSourceId=" + sid + "&Static=true"}
		// Required MediaSourceInfo flags; no invented codec or duration data.
		for _, key := range []string{"ReadAtNativeFramerate", "IgnoreDts", "IgnoreIndex", "GenPtsInput", "IsInfiniteStream", "RequiresOpening", "RequiresClosing", "RequiresLooping", "SupportsProbing", "HasSegments"} {
			m[key] = false
		}
		m["TranscodingSubProtocol"] = "http"
		if s.ProductName == "Emby Server" {
			m["DirectStreamUrl"] = "/emby" + m["DirectStreamUrl"].(string)
			m["AddApiKeyToDirectStreamUrl"] = true
		}
		if size, ok := i.Sizes[p]; ok {
			m["Size"] = size
		}
		a = append(a, m)
	}
	return a
}
func write(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(v)
}
func (s *Adapter) user() M {
	policy := M{
		"IsAdministrator": false, "IsHidden": !s.PublicUser, "IsDisabled": false,
		"EnableCollectionManagement": false, "EnableSubtitleManagement": false, "EnableLyricManagement": false,
		"EnableUserPreferenceAccess": false, "EnableRemoteControlOfOtherUsers": false, "EnableSharedDeviceControl": false,
		"EnableRemoteAccess": true, "EnableLiveTvManagement": false, "EnableLiveTvAccess": false,
		"EnableMediaPlayback": true, "EnableAudioPlaybackTranscoding": false, "EnableVideoPlaybackTranscoding": false,
		"EnablePlaybackRemuxing": false, "ForceRemoteSourceTranscoding": false, "EnableContentDeletion": false,
		"EnableContentDownloading": false, "EnableSyncTranscoding": false, "EnableMediaConversion": false,
		"EnableAllDevices": true, "EnableAllChannels": false, "EnableAllFolders": true,
		"InvalidLoginAttemptCount": 0, "LoginAttemptsBeforeLockout": 0, "MaxActiveSessions": 0,
		"EnablePublicSharing": false, "RemoteClientBitrateLimit": 0,
		"AuthenticationProviderId": "Directfin", "PasswordResetProviderId": "Directfin", "SyncPlayAccess": "None",
	}
	configuration := M{
		"PlayDefaultAudioTrack": true, "DisplayMissingEpisodes": false, "GroupedFolders": []string{},
		"SubtitleMode": "Default", "DisplayCollectionsView": false, "EnableLocalPassword": false,
		"OrderedViews": []string{}, "LatestItemsExcludes": []string{}, "MyMediaExcludes": []string{},
		"HidePlayedInLatest": false, "RememberAudioSelections": false, "RememberSubtitleSelections": false,
		"EnableNextEpisodeAutoPlay": true,
	}
	return M{"Id": s.Credentials.UserID, "Name": s.Credentials.Username, "HasPassword": true, "HasConfiguredPassword": true, "HasConfiguredEasyPassword": false, "EnableAutoLogin": false, "ServerId": s.Credentials.ServerID, "ServerName": "Directfin", "Policy": policy, "Configuration": configuration}
}

// A stateless compatibility response, not a stored or remotely controllable session.
func (s *Adapter) session() M {
	now := time.Now().UTC().Format(time.RFC3339Nano)
	return M{"Id": library.ID(s.Credentials.ServerID + ":" + s.Credentials.UserID + ":session"), "UserId": s.Credentials.UserID, "UserName": s.Credentials.Username, "ServerId": s.Credentials.ServerID, "PlayableMediaTypes": []string{"Video"}, "SupportedCommands": []string{}, "LastActivityDate": now, "LastPlaybackCheckIn": "0001-01-01T00:00:00Z", "IsActive": true, "SupportsMediaControl": false, "SupportsRemoteControl": false, "HasCustomDeviceName": false}
}

var tokenRE = regexp.MustCompile(`(?i)\bToken="?([^",\s]+)`)

// Only explicitly recognized token carriers are accepted. Never log values.
func requestToken(r *http.Request) (string, string) {
	for _, name := range []string{"X-Emby-Token", "X-MediaBrowser-Token"} {
		if t := r.Header.Get(name); t != "" {
			return t, "header:" + name
		}
	}
	for _, name := range []string{"api_key", "ApiKey", "X-Emby-Token", "X-MediaBrowser-Token"} {
		if t := query(r, name); t != "" {
			return t, "query:" + name
		}
	}
	for _, h := range []string{"Authorization", "X-Emby-Authorization"} {
		v := r.Header.Get(h)
		if m := tokenRE.FindStringSubmatch(v); m != nil {
			return m[1], "header:" + h
		}
		if len(v) > 7 && eq(v[:7], "Bearer ") {
			return v[7:], "header:" + h
		}
	}
	return "", "none"
}
func eq(a, b string) bool { return strings.EqualFold(a, b) }

// Accept compact and standard dashed UUIDs, without changing the stored ID.
func canonicalID(id string) string {
	if len(id) == 36 {
		if id[8] != '-' || id[13] != '-' || id[18] != '-' || id[23] != '-' {
			return ""
		}
		id = id[:8] + id[9:13] + id[14:18] + id[19:23] + id[24:]
	}
	if len(id) != 32 {
		return ""
	}
	for _, c := range id {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F') {
			return ""
		}
	}
	return strings.ToLower(id)
}

// Normalize valid UUIDs on lookup, leaving other inputs unmatched.
func normalizeID(id string) string {
	if canonical := canonicalID(id); canonical != "" {
		return canonical
	}
	return id
}
func containsID(list, id string) bool {
	for _, v := range strings.Split(list, ",") {
		if normalizeID(strings.TrimSpace(v)) == id {
			return true
		}
	}
	return false
}

func (s *Adapter) requireUser(w http.ResponseWriter, id, source string) bool {
	canonical := canonicalID(id)
	if canonical != "" && canonical == s.Credentials.UserID {
		return true
	}
	if s.Debug {
		reason := "user_id_mismatch"
		if canonical == "" {
			reason = "invalid_user_id_format"
		}
		slog.Debug("user authorization rejected", "protocol", s.info()["ProductName"], "reason", reason, "source", source)
	}
	http.Error(w, "Forbidden", http.StatusForbidden)
	return false
}

func query(r *http.Request, k string) string {
	return queryValues(r.URL.Query(), k)
}
func queryValues(q url.Values, k string) string {
	if v := q.Get(k); v != "" {
		return v
	}
	for a, v := range q {
		if eq(a, k) && len(v) > 0 {
			return v[0]
		}
	}
	return ""
}
func contains(list, value string) bool {
	for _, v := range strings.Split(list, ",") {
		if eq(strings.TrimSpace(v), value) {
			return true
		}
	}
	return false
}
func descendant(x *library.Index, i *library.Item, p string) bool {
	for i != nil && i.Parent != "" {
		if i.Parent == p {
			return true
		}
		i = x.Items[i.Parent]
	}
	return false
}
func (s *Adapter) listing(w http.ResponseWriter, r *http.Request, x *library.Index, views bool) {
	q := r.URL.Query()
	get := func(k string) string { return queryValues(q, k) }
	a := []*library.Item{}
	if views {
		a = append(a, x.Views...)
	} else {
		p := normalizeID(get("ParentId"))
		types := get("IncludeItemTypes")
		search := strings.ToLower(get("SearchTerm"))
		for _, i := range x.Items {
			if i.Type == "CollectionFolder" {
				continue
			}
			if p != "" && i.Parent != p && !(eq(get("Recursive"), "true") && descendant(x, i, p)) && !(i.Type == "Episode" && i.Series == p && contains(types, "Episode")) {
				continue
			}
			if z := get("SeriesId"); z != "" && i.Series != normalizeID(z) {
				continue
			}
			if z := get("SeasonId"); z != "" && i.Season != normalizeID(z) {
				continue
			}
			if z := get("ParentIndexNumber"); z != "" && (i.Type != "Episode" || strconv.Itoa(i.SeasonNumber) != z) {
				continue
			}
			if z := get("IndexNumber"); z != "" && strconv.Itoa(i.Number) != z {
				continue
			}
			if types != "" && !contains(types, i.Type) {
				continue
			}
			if z := get("Ids"); z != "" && !containsID(z, i.ID) {
				continue
			}
			if z := get("ExcludeItemTypes"); z != "" && contains(z, i.Type) {
				continue
			}
			if search != "" && !strings.Contains(strings.ToLower(i.Name), search) {
				continue
			}
			if z := get("Years"); z != "" && !contains(z, strconv.Itoa(i.Year)) {
				continue
			}
			if z := get("AnyProviderIdEquals"); z != "" {
				ok := false
				for k, v := range i.Providers {
					if contains(z, k+"."+v) || contains(z, k+":"+v) {
						ok = true
					}
				}
				if !ok {
					continue
				}
			}
			a = append(a, i)
		}
	}
	sort.Slice(a, func(j, k int) bool {
		if a[j].SeasonNumber != a[k].SeasonNumber {
			return a[j].SeasonNumber < a[k].SeasonNumber
		}
		if a[j].Number != a[k].Number {
			return a[j].Number < a[k].Number
		}
		if a[j].Name == a[k].Name {
			return a[j].ID < a[k].ID
		}
		return a[j].Name < a[k].Name
	})
	if eq(get("SortOrder"), "Descending") {
		for j, k := 0, len(a)-1; j < k; j, k = j+1, k-1 {
			a[j], a[k] = a[k], a[j]
		}
	}
	total := len(a)
	if s.Debug {
		slog.Debug("library query", "views", views, "results", total)
	}
	start := num(get("StartIndex"))
	if start < 0 {
		start = 0
	}
	if start > total {
		start = total
	}
	end := total
	if l := num(get("Limit")); l > 0 && l < end-start {
		end = start + l
	}
	out := []M{}
	for _, i := range a[start:end] {
		out = append(out, s.dto(x, i))
	}
	write(w, M{"Items": out, "TotalRecordCount": total, "StartIndex": start})
}
func (s *Adapter) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if s.Origin != "" && r.Header.Get("Origin") == s.Origin {
		w.Header().Set("Access-Control-Allow-Origin", s.Origin)
		w.Header().Set("Vary", "Origin")
		w.Header().Set("Access-Control-Allow-Headers", "Authorization, X-Emby-Authorization, X-Emby-Token, X-MediaBrowser-Token, Content-Type, Range")
		w.Header().Set("Access-Control-Allow-Methods", "GET, HEAD, POST, OPTIONS")
		w.Header().Set("Access-Control-Expose-Headers", "Content-Range, Accept-Ranges, Content-Length")
	}
	if r.Method == "OPTIONS" {
		w.WriteHeader(204)
		return
	}
	p := strings.Trim(r.URL.Path, "/")
	if s.multiuser != nil {
		s.serveMultiuser(w, r, p)
		return
	}

	// This API-only server does not host the upstream web applications.
	// Report missing public frontend assets as such, not as an auth failure.
	if (eq(p, "web") || strings.HasPrefix(strings.ToLower(p), "web/")) && (r.Method == "GET" || r.Method == "HEAD") {
		w.Header().Set("Cache-Control", "no-store")
		http.Error(w, "Directfin does not host the server web frontend; use an API-compatible client", http.StatusNotFound)
		return
	}

	if eq(p, "System/Ping") && (r.Method == "GET" || r.Method == "POST" || r.Method == "HEAD") {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		if r.Method != "HEAD" {
			w.Write([]byte(s.info()["ProductName"].(string)))
		}
		return
	}
	if eq(p, "Users/Public") && r.Method == "GET" {
		w.Header().Set("Cache-Control", "no-store")
		users := []M{}
		if s.PublicUser {
			users = append(users, M{"Id": s.Credentials.UserID, "Name": s.Credentials.Username, "ServerId": s.Credentials.ServerID, "HasPassword": true, "HasConfiguredPassword": true, "EnableAutoLogin": false})
		}
		write(w, users)
		return
	}
	if eq(p, "QuickConnect/Enabled") && r.Method == "GET" {
		write(w, false)
		return
	}
	if eq(p, "System/Info/Public") && r.Method == "GET" {
		write(w, s.info())
		return
	}
	if eq(p, "Users/AuthenticateByName") && r.Method == "POST" {
		limiter := s.SharedLimiter
		if limiter == nil {
			limiter = &s.Limiter
		}
		if !limiter.Allow() {
			w.Header().Set("Retry-After", "2")
			http.Error(w, "Too many login attempts", 429)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		var a struct{ Username, Pw, Password string }
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192))
		var extra any
		if dec.Decode(&a) != nil || dec.Decode(&extra) != io.EOF {
			if s.Debug {
				slog.Debug("login rejected", "reason", "invalid_json", "protocol", s.info()["ProductName"])
			}
			http.Error(w, "Invalid JSON", 400)
			return
		}
		if a.Pw == "" {
			a.Pw = a.Password
		}
		if !eq(a.Username, s.Credentials.Username) || !s.Credentials.ValidPassword(a.Pw) {
			if s.Debug {
				slog.Debug("login rejected", "reason", "invalid_credentials", "protocol", s.info()["ProductName"])
			}
			http.Error(w, "Unauthorized", 401)
			return
		}
		if s.Debug {
			slog.Debug("login accepted", "protocol", s.info()["ProductName"])
		}
		write(w, M{"User": s.user(), "AccessToken": s.Credentials.Token, "ServerId": s.Credentials.ServerID, "SessionInfo": s.session()})
		return
	}
	token, carrier := requestToken(r)
	// Optional headerless artwork access is limited to explicitly indexed image routes.
	if s.PublicArtwork && token == "" && (r.Method == http.MethodGet || r.Method == http.MethodHead) {
		if id, kind, ok := artworkRoute(p); ok {
			x := s.Store.Load()
			if x == nil || x.Items == nil {
				http.Error(w, "Library not ready", 503)
				return
			}
			if item := x.Items[id]; item != nil {
				w.Header().Set("Cache-Control", "private, no-store")
				w.Header().Set("X-Content-Type-Options", "nosniff")
				if kind == "primary" {
					streaming.Serve(w, r, item.Primary)
				} else {
					streaming.Serve(w, r, item.Backdrop)
				}
				return
			}
			http.NotFound(w, r)
			return
		}
	}
	var signedSource string
	if !s.tokenOnly {
		signedSource = s.signedSourceForStream(r, p)
	}
	if !s.Credentials.ValidToken(token) && (s.tokenOnly || (!s.validStreamGrant(r, p, token) && !(token == "" && signedSource != ""))) {
		if s.Debug {
			slog.Debug("request authorization rejected", "protocol", s.info()["ProductName"], "reason", "missing_or_invalid_token", "token_source", carrier, "media_source_present", query(r, "MediaSourceId") != "", "signed_source_present", strings.HasPrefix(query(r, "MediaSourceId"), "dfsrc1."), "play_session_present", query(r, "PlaySessionId") != "", "static_present", query(r, "Static") != "", "device_id_present", query(r, "DeviceId") != "")
		}
		http.Error(w, "Unauthorized", 401)
		return
	}
	// Acknowledge playback lifecycle reports without storing history or sessions.
	if playbackReport(p) {
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", "POST")
			http.Error(w, "Method not allowed", 405)
			return
		}
		if id := query(r, "UserId"); id != "" && !s.requireUser(w, id, "query") {
			return
		}
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if r.Method != "GET" && r.Method != "HEAD" && !(r.Method == "POST" && strings.HasSuffix(strings.ToLower(p), "/playbackinfo")) {
		http.Error(w, "Method not allowed", 405)
		return
	}
	if eq(p, "System/Info") {
		write(w, s.info())
		return
	}
	x := s.Store.Load()
	if x == nil || x.Items == nil {
		http.Error(w, "Library not ready", 503)
		return
	}
	a := strings.Split(p, "/")
	// Stateless defaults for clients that retrieve server-side display settings.
	if len(a) == 2 && eq(a[0], "DisplayPreferences") && a[1] != "" {
		if id := query(r, "UserId"); id != "" && !s.requireUser(w, id, "query") {
			return
		}
		write(w, M{"Id": a[1], "Client": query(r, "Client"), "SortBy": "SortName", "RememberIndexing": false, "PrimaryImageHeight": 250, "PrimaryImageWidth": 250, "CustomPrefs": M{}, "ScrollDirection": "Vertical", "ShowBackdrop": true, "RememberSorting": false, "SortOrder": "Ascending", "ShowSidebar": false})
		return
	}
	if len(a) == 2 && eq(a[0], "MediaSegments") && (r.Method == http.MethodGet || r.Method == http.MethodHead) {
		if x.Items[normalizeID(a[1])] == nil {
			http.NotFound(w, r)
			return
		}
		write(w, M{"Items": []M{}, "TotalRecordCount": 0, "StartIndex": 0})
		return
	}
	// Latest returns an array, unlike the other home-screen query endpoints.
	if eq(p, "Items/Latest") || (len(a) == 4 && eq(a[0], "Users") && eq(a[2], "Items") && eq(a[3], "Latest")) {
		if id := query(r, "UserId"); id != "" && !s.requireUser(w, id, "query") {
			return
		}
		if len(a) == 4 && !s.requireUser(w, a[1], "path") {
			return
		}
		s.latest(w, r, x)
		return
	}
	// Home-screen queries are supported without maintaining watch history or
	// recommendations. Empty, non-null query results match the API schema.
	if emptyHomeQuery(a) {
		if id := query(r, "UserId"); id != "" && !s.requireUser(w, id, "query") {
			return
		}
		if len(a) > 2 && eq(a[0], "Users") && !s.requireUser(w, a[1], "path") {
			return
		}
		write(w, M{"Items": []M{}, "TotalRecordCount": 0, "StartIndex": 0})
		return
	}
	if eq(p, "Users/Me") {
		write(w, s.user())
		return
	}
	if len(a) >= 2 && eq(a[0], "Users") {
		if !s.requireUser(w, a[1], "path") {
			return
		}
		if len(a) == 2 {
			write(w, s.user())
			return
		}
		if len(a) == 3 && eq(a[2], "Views") {
			s.listing(w, r, x, true)
			return
		}
		if eq(a[2], "Items") {
			if len(a) == 3 {
				s.listing(w, r, x, false)
				return
			}
			a = a[2:]
		}
	}
	if len(a) == 3 && eq(a[0], "Shows") && (eq(a[2], "Episodes") || eq(a[2], "Seasons")) {
		series := x.Items[normalizeID(a[1])]
		if series == nil || series.Type != "Series" {
			http.NotFound(w, r)
			return
		}
		q := r.URL.Query()
		for k := range q {
			if eq(k, "ParentId") || eq(k, "IncludeItemTypes") || eq(k, "Recursive") || eq(k, "SeriesId") {
				q.Del(k)
			}
		}
		q.Set("ParentId", series.ID)
		q.Set("Recursive", "true")
		if eq(a[2], "Episodes") {
			q.Set("IncludeItemTypes", "Episode")
			if n := query(r, "Season"); n != "" {
				q.Set("ParentIndexNumber", n)
			}
		} else {
			q.Set("IncludeItemTypes", "Season")
		}
		clone := r.Clone(r.Context())
		clone.URL.RawQuery = q.Encode()
		s.listing(w, clone, x, false)
		return
	}
	if eq(p, "UserViews") {
		s.listing(w, r, x, true)
		return
	}
	if len(a) == 1 && eq(a[0], "Items") {
		s.listing(w, r, x, false)
		return
	}
	if len(a) >= 2 && eq(a[0], "Items") {
		i := x.Items[normalizeID(a[1])]
		if i != nil {
			if len(a) == 2 {
				write(w, s.dto(x, i))
				return
			}
			if len(a) == 3 && (r.Method == http.MethodGet || r.Method == http.MethodHead) {
				if s.itemExtras(w, r, i, a[2]) {
					return
				}
			}
			if len(a) == 3 && eq(a[2], "PlaybackInfo") {
				sources := s.sources(i)
				w.Header().Set("Cache-Control", "no-store")
				if s.tokenOnly {
					if s.issuePlaybackGrant != nil {
						for _, source := range sources {
							sid := source["Id"].(string)
							grant, err := s.issuePlaybackGrant(i.ID, sid)
							if err != nil {
								multiuserError(w, err)
								return
							}
							source["DirectStreamUrl"] = source["DirectStreamUrl"].(string) + "&api_key=" + url.QueryEscape(grant)
							if s.SignedSourceIDs && s.streamProtocol() == "jellyfin" {
								source["Id"] = "dfsrc2." + sid + "." + grant
							}
							if s.ProductName == "Emby Server" {
								source["AddApiKeyToDirectStreamUrl"] = false
							}
						}
					}
					write(w, M{"MediaSources": sources, "PlaySessionId": i.ID})
					return
				}
				for _, source := range sources {
					grant := s.Credentials.StreamGrantFor(s.streamProtocol(), i.ID, source["Id"].(string), time.Now().Add(12*time.Hour))
					source["DirectStreamUrl"] = source["DirectStreamUrl"].(string) + "&api_key=" + url.QueryEscape(grant)
					if s.SignedSourceIDs && s.streamProtocol() == "jellyfin" {
						source["Id"] = "dfsrc1." + source["Id"].(string) + "." + grant
					}
					if s.ProductName == "Emby Server" {
						source["AddApiKeyToDirectStreamUrl"] = false
					}
				}
				write(w, M{"MediaSources": sources, "PlaySessionId": i.ID})
				return
			}
			if len(a) >= 4 && eq(a[2], "Images") {
				if eq(a[3], "Primary") {
					streaming.Serve(w, r, i.Primary)
					return
				}
				if eq(a[3], "Backdrop") {
					streaming.Serve(w, r, i.Backdrop)
					return
				}
			}
		}
	}
	if len(a) == 3 && eq(a[0], "Videos") && (eq(a[2], "stream") || strings.HasPrefix(strings.ToLower(a[2]), "stream.")) {
		if i := x.Items[normalizeID(a[1])]; i != nil && len(i.Files) > 0 {
			sid := normalizeID(query(r, "MediaSourceId"))
			if signedSource != "" {
				sid = signedSource
				w.Header().Set("Cache-Control", "private, no-store")
			}
			for j, f := range i.Files {
				if sid == library.ID(f) || (j == 0 && (sid == "" || sid == i.ID)) {
					streaming.Serve(w, r, f)
					return
				}
			}
		}
	}
	slog.Debug("unimplemented route")
	http.NotFound(w, r)
}

// Explicit read-only compatibility responses for optional media not indexed by Directfin.
// Do not fabricate theme tracks, recommendations or pre-rolls.
func (s *Adapter) itemExtras(w http.ResponseWriter, r *http.Request, i *library.Item, endpoint string) bool {
	var result any
	empty := func() M { return M{"Items": []M{}, "TotalRecordCount": 0, "StartIndex": 0} }
	theme := func() M { m := empty(); m["OwnerId"] = i.ID; return m }
	switch strings.ToLower(endpoint) {
	case "specialfeatures", "localtrailers":
		result = []M{}
	case "similar", "intros":
		result = empty()
	case "themesongs", "themevideos":
		result = theme()
	case "thememedia":
		result = M{"ThemeSongsResult": theme(), "ThemeVideosResult": theme(), "SoundtrackSongsResult": theme()}
	default:
		return false
	}
	if id := query(r, "UserId"); id != "" && !s.requireUser(w, id, "query") {
		return true
	}
	write(w, result)
	return true
}

// Only public read routes for a known item and a supported image type.
func artworkRoute(p string) (id, kind string, ok bool) {
	a := strings.Split(p, "/")
	if (len(a) != 4 && len(a) != 5) || !eq(a[0], "Items") || !eq(a[2], "Images") {
		return
	}
	if len(a) == 5 && a[4] != "0" {
		return
	}
	id, kind = canonicalID(a[1]), strings.ToLower(a[3])
	ok = id != "" && (kind == "primary" || kind == "backdrop")
	return
}

// Match explicit API paths only; do not hide other unsupported routes.
func emptyHomeQuery(a []string) bool {
	if len(a) == 2 {
		return (eq(a[0], "Items") && (eq(a[1], "Suggestions") || eq(a[1], "Resume"))) ||
			(eq(a[0], "UserItems") && eq(a[1], "Resume")) ||
			(eq(a[0], "Shows") && eq(a[1], "NextUp"))
	}
	if len(a) == 3 && eq(a[0], "Users") && eq(a[2], "Suggestions") {
		return true
	}
	return len(a) == 4 && eq(a[0], "Users") && eq(a[2], "Items") && eq(a[3], "Resume")
}

func RouteFamily(p string) string {
	p = strings.ToLower(strings.Trim(p, "/"))
	p = strings.TrimPrefix(strings.TrimPrefix(p, "jellyfin/"), "emby/")
	switch {
	case p == "users/authenticatebyname":
		return "login"
	case strings.HasPrefix(p, "videos/"):
		return "video"
	case strings.Contains(p, "/images/"):
		return "image"
	case strings.HasPrefix(p, "users/") || strings.HasPrefix(p, "items") || strings.HasPrefix(p, "useritems/") || strings.HasPrefix(p, "shows/") || p == "userviews":
		return "library"
	case p == "system/info/public":
		return "discovery"
	default:
		return "other"
	}
}

func (s *Adapter) info() M {
	product, version := s.ProductName, s.Version
	if product == "" {
		product = "Jellyfin Server"
	}
	if version == "" {
		version = "12.0.0"
	}
	return M{"Id": s.Credentials.ServerID, "ServerName": "Directfin", "Version": version, "ProductName": product, "StartupWizardCompleted": true, "OperatingSystem": "Linux"}
}

func playbackReport(p string) bool {
	return eq(p, "Sessions/Playing") || eq(p, "Sessions/Playing/Progress") || eq(p, "Sessions/Playing/Stopped")
}

func (s *Adapter) streamProtocol() string {
	if s.ProductName == "Emby Server" {
		return "emby"
	}
	return "jellyfin"
}

// A scoped grant can authorize only the selected protocol and original-file stream.
func (s *Adapter) validStreamGrant(r *http.Request, p, token string) bool {
	if r.Method != "GET" && r.Method != "HEAD" {
		return false
	}
	a := strings.Split(p, "/")
	if len(a) != 3 || !eq(a[0], "Videos") || !(eq(a[2], "stream") || strings.HasPrefix(strings.ToLower(a[2]), "stream.")) {
		return false
	}
	var versions []string
	for k, values := range r.URL.Query() {
		if eq(k, "MediaSourceId") {
			versions = append(versions, values...)
		}
	}
	if len(versions) != 1 {
		return false
	}
	id, sid := canonicalID(a[1]), canonicalID(versions[0])
	return id != "" && sid != "" && s.Credentials.ValidStreamGrantFor(s.streamProtocol(), token, id, sid, time.Now())
}

// signedSourceForStream validates a playback-only capability carried in a media
// source ID. Never accept ordinary IDs as credentials or log capability values.
// Opt-in: some clients rebuild stream URLs but retain MediaSourceId.
func (s *Adapter) signedSourceForStream(r *http.Request, p string) string {
	if !s.SignedSourceIDs || s.streamProtocol() != "jellyfin" || (r.Method != http.MethodGet && r.Method != http.MethodHead) {
		return ""
	}
	a := strings.Split(p, "/")
	if len(a) != 3 || !eq(a[0], "Videos") || !(eq(a[2], "stream") || strings.HasPrefix(strings.ToLower(a[2]), "stream.")) {
		return ""
	}
	var values []string
	for k, v := range r.URL.Query() {
		if eq(k, "MediaSourceId") {
			values = append(values, v...)
		}
	}
	if len(values) != 1 {
		return ""
	}
	parts := strings.SplitN(values[0], ".", 3)
	if len(parts) != 3 || parts[0] != "dfsrc1" {
		return ""
	}
	id, sid := canonicalID(a[1]), canonicalID(parts[1])
	if id == "" || sid == "" || !s.Credentials.ValidStreamGrantFor("jellyfin", parts[2], id, sid, time.Now()) {
		return ""
	}
	return sid
}

// Best-effort latest media using existing filesystem modification times. No
// persisted import timestamps or grouping state are required.
func (s *Adapter) latest(w http.ResponseWriter, r *http.Request, x *library.Index) {
	q := r.URL.Query()
	parent, types := normalizeID(queryValues(q, "ParentId")), queryValues(q, "IncludeItemTypes")
	a := []*library.Item{}
	if !eq(queryValues(q, "IsPlayed"), "true") {
		for _, i := range x.Items {
			if len(i.Files) == 0 || (parent != "" && !descendant(x, i, parent)) || (types != "" && !contains(types, i.Type)) {
				continue
			}
			a = append(a, i)
		}
	}
	sort.Slice(a, func(j, k int) bool {
		if a[j].Modified != a[k].Modified {
			return a[j].Modified > a[k].Modified
		}
		return a[j].ID < a[k].ID
	})
	limit := 20
	if v := queryValues(q, "Limit"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n >= 0 {
			limit = n
		}
	}
	if limit > 1000 {
		limit = 1000
	}
	if limit > len(a) {
		limit = len(a)
	}
	out := []M{}
	for _, i := range a[:limit] {
		out = append(out, s.dto(x, i))
	}
	write(w, out)
}
