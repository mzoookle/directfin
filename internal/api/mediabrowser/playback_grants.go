package mediabrowser

import (
	"directfin/internal/identity"
	"directfin/internal/library"
	"directfin/internal/streaming"
	"net/http"
	"strings"
)

// NewMultiuserAdapterWithGrants is the next-stage constructor. The ordinary
// token-only constructor remains available and server startup is unchanged.
func NewMultiuserAdapterWithGrants(base *Adapter, service *identity.Service, secret string) (*Adapter, error) {
	a, err := NewMultiuserAdapter(base, service)
	if err != nil {
		return nil, err
	}
	a.playbackGrants, err = identity.NewPlaybackGrants(service, secret)
	if err != nil {
		return nil, err
	}
	a.SignedSourceIDs = base.SignedSourceIDs
	return a, nil
}

// Grant requests never enter the general authenticated adapter. They may only
// read the exact indexed file bound to the grant, and cannot authorize artwork,
// discovery, metadata, or any other operation.
func (s *Adapter) servePlaybackGrant(w http.ResponseWriter, r *http.Request, path, token string) bool {
	var sources []string
	for k, values := range r.URL.Query() {
		if eq(k, "MediaSourceId") {
			sources = append(sources, values...)
		}
	}
	isGrant := strings.HasPrefix(token, "df3.")
	for _, source := range sources {
		if strings.HasPrefix(source, "dfsrc2.") {
			isGrant = true
		}
	}
	if !isGrant {
		return false
	}
	deny := func() bool { multiuserError(w, identity.ErrUnauthorized); return true }
	parts := strings.Split(path, "/")
	if (r.Method != http.MethodGet && r.Method != http.MethodHead) || len(parts) != 3 || !eq(parts[0], "Videos") || !(eq(parts[2], "stream") || strings.HasPrefix(strings.ToLower(parts[2]), "stream.")) || len(sources) != 1 {
		return deny()
	}
	item, source := canonicalID(parts[1]), canonicalID(sources[0])
	grant := token
	if strings.HasPrefix(sources[0], "dfsrc2.") {
		if !s.SignedSourceIDs || s.streamProtocol() != "jellyfin" {
			return deny()
		}
		bits := strings.SplitN(sources[0], ".", 3)
		if len(bits) != 3 {
			return deny()
		}
		source, grant = canonicalID(bits[1]), bits[2]
		if strings.HasPrefix(token, "df3.") && token != grant {
			return deny()
		}
	}
	if item == "" || source == "" {
		return deny()
	}
	principal, err := s.playbackGrants.Resolve(r.Context(), s.streamProtocol(), grant, item, source)
	if err != nil {
		multiuserError(w, err)
		return true
	}
	// A client may send its bearer alongside a signed source ID. Do not allow
	// that to turn a grant for one account into a request for another account.
	if token != "" && token != grant {
		p, err := s.multiuser.Resolve(r.Context(), s.streamProtocol(), token)
		if err != nil {
			multiuserError(w, err)
			return true
		}
		if p.ID != principal.ID {
			http.Error(w, "Forbidden", http.StatusForbidden)
			return true
		}
	}
	for k, values := range r.URL.Query() {
		if eq(k, "UserId") {
			for _, value := range values {
				if value != "" && canonicalID(value) != principal.ID {
					http.Error(w, "Forbidden", http.StatusForbidden)
					return true
				}
			}
		}
	}
	view, err := s.authorizedVideoView(r, principal)
	if err != nil {
		multiuserError(w, err)
		return true
	}
	x := view.Load()
	if x == nil || x.Items == nil {
		http.Error(w, "Library not ready", http.StatusServiceUnavailable)
		return true
	}
	if i := x.Items[item]; i != nil {
		for _, file := range i.Files {
			if library.ID(file) == source {
				w.Header().Set("Cache-Control", "private, no-store")
				streaming.Serve(w, r, file)
				return true
			}
		}
	}
	http.NotFound(w, r)
	return true
}
