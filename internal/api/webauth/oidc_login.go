package webauth

import (
	"context"
	"directfin/internal/identity"
	"errors"
	"net/http"
	"net/url"
)

type oidcLogin interface {
	LoginVerified(context.Context, identity.OIDCClaims) (identity.Principal, string, error)
}

// NewWithOIDC connects verified callbacks to database-backed web sessions.
// The live server deliberately does not mount this handler until Phase 3d.
func NewWithOIDC(service *identity.Service, origin string, flow *OIDCFlow, policy identity.OIDCPolicy, localLogin bool, allowHTTP ...bool) (*Handler, error) {
	h, err := New(service, origin, allowHTTP...)
	if err != nil {
		return nil, err
	}
	if flow == nil || flow.origin != origin || flow.issuer != policy.Issuer {
		return nil, errors.New("OIDC flow and policy must match configured origin and issuer")
	}
	login, err := identity.NewOIDCAuthenticator(service, policy)
	if err != nil {
		return nil, err
	}
	// The discovered authorization endpoint is operator-trusted. Extract its
	// HTTPS origin for browsers that enforce CSP form-action on redirects.
	u, err := url.Parse(flow.provider.authorizationURL("validation", "validation", "validation"))
	if err != nil || u.Scheme != "https" || u.User != nil || u.Opaque != "" {
		return nil, errors.New("invalid OIDC authorization endpoint")
	}
	for _, ch := range u.Host {
		if !(ch >= 'a' && ch <= 'z' || ch >= 'A' && ch <= 'Z' || ch >= '0' && ch <= '9' || ch == '.' || ch == '-' || ch == ':' || ch == '[' || ch == ']') {
			return nil, errors.New("invalid OIDC authorization host")
		}
	}
	if _, err = newHandler(nil, "https://"+u.Host); err != nil {
		return nil, errors.New("invalid OIDC authorization origin")
	}
	h.authorizationOrigin = "https://" + u.Host
	h.oidc, h.oidcLogin, h.localDisabled = flow, login, !localLogin
	return h, nil
}
func (h *Handler) serveOIDC(w http.ResponseWriter, r *http.Request) {
	// Do not replace an active session (including another tab's login). Account
	// switching must first sign out. Backend errors must not trigger a fallback.
	if _, err := h.ResolveRequest(r); err == nil {
		http.Redirect(w, r, h.postLoginPath(), http.StatusSeeOther)
		return
	} else if !errors.Is(err, identity.ErrUnauthorized) {
		authError(w, err)
		return
	}
	if r.URL.Path == oidcStartPath {
		h.oidc.Start(w, r)
		return
	}
	id, err := h.oidc.Callback(w, r)
	if errors.Is(err, ErrOIDCRejected) {
		http.Error(w, "OIDC authentication rejected", http.StatusUnauthorized)
		return
	}
	if err != nil {
		http.Error(w, "OIDC authentication unavailable", http.StatusServiceUnavailable)
		return
	}
	_, token, err := h.oidcLogin.LoginVerified(r.Context(), identity.OIDCClaims{Key: identity.OIDCKey{Issuer: id.Issuer, Subject: id.Subject}, Username: id.Username, Name: id.Name, Groups: id.Groups})
	if err != nil {
		authError(w, err)
		return
	}
	h.cookie(w, sessionCookie, token, identity.WebSessionTTL)
	h.clearCookie(w, csrfCookie)
	http.Redirect(w, r, h.postLoginPath(), http.StatusSeeOther)
}

// Local sign-in and sign-out invalidate pending SSO transactions from that browser.
func (h *Handler) cancelOIDC(w http.ResponseWriter, r *http.Request) {
	if h.oidc == nil {
		return
	}
	binding := h.readCookie(r, oidcCookie)
	if !validOIDCValue(binding) {
		return
	}
	h.oidc.mu.Lock()
	for state, a := range h.oidc.pending {
		if sameOIDCValue(binding, a.binding) {
			delete(h.oidc.pending, state)
		}
	}
	h.oidc.mu.Unlock()
	h.clearCookie(w, oidcCookie)
}
