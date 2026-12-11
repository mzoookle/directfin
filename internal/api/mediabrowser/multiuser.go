package mediabrowser

import (
	"directfin/internal/auth"
	"directfin/internal/identity"
	"directfin/internal/library"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
)

// NewMultiuserAdapter constructs an isolated, token-only MediaBrowser adapter.
// It is intentionally not wired into server startup in Phase 2b. The legacy
// adapter's shared credentials and public artwork/user flags are never copied.
// Both protocol adapters must share the same identity service (and limiter).
func NewMultiuserAdapter(base *Adapter, service *identity.Service) (*Adapter, error) {
	if base == nil || service == nil || base.Store == nil || base.Credentials.ServerID == "" {
		return nil, errors.New("multiuser adapter requires a library, server ID and identity service")
	}
	a := base.forPrincipal(identity.Principal{}, "")
	a.multiuser = service
	a.videoViews = &library.VideoViewCache{}
	return a, nil
}

// Copy only immutable adapter settings. Never copy the legacy limiter mutex,
// shared password/token, public artwork flag or signed-source configuration.
func (s *Adapter) forPrincipal(p identity.Principal, token string) *Adapter {
	return &Adapter{
		Store: s.Store, Origin: s.Origin, Debug: s.Debug,
		ProductName: s.ProductName, Version: s.Version,
		Credentials: auth.Credentials{Username: p.Username, UserID: p.ID, Token: token, ServerID: s.Credentials.ServerID},
		tokenOnly:   true,
	}
}

func (s *Adapter) serveMultiuser(w http.ResponseWriter, r *http.Request, path string) {
	w.Header().Set("Cache-Control", "private, no-store")
	// Keep the exact public discovery surface, but never enumerate accounts.
	if (eq(path, "System/Ping") && (r.Method == "GET" || r.Method == "HEAD" || r.Method == "POST")) ||
		((eq(path, "System/Info/Public") || eq(path, "QuickConnect/Enabled") || eq(path, "Users/Public")) && r.Method == "GET") ||
		((eq(path, "web") || strings.HasPrefix(strings.ToLower(path), "web/")) && (r.Method == "GET" || r.Method == "HEAD")) {
		s.forPrincipal(identity.Principal{}, "").ServeHTTP(w, r)
		return
	}
	protocol := s.streamProtocol()
	if eq(path, "Users/AuthenticateByName") && r.Method == http.MethodPost {
		var input struct{ Username, Pw, Password string }
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192))
		var extra any
		if dec.Decode(&input) != nil || dec.Decode(&extra) != io.EOF {
			http.Error(w, "Invalid JSON", http.StatusBadRequest)
			return
		}
		if input.Pw == "" {
			input.Pw = input.Password
		}
		p, token, err := s.multiuser.Login(r.Context(), protocol, input.Username, input.Pw)
		if err != nil {
			multiuserError(w, err)
			return
		}
		a := s.forPrincipal(p, token)
		session := a.session()
		session["Id"] = library.ID("directfin-session-v2\x00" + token)
		write(w, M{"User": a.user(), "AccessToken": token, "ServerId": a.Credentials.ServerID, "SessionInfo": session})
		return
	}
	token, _ := requestToken(r)
	if s.playbackGrants != nil && s.servePlaybackGrant(w, r, path, token) {
		return
	}
	p, err := s.multiuser.Resolve(r.Context(), protocol, token)
	if err != nil {
		multiuserError(w, err)
		return
	}
	// Reject every conflicting user-ID query value, even repeated keys or
	// case variants. The legacy adapter enforces user IDs carried in paths.
	for k, values := range r.URL.Query() {
		if eq(k, "UserId") {
			for _, value := range values {
				if value != "" && canonicalID(value) != p.ID {
					http.Error(w, "Forbidden", http.StatusForbidden)
					return
				}
			}
		}
	}
	if eq(path, "Sessions/Logout") {
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", "POST")
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if err := s.multiuser.Logout(r.Context(), protocol, token); err != nil {
			multiuserError(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
		return
	}
	view, err := s.authorizedVideoView(r, p)
	if err != nil {
		multiuserError(w, err)
		return
	}
	// The fresh adapter carries only the verified principal and this request's
	// bearer token. It never mutates the base adapter or shares user state.
	a := s.forPrincipal(p, token)
	a.Store = view
	if s.playbackGrants != nil {
		a.issuePlaybackGrant = func(item, source string) (string, error) {
			return s.playbackGrants.Issue(r.Context(), protocol, token, item, source)
		}
		a.SignedSourceIDs = s.SignedSourceIDs
	}
	a.ServeHTTP(w, r)
}

func multiuserError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, identity.ErrUnauthorized):
		http.Error(w, "Unauthorized", http.StatusUnauthorized)
	case errors.Is(err, identity.ErrBusy), errors.Is(err, identity.ErrSessionLimit):
		w.Header().Set("Retry-After", "2")
		http.Error(w, "Authentication temporarily unavailable", http.StatusTooManyRequests)
	default:
		// Do not expose driver errors, DSNs, usernames or credential material.
		http.Error(w, "Authentication unavailable", http.StatusServiceUnavailable)
	}
}
