package config

import (
	"errors"
	"net/url"
	"os"
	"strings"
)

// WebAuthConfig is used only by the multiuser browser. The public origin is
// Config.WebOrigin; never derive an auth redirect from a request header.
type WebAuthConfig struct {
	LocalLogin, OIDCEnabled                bool
	SetupToken                             string
	AllowInsecureHTTP, AllowAllUsers       bool
	Issuer, ClientID, ClientSecret         string
	Provisioning, AllowedGroup, AdminGroup string
	RedirectURI                            string
}

func (c *Config) loadWebAuth() error {
	c.WebAuth.SetupToken = os.Getenv("DIRECTFIN_SETUP_TOKEN")
	var err error
	c.WebAuth.AllowInsecureHTTP, err = APIEnabled("DIRECTFIN_WEB_ALLOW_INSECURE_HTTP", false)
	if err != nil {
		return err
	}
	c.WebAuth.AllowAllUsers, err = APIEnabled("DIRECTFIN_OIDC_ALLOW_ALL_USERS", false)
	if err != nil {
		return err
	}
	c.WebAuth.LocalLogin, err = APIEnabled("DIRECTFIN_LOCAL_LOGIN_ENABLED", true)
	if err != nil {
		return err
	}
	c.WebAuth.OIDCEnabled, err = APIEnabled("DIRECTFIN_OIDC_ENABLED", false)
	if err != nil {
		return err
	}
	if c.WebAuth.OIDCEnabled {
		c.WebAuth.Issuer = os.Getenv("DIRECTFIN_OIDC_ISSUER")
		c.WebAuth.ClientID = os.Getenv("DIRECTFIN_OIDC_CLIENT_ID")
		c.WebAuth.ClientSecret = os.Getenv("DIRECTFIN_OIDC_CLIENT_SECRET")
		c.WebAuth.Provisioning = Env("DIRECTFIN_OIDC_PROVISIONING", "linked-only")
		c.WebAuth.AllowedGroup = os.Getenv("DIRECTFIN_OIDC_ALLOWED_GROUP")
		c.WebAuth.AdminGroup = os.Getenv("DIRECTFIN_OIDC_ADMIN_GROUP")
		c.WebAuth.RedirectURI = os.Getenv("DIRECTFIN_OIDC_REDIRECT_URI")
	}
	return nil
}

func (c Config) validateWebAuth() error {
	a := c.WebAuth
	if a.SetupToken != "" && (!c.Web || !a.LocalLogin || !validSetupToken(a.SetupToken) || strings.EqualFold(a.SetupToken, c.TokenSecret) || strings.EqualFold(a.SetupToken, c.SubsonicEncryptionKey) || a.SetupToken == a.ClientSecret || a.SetupToken == c.MetricsToken) {
		return errors.New("DIRECTFIN_SETUP_TOKEN requires Web, local login and an independent random 64-character hex token")
	}
	if !c.Web {
		if a.OIDCEnabled {
			return errors.New("DIRECTFIN_OIDC_ENABLED requires DIRECTFIN_API_WEB=true")
		}
		return nil
	}
	origin, err := baseURL(c.WebOrigin)
	if err != nil || origin != c.WebOrigin || (!strings.HasPrefix(origin, "https://") && !(a.AllowInsecureHTTP && strings.HasPrefix(origin, "http://"))) {
		return errors.New("multiuser Web requires DIRECTFIN_WEB_ORIGIN set to the external HTTPS origin (HTTP requires DIRECTFIN_WEB_ALLOW_INSECURE_HTTP=true)")
	}
	if !a.LocalLogin && !a.OIDCEnabled {
		return errors.New("multiuser Web requires local login or OIDC")
	}
	if !a.OIDCEnabled {
		return nil
	}
	u, err := url.Parse(a.Issuer)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.Opaque != "" || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || strings.HasSuffix(a.Issuer, "/") || len(a.Issuer) > 1024 || strings.ContainsAny(a.Issuer, "*\x00\r\n\t ") {
		return errors.New("DIRECTFIN_OIDC_ISSUER must be an exact HTTPS issuer without a trailing slash")
	}
	if a.ClientID == "" || len(a.ClientID) > 256 || a.ClientSecret == "" || len(a.ClientSecret) > 4096 || placeholder(a.ClientSecret) {
		return errors.New("DIRECTFIN_OIDC_CLIENT_ID and private CLIENT_SECRET are required")
	}
	if a.Provisioning != "self" && a.Provisioning != "linked-only" {
		return errors.New("DIRECTFIN_OIDC_PROVISIONING must be self or linked-only")
	}
	if a.Provisioning == "self" && a.AllowedGroup == "" && !a.AllowAllUsers {
		return errors.New("self-provisioning requires DIRECTFIN_OIDC_ALLOWED_GROUP or explicit DIRECTFIN_OIDC_ALLOW_ALL_USERS=true")
	}
	for _, g := range []string{a.AllowedGroup, a.AdminGroup} {
		if len(g) > 256 || strings.TrimSpace(g) != g || strings.ContainsAny(g, "\x00\r\n\t") {
			return errors.New("invalid OIDC group setting")
		}
	}
	if a.RedirectURI != "" && a.RedirectURI != c.WebOrigin+"/browse/auth/oidc/callback" {
		return errors.New("DIRECTFIN_OIDC_REDIRECT_URI must match the external web origin plus /browse/auth/oidc/callback")
	}
	return nil
}
