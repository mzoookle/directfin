package web

import (
	"directfin/internal/identity"
	"net/http/httptest"
	"testing"
)

func TestCastAuthOverload(t *testing.T) {
	w := httptest.NewRecorder()
	castFailure(w, identity.ErrBusy)
	if w.Code != 429 || w.Header().Get("Retry-After") != "2" {
		t.Fatalf("got %d, retry-after %q", w.Code, w.Header().Get("Retry-After"))
	}
}
