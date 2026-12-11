package mediabrowser

import (
	"context"
	"directfin/internal/auth"
	"directfin/internal/identity"
	"directfin/internal/library"
	"encoding/json"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestVideoLibraryPermissionsBolt(t *testing.T) {
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	db, err := identity.OpenBolt(context.Background(), filepath.Join(dir, "identity.db"))
	if err != nil {
		t.Fatal(err)
	}
	videoLibraryPermissionsContract(t, db)
}
func TestVideoLibraryPermissionsPostgres(t *testing.T) {
	dsn := os.Getenv("DIRECTFIN_TEST_POSTGRES_URL")
	if dsn == "" {
		t.Skip("set DIRECTFIN_TEST_POSTGRES_URL to a disposable database")
	}
	db, err := identity.OpenPostgres(context.Background(), dsn)
	if err != nil {
		t.Fatal("could not open test database")
	}
	videoLibraryPermissionsContract(t, db)
}
func videoLibraryPermissionsContract(t *testing.T, db identity.Store) {
	t.Helper()
	defer db.Close()
	ctx := context.Background()
	const password = "video-permission-test-password"
	hash, err := identity.HashPassword(password)
	if err != nil {
		t.Fatal(err)
	}
	create := func(role identity.Role) identity.User {
		t.Helper()
		u, err := identity.NewUser("video-perm", "Video permission test", role)
		if err != nil {
			t.Fatal(err)
		}
		u.Username += "-" + u.ID
		u.PasswordHash = hash
		if err = db.Create(ctx, u); err != nil {
			t.Fatal(err)
		}
		return u
	}
	svc := identity.NewService(db)
	login := func(protocol string, u identity.User) string {
		t.Helper()
		_, token, err := svc.Login(ctx, protocol, u.Username, password)
		if err != nil {
			t.Fatal(err)
		}
		return token
	}
	admin := create(identity.RoleAdmin)
	member := create(identity.RoleMember)
	other := create(identity.RoleMember)
	adminToken := login("web", admin)
	setMask := func(mask identity.LibraryPermissions) {
		t.Helper()
		u, err := db.ByID(ctx, member.ID)
		if err != nil {
			t.Fatal(err)
		}
		if err = svc.AdminMemberAction(ctx, adminToken, u.ID, u.Revision, identity.LibraryPermissionAction(mask), ""); err != nil {
			t.Fatal(err)
		}
	}
	file := filepath.Join(t.TempDir(), "sample.mp4")
	if err = os.WriteFile(file, []byte("0123456789"), 0600); err != nil {
		t.Fatal(err)
	}
	rootM := &library.Item{ID: library.ID("movies"), Name: "Movies", Type: "CollectionFolder", Path: "movies"}
	rootT := &library.Item{ID: library.ID("tvshows"), Name: "TV Shows", Type: "CollectionFolder", Path: "tvshows"}
	movie := &library.Item{ID: library.ID("perm-movie"), Name: "Movie secret", Type: "Movie", Parent: rootM.ID, Files: []string{file}, Primary: file, Backdrop: file}
	series := &library.Item{ID: library.ID("perm-series"), Name: "Series secret", Type: "Series", Parent: rootT.ID, Primary: file}
	season := &library.Item{ID: library.ID("perm-season"), Name: "Season secret", Type: "Season", Parent: series.ID, Series: series.ID}
	episode := &library.Item{ID: library.ID("perm-episode"), Name: "Episode secret", Type: "Episode", Parent: season.ID, Series: series.ID, Season: season.ID, Files: []string{file}, Primary: file, Backdrop: file}
	lib := &library.Store{}
	x := &library.Index{Items: map[string]*library.Item{}, Views: []*library.Item{rootM, rootT}}
	for _, i := range []*library.Item{rootM, rootT, movie, series, season, episode} {
		x.Items[i.ID] = i
	}
	lib.Store(x)
	const signing = "dedicated test signing secret for library permissions"
	jf, err := NewMultiuserAdapterWithGrants(&Adapter{Store: lib, Credentials: auth.Credentials{ServerID: library.ID("server")}, SignedSourceIDs: true}, svc, signing)
	if err != nil {
		t.Fatal(err)
	}
	em, err := NewMultiuserAdapterWithGrants(&Adapter{Store: lib, Credentials: auth.Credentials{ServerID: library.ID("server")}, ProductName: "Emby Server"}, svc, signing)
	if err != nil {
		t.Fatal(err)
	}
	call := func(h *Adapter, method, path, token, byteRange string, want int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, path, nil)
		if token != "" {
			r.Header.Set("X-Emby-Token", token)
		}
		if byteRange != "" {
			r.Header.Set("Range", byteRange)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s %s: got %d want %d", method, strings.Split(path, "?")[0], w.Code, want)
		}
		return w
	}
	stream := func(id string) string { return "/Videos/" + id + "/stream?MediaSourceId=" + library.ID(file) }
	// Verify all four movie/TV masks and both protocols. The music bits are
	// intentionally independent and are not enforced by this adapter.
	oldToken := login("jellyfin", member)
	oldGrant, err := jf.playbackGrants.Issue(ctx, "jellyfin", oldToken, movie.ID, library.ID(file))
	if err != nil {
		t.Fatal(err)
	}
	otherToken := login("jellyfin", other)
	for _, mask := range []identity.LibraryPermissions{identity.LibraryTV, identity.LibraryMovies, 0, identity.LibraryMovies | identity.LibraryTV} {
		setMask(mask | identity.LibraryLocalMusic)
		call(jf, "GET", stream(movie.ID), oldToken, "", 401)
		call(jf, "GET", stream(movie.ID)+"&api_key="+url.QueryEscape(oldGrant), "", "", 401)
		for _, h := range []*Adapter{jf, em} {
			token := login(h.streamProtocol(), member)
			views := call(h, "GET", "/UserViews", token, "", 200)
			var v struct {
				Items            []struct{ ID string }
				TotalRecordCount int
			}
			if err = json.Unmarshal(views.Body.Bytes(), &v); err != nil {
				t.Fatal(err)
			}
			wantViews := 0
			if mask.Movies() {
				wantViews++
			}
			if mask.TV() {
				wantViews++
			}
			if len(v.Items) != wantViews || v.TotalRecordCount != wantViews {
				t.Fatal("wrong library count")
			}
			for _, i := range []struct {
				item    *library.Item
				allowed bool
			}{{movie, mask.Movies()}, {episode, mask.TV()}} {
				id := i.item.ID
				status := 404
				if i.allowed {
					status = 200
				}
				call(h, "GET", "/Items/"+id, token, "", status)
				call(h, "GET", "/Users/"+member.ID+"/Items/"+id, token, "", status)
				call(h, "GET", "/Items/"+id+"/Images/Primary", token, "", status)
				call(h, "GET", "/Items/"+id+"/Images/Backdrop", token, "", status)
				call(h, "GET", "/MediaSegments/"+id, token, "", status)
				call(h, "POST", "/Items/"+id+"/PlaybackInfo", token, "", status)
				w := call(h, "GET", "/Items?Ids="+id+"&Limit=1", token, "", 200)
				var results struct {
					Items            []struct{ ID string }
					TotalRecordCount int
				}
				if err = json.Unmarshal(w.Body.Bytes(), &results); err != nil {
					t.Fatal(err)
				}
				if i.allowed && (len(results.Items) != 1 || results.Items[0].ID != id || results.TotalRecordCount != 1) || !i.allowed && (len(results.Items) != 0 || results.TotalRecordCount != 0) {
					t.Fatal("listing leaked or omitted item")
				}
				// Mint a correctly signed grant directly through the internal service.
				// This proves consumption checks the current policy even if a valid
				// grant for a forbidden item exists, independently of issuance checks.
				grant, err := h.playbackGrants.Issue(ctx, h.streamProtocol(), token, id, library.ID(file))
				if err != nil {
					t.Fatal(err)
				}
				streamStatus := 404
				if i.allowed {
					streamStatus = 206
				}
				for _, p := range []string{stream(id), stream(id) + "&api_key=" + url.QueryEscape(grant)} {
					bearer := token
					if strings.Contains(p, "api_key=") {
						bearer = ""
					}
					w = call(h, "GET", p, bearer, "bytes=2-4", streamStatus)
					if i.allowed && w.Body.String() != "234" {
						t.Fatal("range failed")
					}
				}
				if h == jf {
					p := "/Videos/" + id + "/stream?MediaSourceId=" + url.QueryEscape("dfsrc2."+library.ID(file)+"."+grant)
					call(h, "GET", p, "", "bytes=2-4", streamStatus)
				}
			}
			status := 404
			if mask.TV() {
				status = 200
			}
			call(h, "GET", "/Shows/"+series.ID+"/Episodes", token, "", status)
			call(h, "GET", "/Shows/"+series.ID+"/Seasons", token, "", status)
			w := call(h, "GET", "/Items?SearchTerm=secret", token, "", 200)
			if !mask.Movies() && strings.Contains(w.Body.String(), movie.ID) || !mask.TV() && strings.Contains(w.Body.String(), episode.ID) {
				t.Fatal("search leaked item")
			}
		}
		call(jf, "GET", stream(movie.ID), otherToken, "bytes=2-4", 206)
	}
}
