# Multiuser Web — Phase 3d

This phase mounts the local/SSO authentication handlers and the read-only video browser on the live server. No schema migration or module changes are required. Back up the schema v4 identity database before testing any new deployment.

## Local web login first

Use the existing multiuser database settings, signing secret and video mounts. For example:

```yaml
DIRECTFIN_MULTIUSER_ENABLED: "true"
DIRECTFIN_API_JELLYFIN: "true"
DIRECTFIN_API_EMBY: "true"
DIRECTFIN_API_WEB: "true"
DIRECTFIN_WEB_ORIGIN: https://directfin.example.com
DIRECTFIN_LOCAL_LOGIN_ENABLED: "true"
DIRECTFIN_OIDC_ENABLED: "false"
DIRECTFIN_API_SUBSONIC: "false"
DIRECTFIN_REMOTE_MUSIC_ENABLED: "false"
DIRECTFIN_API_PLEX: "false"
DIRECTFIN_API_DLNA: "false"
DIRECTFIN_API_CAST: "false"
DIRECTFIN_PUBLIC_ARTWORK: "false"
DIRECTFIN_EMBY_PUBLIC_USER: "false"
```

Replace the example origin with the browser-visible HTTPS origin (no path). It is used for exact Origin checks and redirects, never inferred from proxy headers. HTTPS can terminate at the reverse proxy; do not expose the HTTP backend to the internet. Cookies are Secure by default; see the explicit development HTTP mode below. A Web-only deployment is supported when Jellyfin and Emby are both disabled. Existing single-user Web deployments continue using HTTP Basic and their existing signed URLs.

Open `/browse/` using HTTPS. Local login uses an existing account and its media password. Each successful login redirects to the library. The account link shows the current username and a CSRF-protected sign-out form. The logo, stylesheet, browser JavaScript and favicon are public static assets; media, artwork, search and library pages require a current browser session. Music and Cast routes remain disabled. Direct video URLs have no token or grant, use same-origin cookies, and revalidate the session on each GET/HEAD or Range request. A copied URL is not a standalone bearer grant. Old grants, Basic authentication, API tokens and query tokens cannot authorize the browser. Revocation affects subsequent requests, not an already-running response. All active users currently see the same read-only video library; per-library permissions and profile/admin management are later phases.

## Keycloak

After confirming local login, add:

```yaml
DIRECTFIN_OIDC_ENABLED: "true"
DIRECTFIN_OIDC_ISSUER: https://auth.example.com/realms/exampleRealm
DIRECTFIN_OIDC_CLIENT_ID: directfin
DIRECTFIN_OIDC_CLIENT_SECRET: YOUR_PRIVATE_CLIENT_SECRET
DIRECTFIN_OIDC_PROVISIONING: self
DIRECTFIN_OIDC_ALLOWED_GROUP: /directfin
DIRECTFIN_OIDC_ADMIN_GROUP: /directfin-admin
DIRECTFIN_LOCAL_LOGIN_ENABLED: "true"
```

The issuer must exactly match discovery and signed ID tokens. Register the exact redirect URI `https://directfin.example.com/browse/auth/oidc/callback` with the confidential Keycloak client. `DIRECTFIN_OIDC_REDIRECT_URI` is optional; if set, it must match that derived URI exactly. Enable standard flow, PKCE S256 and RS256; turn off direct access grants and implicit flow. Map full group paths into the ID token's `groups` claim. The default provisioning mode is `linked-only`; self requires an explicit allowed group or the explicit realm-wide provisioning opt-in described below. Admin mapping is authoritative at successful SSO login when configured. Group removal is not pushed to existing sessions; disable the Directfin account for immediate revocation on subsequent requests.

Directfin discovers the IdP during startup with verified TLS and bounded timeouts. Discovery failure prevents startup (no silent fallback); test this intentionally, including the effect on the media APIs. The existing CA bundle supports publicly trusted issuers. A private CA requires a properly trusted certificate bundle; do not disable TLS checks. Keep the client secret and database DSN in private environment configuration. Never log cookies, authorization codes, callback query strings, signed URLs or tokens.

Use `user link-oidc USER ISSUER SUBJECT` to explicitly link an existing local account before its first SSO login; obtain the exact subject for the Directfin client from trusted Keycloak administration. Do not link by email or username. A self-provisioned user has no media password until an operator sets it (profile UI comes later). Local web login may be disabled with `DIRECTFIN_LOCAL_LOGIN_ENABLED=false` once SSO works. Media-client passwords remain usable. Directfin logout revokes its session only, not the Keycloak SSO session.

## Reverse proxy

For Directfin-owned authentication, the reverse proxy must forward `/browse`, `/browse/`, and all `/browse/*` routes (including the callback, login, assets, Range media and artwork requests) without imposing an additional login redirect. In Pomerium use a narrowly scoped route/path policy allowing unauthenticated access to those paths at the proxy, with Directfin enforcing authentication internally. Preserve the external HTTPS origin, Origin header, cookies, methods, Range and Set-Cookie headers; never cache private responses. Do not open unrelated admin or metrics routes. Existing media API routing stays unchanged. Redact query strings and credentials from access logs; the callback contains a short-lived code and state. Test both allowed and denied Keycloak users.

## Tests

Export the dedicated disposable `DIRECTFIN_TEST_POSTGRES_URL`, then run:

```sh
go test -race -count=1 -v ./internal/config ./internal/server ./internal/api/web ./internal/api/webauth ./internal/identity
go test ./...
go test -race ./...
go vet ./...
govulncheck ./...
node --test tests/*.test.cjs
```

`TestMultiuserWebConfig`, `TestLibraryLandingAndBranding`, `TestMultiuserWebBolt` and `TestMultiuserWebPostgres` cover configuration, branding, login and routing, browser/media token separation, old signed URL rejection, authenticated search and artwork, Range requests, independent sessions, logout, disabled accounts and database outage. PostgreSQL tests create unique persistent test rows. Never run against production. Real Keycloak/Pomerium and browser playback must be tested separately.

## Explicit development HTTP and realm-wide OIDC provisioning

Use `DIRECTFIN_WEB_ALLOW_INSECURE_HTTP=true` only on an isolated development machine with an exact `http://` origin. Session, CSRF and OIDC transaction cookies use separate development names without Secure; HttpOnly, SameSite=Lax, exact Origin validation and CSRF checks remain. HTTP exposes passwords, cookies and callback traffic to interception or modification: never use production credentials or databases, and do not publish this listener. The IdP discovery, exchange and JWKS endpoints still require verified HTTPS. Register the exact HTTP callback with the IdP if its policy permits it. HTTPS remains the default even when the opt-in is set.

To permit all otherwise eligible users authenticated by the configured OIDC client to self-provision, set `DIRECTFIN_OIDC_PROVISIONING=self`, `DIRECTFIN_OIDC_ALLOWED_GROUP=` and `DIRECTFIN_OIDC_ALLOW_ALL_USERS=true`. Set `DIRECTFIN_OIDC_ADMIN_GROUP=/directfin` to map that group to administrators; all other users become members. A nonempty allowed group still takes precedence, even with the opt-in. Disabled accounts and username collisions remain rejected. The provider must be configured to restrict client access as appropriate. No schema change.
