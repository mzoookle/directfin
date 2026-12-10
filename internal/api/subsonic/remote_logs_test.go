package subsonic

import (
	"context"
	"crypto/x509"
	"fmt"
	"net"
	"net/url"
	"testing"
)

func TestRemoteCategories(t *testing.T) {
	for _, tc := range []struct {
		err  error
		want string
	}{
		{&url.Error{Op: "Get", URL: "https://private.example/?secret=foo", Err: &net.DNSError{Err: "no host"}}, "dns"},
		{fmt.Errorf("wrapped: %w", x509.UnknownAuthorityError{}), "tls_certificate"},
		{context.Canceled, "canceled"}, {context.DeadlineExceeded, "timeout"},
	} {
		if got := remoteErrorCategory(tc.err); got != tc.want {
			t.Errorf("got %s want %s", got, tc.want)
		}
	}
}
func TestRemoteSearchDecision(t *testing.T) {
	var p *RemoteMusic
	if p.searchAllowed(0, 0, 0, 40) {
		t.Fatal("disabled")
	}
	p = &RemoteMusic{mode: "combined"}
	if !p.searchAllowed(0, 0, 0, 40) || p.searchAllowed(40, 40, 0, 40) || p.searchAllowed(0, 0, 0, 0) || p.searchAllowed(0, 0, 30, 40) {
		t.Fatal("combined decision")
	}
	p.mode = "fallback"
	if p.searchAllowed(1, 1, 0, 40) || !p.searchAllowed(0, 0, 0, 40) {
		t.Fatal("fallback decision")
	}
}
