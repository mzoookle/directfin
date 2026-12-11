// Package subsonic implements a read-only subset of Subsonic 1.16.1.
package subsonic

import (
	"crypto/md5" // required by the Subsonic protocol, not used for password storage
	"crypto/subtle"
	"directfin/internal/auth"
	"directfin/internal/buildinfo"
	"directfin/internal/library"
	"directfin/internal/streaming"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"math/rand"
	"net/http"
	"net/url"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
)

type M = map[string]any
type Adapter struct {
	Store       *library.Store
	Credentials auth.Credentials
	Limiter     *auth.Limiter
	Origin      string
	Remote      *RemoteMusic
	ScanStatus  func() (bool, int64)
}

func xmlNode(enc *xml.Encoder, name string, m M, root bool) error {
	s := xml.StartElement{Name: xml.Name{Local: name}}
	if root {
		s.Attr = append(s.Attr, xml.Attr{Name: xml.Name{Local: "xmlns"}, Value: "http://subsonic.org/restapi"})
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		switch v := m[k].(type) {
		case M, []M:
		default:
			if (name == "genre" || name == "lyrics" || name == "line" || name == "versions") && k == "value" {
				continue
			}
			s.Attr = append(s.Attr, xml.Attr{Name: xml.Name{Local: k}, Value: fmt.Sprint(v)})
		}
	}
	if e := enc.EncodeToken(s); e != nil {
		return e
	}
	if (name == "genre" || name == "lyrics" || name == "line" || name == "versions") && m["value"] != nil {
		enc.EncodeToken(xml.CharData(fmt.Sprint(m["value"])))
	}
	for _, k := range keys {
		switch v := m[k].(type) {
		case M:
			if e := xmlNode(enc, k, v, false); e != nil {
				return e
			}
		case []M:
			for _, c := range v {
				if e := xmlNode(enc, k, c, false); e != nil {
					return e
				}
			}
		}
	}
	return enc.EncodeToken(s.End())
}
func respond(w http.ResponseWriter, q url.Values, body M) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	m := M{"status": "ok", "version": "1.16.1", "type": "directfin", "serverVersion": buildinfo.Version, "openSubsonic": true}
	for k, v := range body {
		m[k] = v
	}
	if q.Get("f") == "json" {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		json.NewEncoder(w).Encode(M{"subsonic-response": m})
		return
	}
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.Write([]byte(xml.Header))
	enc := xml.NewEncoder(w)
	xmlNode(enc, "subsonic-response", m, true)
	enc.Flush()
}
func failure(w http.ResponseWriter, q url.Values, code int, msg string) {
	respond(w, q, M{"status": "failed", "error": M{"code": code, "message": msg}})
}
func (a *Adapter) authorized(q url.Values) bool {
	if a.Credentials.Password == "" || subtle.ConstantTimeCompare([]byte(q.Get("u")), []byte(a.Credentials.Username)) != 1 {
		return false
	}
	if t := q.Get("t"); t != "" {
		s := q.Get("s")
		if s == "" || len(s) > 256 {
			return false
		}
		sum := md5.Sum([]byte(a.Credentials.Password + s))
		return subtle.ConstantTimeCompare([]byte(strings.ToLower(t)), []byte(hex.EncodeToString(sum[:]))) == 1
	}
	p := q.Get("p")
	if strings.HasPrefix(p, "enc:") {
		b, e := hex.DecodeString(p[4:])
		if e != nil {
			return false
		}
		p = string(b)
	}
	return p != "" && a.Credentials.ValidPassword(p)
}
func num(q url.Values, k string, d, max int) int {
	v, e := strconv.Atoi(q.Get(k))
	if e != nil {
		return d
	}
	if v < 0 {
		return 0
	}
	if v > max {
		return max
	}
	return v
}
func page[T any](v []T, offset, count int) []T {
	if offset > len(v) {
		offset = len(v)
	}
	v = v[offset:]
	if count < len(v) {
		v = v[:count]
	}
	return v
}
func list[T any](v []T, f func(T) M) []M {
	out := make([]M, 0, len(v))
	for _, x := range v {
		out = append(out, f(x))
	}
	return out
}
func artist(a *library.Artist) M {
	m := M{"id": a.ID, "name": a.Name, "albumCount": len(a.Albums)}
	for _, al := range a.Albums {
		if al.Cover != "" || al.PictureTrack != nil {
			m["coverArt"] = a.ID
			break
		}
	}
	return m
}
func album(a *library.Album) M {
	m := M{"id": a.ID, "name": a.Name, "title": a.Name, "artist": a.Artist, "artistId": a.ArtistID, "parent": a.ArtistID, "songCount": len(a.Tracks), "duration": a.Duration, "created": time.Unix(0, a.Modified).UTC().Format(time.RFC3339), "isDir": true}
	if a.Cover != "" || a.PictureTrack != nil {
		m["coverArt"] = a.ID
	}
	if a.Year > 0 {
		m["year"] = a.Year
	}
	if a.Genre != "" {
		m["genre"] = a.Genre
	}
	return m
}
func song(t *library.Track) M {
	m := M{"id": t.ID, "parent": t.AlbumID, "isDir": false, "title": t.Title, "artist": t.Artist, "album": t.Album, "artistId": t.ArtistID, "albumId": t.AlbumID, "size": t.Size, "contentType": streaming.MIME(t.Path), "suffix": strings.TrimPrefix(strings.ToLower(filepath.Ext(t.Path)), "."), "duration": t.Duration, "track": t.Number, "discNumber": t.Disc, "type": "music", "isVideo": false, "created": time.Unix(0, t.Modified).UTC().Format(time.RFC3339)}
	m["path"] = t.AlbumArtist + "/" + t.Album + "/" + filepath.Base(t.Path)
	if t.Cover != "" || t.Picture.Rank != 0 {
		m["coverArt"] = t.ID
	} else {
		m["coverArt"] = t.AlbumID
	}
	if t.Year > 0 {
		m["year"] = t.Year
	}
	if t.Genre != "" {
		m["genre"] = t.Genre
	}
	if t.BitRate > 0 {
		m["bitRate"] = t.BitRate
	}
	for k, v := range map[string]int{"samplingRate": t.SampleRate, "channelCount": t.Channels, "bitDepth": t.BitDepth} {
		if v > 0 {
			m[k] = v
		}
	}
	return m
}
func artists(m *library.Music) []*library.Artist {
	v := make([]*library.Artist, 0, len(m.Artists))
	for _, a := range m.Artists {
		v = append(v, a)
	}
	sort.Slice(v, func(i, j int) bool {
		a, b := strings.ToLower(v[i].Name), strings.ToLower(v[j].Name)
		if a == b {
			return v[i].ID < v[j].ID
		}
		return a < b
	})
	return v
}
func albums(m *library.Music) []*library.Album {
	v := make([]*library.Album, 0, len(m.Albums))
	for _, a := range m.Albums {
		v = append(v, a)
	}
	sort.Slice(v, func(i, j int) bool {
		a, b := strings.ToLower(v[i].Name), strings.ToLower(v[j].Name)
		if a == b {
			return v[i].ID < v[j].ID
		}
		return a < b
	})
	return v
}
func songs(m *library.Music) []*library.Track {
	v := make([]*library.Track, 0, len(m.Tracks))
	for _, a := range m.Tracks {
		v = append(v, a)
	}
	sort.Slice(v, func(i, j int) bool {
		a, b := strings.ToLower(v[i].Title), strings.ToLower(v[j].Title)
		if a == b {
			return v[i].ID < v[j].ID
		}
		return a < b
	})
	return v
}
func indexes(m *library.Music) []M {
	groups := map[string][]M{}
	for _, a := range artists(m) {
		k := "#"
		for _, r := range a.Name {
			if unicode.IsLetter(r) {
				k = string(unicode.ToUpper(r))
			}
			break
		}
		groups[k] = append(groups[k], artist(a))
	}
	keys := make([]string, 0, len(groups))
	for k := range groups {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := make([]M, 0, len(keys))
	for _, k := range keys {
		out = append(out, M{"name": k, "artist": groups[k]})
	}
	return out
}
func match(query string, vals ...string) bool {
	for _, v := range vals {
		if strings.Contains(strings.ToLower(v), query) {
			return true
		}
	}
	return false
}
func (a *Adapter) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if handleCORS(w, r, a.Origin) {
		return
	}
	if r.Method != "GET" && r.Method != "HEAD" && r.Method != "POST" {
		http.Error(w, "Method not allowed", 405)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	if e := r.ParseForm(); e != nil {
		failure(w, r.URL.Query(), 10, "Invalid parameters")
		return
	}
	q := r.Form
	cmd := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/rest/"), ".view")
	if strings.Contains(cmd, "/") || cmd == "" {
		http.NotFound(w, r)
		return
	}
	if q.Get("f") != "" && q.Get("f") != "xml" && q.Get("f") != "json" {
		failure(w, q, 0, "Unsupported response format")
		return
	}
	// OpenSubsonic capability discovery is public; all other commands require authentication.
	if cmd != "getOpenSubsonicExtensions" && !a.authorized(q) {
		if a.Limiter != nil && !a.Limiter.Allow() {
			w.Header().Set("Retry-After", "2")
			http.Error(w, "Too many authentication failures", 429)
			return
		}
		failure(w, q, 40, "Wrong username or password")
		return
	}
	a.serveCommands(w, r, q, cmd)
}

// serveCommands is an internal dispatch boundary. Callers must authenticate
// before entering it, except for the explicitly public extension discovery.
// The multiuser adapter also enforces a read-only command allowlist.
func (a *Adapter) serveCommands(w http.ResponseWriter, r *http.Request, q url.Values, cmd string) {
	x := a.Store.Load()
	var m *library.Music
	if x != nil {
		m = x.Music
	}
	if m == nil {
		switch cmd {
		case "ping", "getLicense", "getOpenSubsonicExtensions", "getScanStatus", "getMusicFolders", "getUser":
		default:
			failure(w, q, 0, "Music library not ready")
			return
		}
		m = &library.Music{}
	}
	id := q.Get("id")
	empty := []M{}
	result := M{}
	notFound := func() { failure(w, q, 70, "Data not found") }
	switch cmd {
	case "ping":
	case "getLicense":
		result["license"] = M{"valid": true}
	case "getOpenSubsonicExtensions":
		// JSON extensions use a scalar versions array; XML has repeated version elements.
		if q.Get("f") == "json" {
			result["openSubsonicExtensions"] = []M{{"name": "songLyrics", "versions": []int{1}}}
		} else {
			result["openSubsonicExtensions"] = []M{{"name": "songLyrics", "versions": []M{{"value": 1}}}}
		}
	case "getLyrics":
		result["lyrics"] = a.legacyLyrics(r.Context(), m, q.Get("artist"), q.Get("title"))
	case "getLyricsBySongId":
		result["lyricsList"] = M{"structuredLyrics": a.structuredLyrics(r.Context(), id, m)}
	case "getMusicFolders":
		result["musicFolders"] = M{"musicFolder": []M{{"id": 1, "name": "Music"}}}
	case "getArtists":
		result["artists"] = M{"ignoredArticles": "", "index": indexes(m)}
	case "getIndexes":
		result["indexes"] = M{"lastModified": 0, "ignoredArticles": "", "index": indexes(m)}
	case "getArtist":
		ar := m.Artists[id]
		if ar == nil && IsCatalogArtist(id) && a.Remote.HasCatalog() {
			v, err := a.catalogArtist(r.Context(), id, m)
			if err != nil {
				notFound()
				return
			}
			result["artist"] = v
			break
		}
		if ar == nil {
			notFound()
			return
		}
		result["artist"] = a.localArtistWithCatalog(r.Context(), ar)
	case "getAlbum":
		al := m.Albums[id]
		if al == nil && IsCatalogAlbum(id) && a.Remote.HasCatalog() {
			v, err := a.catalogAlbum(r.Context(), id, m)
			if err != nil {
				notFound()
				return
			}
			result["album"] = v
			break
		}
		if al == nil {
			notFound()
			return
		}
		v := album(al)
		v["song"] = list(al.Tracks, song)
		result["album"] = v
	case "getSong":
		t := m.Tracks[id]
		if remoteID, ok := remoteVideoID(id); t == nil && ok && a.Remote != nil {
			v, err := a.Remote.getSong(r.Context(), remoteID)
			if err != nil {
				failure(w, q, 70, "Remote song unavailable")
				return
			}
			result["song"] = v
			break
		}
		if t == nil {
			notFound()
			return
		}
		result["song"] = song(t)
	case "getMusicDirectory":
		if ar := m.Artists[id]; ar != nil {
			v := a.localArtistWithCatalog(r.Context(), ar)
			result["directory"] = M{"id": ar.ID, "name": ar.Name, "child": v["album"]}
		} else if al := m.Albums[id]; al != nil {
			result["directory"] = M{"id": al.ID, "parent": al.ArtistID, "name": al.Name, "child": list(al.Tracks, song)}
		} else if IsCatalogArtist(id) && a.Remote.HasCatalog() {
			v, err := a.catalogArtist(r.Context(), id, m)
			if err != nil {
				notFound()
				return
			}
			result["directory"] = M{"id": id, "name": v["name"], "child": v["album"]}
		} else if IsCatalogAlbum(id) && a.Remote.HasCatalog() {
			v, err := a.catalogAlbum(r.Context(), id, m)
			if err != nil {
				notFound()
				return
			}
			result["directory"] = M{"id": id, "name": v["name"], "child": v["song"]}
		} else {
			notFound()
			return
		}
	case "getAlbumList", "getAlbumList2":
		v := albums(m)
		switch q.Get("type") {
		case "newest":
			sort.SliceStable(v, func(i, j int) bool { return v[i].Modified > v[j].Modified })
		case "random":
			rand.Shuffle(len(v), func(i, j int) { v[i], v[j] = v[j], v[i] })
		case "alphabeticalByArtist":
			sort.SliceStable(v, func(i, j int) bool { return strings.ToLower(v[i].Artist) < strings.ToLower(v[j].Artist) })
		case "byYear":
			from, to := num(q, "fromYear", 0, 9999), num(q, "toYear", 9999, 9999)
			lo, hi := from, to
			if lo > hi {
				lo, hi = hi, lo
			}
			out := v[:0]
			for _, al := range v {
				if al.Year >= lo && al.Year <= hi {
					out = append(out, al)
				}
			}
			v = out
			sort.SliceStable(v, func(i, j int) bool {
				if from > to {
					return v[i].Year > v[j].Year
				}
				return v[i].Year < v[j].Year
			})
		case "byGenre":
			out := v[:0]
			for _, al := range v {
				if strings.EqualFold(al.Genre, q.Get("genre")) {
					out = append(out, al)
				}
			}
			v = out
		case "starred", "frequent", "recent":
			v = nil
		}
		key := "albumList"
		if cmd == "getAlbumList2" {
			key += "2"
		}
		result[key] = M{"album": list(page(v, num(q, "offset", 0, 1<<30), num(q, "size", 10, 500)), album)}
	case "search2", "search3":
		query := strings.ToLower(strings.TrimSpace(q.Get("query")))
		ar := artists(m)
		ars := ar[:0]
		for _, a := range ar {
			if match(query, a.Name) {
				ars = append(ars, a)
			}
		}
		al := albums(m)
		als := al[:0]
		for _, a := range al {
			if match(query, a.Name, a.Artist) {
				als = append(als, a)
			}
		}
		tr := songs(m)
		trs := tr[:0]
		for _, t := range tr {
			if match(query, t.Title, t.Album, t.Artist) || (a.Remote != nil && MusicTrackMatches(query, t)) {
				trs = append(trs, t)
			}
		}
		songOffset, songCount := num(q, "songOffset", 0, 1<<30), num(q, "songCount", 20, 500)
		songResults := list(page(trs, songOffset, songCount), song)
		if a.Remote.searchAllowed(len(trs), len(songResults), songOffset, songCount) {
			existing := localMusicKeys(trs)
			remote := a.Remote.search(r.Context(), strings.TrimSpace(q.Get("query")), existing)
			songResults = append(songResults, page(remote, max(0, songOffset-len(trs)), songCount-len(songResults))...)
		}
		artistResults, albumResults := a.catalogSearchPages(r.Context(), q, ars, als)
		result["searchResult"+cmd[len(cmd)-1:]] = M{"artist": artistResults, "album": albumResults, "song": songResults}
	case "getGenres":
		g := map[string]M{}
		for _, t := range m.Tracks {
			if t.Genre == "" {
				continue
			}
			if g[t.Genre] == nil {
				g[t.Genre] = M{"value": t.Genre, "songCount": 0, "albumCount": 0}
			}
			g[t.Genre]["songCount"] = g[t.Genre]["songCount"].(int) + 1
		}
		for _, al := range m.Albums {
			if g[al.Genre] != nil {
				g[al.Genre]["albumCount"] = g[al.Genre]["albumCount"].(int) + 1
			}
		}
		v := []M{}
		for _, a := range g {
			v = append(v, a)
		}
		sort.Slice(v, func(i, j int) bool { return v[i]["value"].(string) < v[j]["value"].(string) })
		result["genres"] = M{"genre": v}
	case "getRandomSongs", "getSongsByGenre":
		v := songs(m)
		out := v[:0]
		for _, t := range v {
			if q.Get("genre") != "" && !strings.EqualFold(q.Get("genre"), t.Genre) {
				continue
			}
			if t.Year < num(q, "fromYear", 0, 9999) || t.Year > num(q, "toYear", 9999, 9999) {
				continue
			}
			out = append(out, t)
		}
		v = out
		if cmd == "getRandomSongs" {
			rand.Shuffle(len(v), func(i, j int) { v[i], v[j] = v[j], v[i] })
		}
		key := "randomSongs"
		if cmd == "getSongsByGenre" {
			key = "songsByGenre"
		}
		result[key] = M{"song": list(page(v, num(q, "offset", 0, 1<<30), num(q, "size", 10, 500)), song)}
	case "getStarred", "getStarred2":
		result[strings.ToLower(cmd[3:4])+cmd[4:]] = M{"artist": empty, "album": empty, "song": empty}
	case "getPlaylists":
		result["playlists"] = M{"playlist": empty}
	case "getNowPlaying":
		result["nowPlaying"] = M{"entry": empty}
	case "getBookmarks":
		result["bookmarks"] = M{"bookmark": empty}
	case "getPlayQueue": // no persisted play queue; omit optional element
	case "getArtistInfo", "getArtistInfo2":
		key := "artistInfo"
		if cmd == "getArtistInfo2" {
			key += "2"
		}
		result[key] = M{"similarArtist": empty}
	case "getAlbumInfo", "getAlbumInfo2":
		result["albumInfo"] = M{}
	case "getSimilarSongs", "getSimilarSongs2":
		key := "similarSongs"
		if cmd == "getSimilarSongs2" {
			key += "2"
		}
		result[key] = M{"song": a.catalogSimilarSongs(r.Context(), id, m, num(q, "count", 20, remoteResultLimit))}
	case "getTopSongs":
		result["topSongs"] = M{"song": empty}
	case "getInternetRadioStations":
		result["internetRadioStations"] = M{"internetRadioStation": empty}
	case "getUser":
		if q.Get("username") != a.Credentials.Username {
			notFound()
			return
		}
		result["user"] = M{"username": a.Credentials.Username, "adminRole": false, "streamRole": true, "downloadRole": true, "settingsRole": false, "playlistRole": false, "uploadRole": false, "coverArtRole": false, "commentRole": false, "podcastRole": false, "jukeboxRole": false, "shareRole": false, "videoConversionRole": false, "scrobblingEnabled": false}
	case "getScanStatus":
		scanning := false
		var last int64
		if a.ScanStatus != nil {
			scanning, last = a.ScanStatus()
		}
		_ = last
		result["scanStatus"] = M{"scanning": scanning, "count": len(m.Tracks)}
	case "stream", "download":
		t := m.Tracks[id]
		if remoteID, ok := remoteVideoID(id); t == nil && ok && a.Remote != nil && cmd == "stream" {
			if err := a.Remote.stream(w, r, remoteID); err != nil {
				http.Error(w, "Remote audio unavailable", http.StatusBadGateway)
			}
			return
		}
		if t == nil {
			notFound()
			return
		}
		w.Header().Set("Cache-Control", "private, no-store")
		streaming.Serve(w, r, t.Path)
		return
	case "getCoverArt":
		if (IsCatalogArtist(id) || IsCatalogAlbum(id)) && a.Remote.HasCatalog() && m.Tracks[id] == nil && m.Albums[id] == nil && m.Artists[id] == nil {
			if err := a.Remote.CoverEntity(w, r, id); err != nil {
				http.NotFound(w, r)
			}
			return
		}
		if remoteID, ok := remoteVideoID(id); ok && a.Remote != nil && m.Tracks[id] == nil && m.Albums[id] == nil && m.Artists[id] == nil {
			if err := a.Remote.cover(w, r, remoteID); err != nil {
				http.NotFound(w, r)
			}
			return
		}
		var p string
		var pic *library.Track
		if t := m.Tracks[id]; t != nil {
			p = t.Cover
			if al := m.Albums[t.AlbumID]; al != nil {
				if p == "" {
					p = al.Cover
				}
				pic = al.PictureTrack
			}
			if t.Picture.Rank != 0 {
				pic = t
			}
		} else if al := m.Albums[id]; al != nil {
			p, pic = al.Cover, al.PictureTrack
		} else if ar := m.Artists[id]; ar != nil {
			for _, al := range ar.Albums {
				if al.Cover != "" {
					p = al.Cover
					break
				}
				if pic == nil {
					pic = al.PictureTrack
				}
			}
		}
		if p != "" {
			w.Header().Set("Cache-Control", "private, max-age=300")
			streaming.Serve(w, r, p)
		} else if pic != nil {
			streaming.ServePicture(w, r, pic)
		} else {
			http.NotFound(w, r)
		}
		return
	case "scrobble": // accepted for client compatibility; no tracking is stored
	default:
		failure(w, q, 0, "Endpoint not implemented")
		return
	}
	respond(w, q, result)
}
