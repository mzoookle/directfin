package subsonic

import (
	"context"
	"directfin/internal/identity"
	"net/http/httptest"
	"net/url"
	"testing"
)

func TestMusicAuthOverload(t *testing.T) {
	for _, policy := range []bool{false, true} {
		a := &multiuserAuthPreview{
			slots: make(chan struct{}, 16),
			credentials: previewAuthFunc(func(context.Context, url.Values) (identity.Principal, error) {
				if !policy {
					return identity.Principal{}, identity.ErrBusy
				}
				return identity.Principal{ID: "id", Username: "member"}, nil
			}),
		}
		if policy {
			a.library = &Adapter{}
			a.access = func(context.Context, identity.Principal) (identity.LibraryPermissions, error) {
				return 0, identity.ErrBusy
			}
		}
		w := httptest.NewRecorder()
		a.ServeHTTP(w, httptest.NewRequest("GET", "/rest/ping.view?f=json", nil))
		if w.Code != 429 || w.Header().Get("Retry-After") != "2" {
			t.Fatalf("policy=%v: got %d, retry-after %q", policy, w.Code, w.Header().Get("Retry-After"))
		}
		if len(a.slots) != 0 {
			t.Fatal("authentication slot leaked")
		}
	}
}
