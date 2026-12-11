package webauth

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"
)

// OIDCConfig is operator-provided. The callback is derived from the configured
// external HTTPS origin, never from Host, forwarding headers, or a query value.
type OIDCConfig struct {
	Issuer, ClientID, ClientSecret, Origin string
	AllowInsecureHTTP                      bool
}

type discoveredOIDC struct {
	client   *http.Client
	config   oauth2.Config
	verifier *oidc.IDTokenVerifier
	issuer   string
}

// Bound upstream responses and refuse redirects, including from the token
// endpoint, where following a redirect could disclose client credentials.
type limitedOIDCTransport struct{ base http.RoundTripper }

func (t limitedOIDCTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.URL.Scheme != "https" {
		return nil, errors.New("OIDC requires HTTPS")
	}
	resp, err := t.base.RoundTrip(r)
	if err != nil {
		return nil, err
	}
	if resp.ContentLength > 1<<20 {
		resp.Body.Close()
		return nil, errors.New("OIDC response too large")
	}
	body, readErr := io.ReadAll(io.LimitReader(resp.Body, (1<<20)+1))
	resp.Body.Close()
	if readErr != nil || len(body) > 1<<20 {
		return nil, errors.New("invalid or oversized OIDC response")
	}
	resp.Body = io.NopCloser(bytes.NewReader(body))
	return resp, nil
}
func safeOIDCURL(raw string, issuer bool) bool {
	u, err := url.Parse(raw)
	return err == nil && u.Scheme == "https" && u.Hostname() != "" && u.User == nil && u.Opaque == "" && u.Fragment == "" && !strings.ContainsAny(raw, "*\r\n\t ") && u.RawQuery == "" && !u.ForceQuery && (!issuer || !strings.HasSuffix(raw, "/"))
}

// NewOIDC discovers the configured issuer and prepares a reusable verifier.
// All network calls use verified TLS, finite timeouts and no HTTP redirects.
// The library handles signature/issuer/audience/expiry checks; we separately
// validate nonce and authorized party. No identity provider tokens are stored.
func NewOIDC(ctx context.Context, c OIDCConfig) (*OIDCFlow, error) {
	return newDiscoveredOIDC(ctx, c, http.DefaultTransport)
}
func newDiscoveredOIDC(ctx context.Context, c OIDCConfig, transport http.RoundTripper) (*OIDCFlow, error) {
	if _, err := newHandler(nil, c.Origin, c.AllowInsecureHTTP); err != nil || !safeOIDCURL(c.Issuer, true) || c.ClientID == "" || len(c.ClientID) > 256 || c.ClientSecret == "" || len(c.ClientSecret) > 4096 {
		return nil, errors.New("invalid OIDC configuration")
	}
	client := &http.Client{Timeout: 10 * time.Second, Transport: limitedOIDCTransport{transport}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	ctx = oidc.ClientContext(ctx, client)
	p, err := oidc.NewProvider(ctx, c.Issuer)
	if err != nil {
		return nil, ErrOIDCUnavailable
	}
	var metadata struct {
		JWKS string `json:"jwks_uri"`
	}
	endpoints := p.Endpoint()
	if p.Claims(&metadata) != nil || !safeOIDCURL(endpoints.AuthURL, false) || !safeOIDCURL(endpoints.TokenURL, false) || !safeOIDCURL(metadata.JWKS, false) {
		return nil, ErrOIDCUnavailable
	}
	// Keycloak confidential clients support client_secret_basic. Avoid auth-style
	// auto-probing (which can send credentials in more than one request).
	endpoints.AuthStyle = oauth2.AuthStyleInHeader
	verifier := p.VerifierContext(oidc.ClientContext(context.Background(), client), &oidc.Config{ClientID: c.ClientID, SupportedSigningAlgs: []string{"RS256"}})
	d := &discoveredOIDC{client: client, issuer: c.Issuer, verifier: verifier, config: oauth2.Config{ClientID: c.ClientID, ClientSecret: c.ClientSecret, Endpoint: endpoints, RedirectURL: c.Origin + oidcCallbackPath, Scopes: []string{oidc.ScopeOpenID, "profile", "email"}}}
	return newOIDCFlow(c.Origin, c.Issuer, d), nil
}
func (d *discoveredOIDC) authorizationURL(state, nonce, verifier string) string {
	return d.config.AuthCodeURL(state, oidc.Nonce(nonce), oauth2.S256ChallengeOption(verifier))
}
func (d *discoveredOIDC) exchange(ctx context.Context, code, verifier, nonce string) (VerifiedIdentity, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	ctx = oidc.ClientContext(ctx, d.client)
	token, err := d.config.Exchange(ctx, code, oauth2.VerifierOption(verifier))
	if err != nil {
		return VerifiedIdentity{}, ErrOIDCUnavailable
	}
	raw, ok := token.Extra("id_token").(string)
	if !ok || raw == "" || len(raw) > 65536 {
		return VerifiedIdentity{}, ErrOIDCRejected
	}
	id, err := d.verifier.Verify(ctx, raw)
	if err != nil || id.Issuer != d.issuer || !sameOIDCValue(nonce, id.Nonce) || id.Subject == "" || len(id.Subject) > 255 || id.IssuedAt.IsZero() || id.IssuedAt.After(time.Now().Add(time.Minute)) {
		return VerifiedIdentity{}, ErrOIDCRejected
	}
	if id.AccessTokenHash != "" && id.VerifyAccessToken(token.AccessToken) != nil {
		return VerifiedIdentity{}, ErrOIDCRejected
	}
	var claims struct {
		Username        string   `json:"preferred_username"`
		Name            string   `json:"name"`
		Email           string   `json:"email"`
		EmailVerified   bool     `json:"email_verified"`
		Groups          []string `json:"groups"`
		AuthorizedParty string   `json:"azp"`
	}
	if id.Claims(&claims) != nil || (claims.AuthorizedParty != "" && claims.AuthorizedParty != d.config.ClientID) || (len(id.Audience) > 1 && claims.AuthorizedParty != d.config.ClientID) || len(claims.Username) > 256 || len(claims.Name) > 256 || len(claims.Email) > 320 || len(claims.Groups) > 256 {
		return VerifiedIdentity{}, ErrOIDCRejected
	}
	for _, g := range claims.Groups {
		if len(g) > 256 {
			return VerifiedIdentity{}, ErrOIDCRejected
		}
	}
	return VerifiedIdentity{Issuer: id.Issuer, Subject: id.Subject, Username: claims.Username, Name: claims.Name, Email: claims.Email, EmailVerified: claims.EmailVerified, Groups: claims.Groups}, nil
}
