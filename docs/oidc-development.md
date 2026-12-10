# Phase 3b — OIDC authorization flow

Development-only: the OIDC flow is not mounted by server startup. Keep `DIRECTFIN_API_WEB=false` in multiuser mode. This phase verifies an external identity and returns verified claims to a future account provisioning layer; it deliberately does not create users, link accounts, assign roles, or issue Directfin sessions. No schema changes or new runtime environment variables. Local web login and Jellyfin/Emby sessions are unchanged.

## Configuration contract

`webauth.NewOIDC(ctx, webauth.OIDCConfig{Issuer, ClientID, ClientSecret, Origin})` discovers a single operator-configured issuer. The issuer and external Directfin origin must use HTTPS; no trailing slash, credentials or query parameters in the issuer. The origin has no path. The redirect URI is exactly `<Origin>/browse/auth/oidc/callback`. Never infer it from forwarded headers or Host. Provider endpoints must be HTTPS. The HTTP client uses the system trust store, ten-second request timeout, no redirects and at most 1 MiB of response data. ID tokens are verified with the maintained go-oidc library, restricted to RS256 in this initial Keycloak-oriented phase. Confidential clients authenticate at the token endpoint with client_secret_basic; providers requiring a different signing algorithm or client authentication method are not yet supported. No discovery, token exchange or JWKS requests take place in the existing running server.

`OIDCFlow.Start` handles POST `/browse/auth/oidc/start` with the existing login CSRF cookie/form and exact external Origin. Four independent random 256-bit values protect state, browser binding, nonce and PKCE verifier; authorization uses code flow and S256. Only the browser binding is in a Secure, HttpOnly, SameSite=Lax host-only cookie. The verifier is never placed in the URL. Pending state lives in process memory for five minutes, capped at 256 entries, and is pruned on new attempts or callback. Starting another attempt in the same browser invalidates the earlier one. Restarting the process invalidates all pending attempts. There is no background cleanup worker or persistent transaction table. Four simultaneous token exchanges are allowed; busy callbacks must start a fresh attempt. A future reverse proxy should rate-limit the start path; deployments must currently use a single Directfin instance for browser authentication or preserve instance affinity across an authorization transaction.

`OIDCFlow.Callback` handles GET `/browse/auth/oidc/callback`. It consumes a matching state/browser binding before exchanging the code, including failed or denied callbacks, and clears the transaction cookie. If the authorization response includes `iss`, it must equal the configured issuer. The method returns a `VerifiedIdentity` or a sanitized error, rather than rendering claims or issuing an application session; the future route wrapper must handle its result explicitly. Token verification checks signature, issuer, audience, expiry, nonce, subject, issued-at and authorized party. When present, `at_hash` must match the access token. ID/access/refresh tokens and claims must never be logged or persisted by this phase. Do not log callback queries or authorization URLs. Only the pair `(issuer, subject)` is an identity key. Username, email (even when verified), name and group claims are not sufficient to link an existing local account or assign privileges without an explicit authorization policy.

## Prepare Keycloak (not yet a live test)

Create an OpenID Connect confidential client named `directfin`, with client authentication and Standard Flow enabled. Disable implicit flow, direct access grants and service accounts unless a separate documented use requires them. Use RS256 ID-token signatures and require S256 PKCE. Register only the exact future HTTPS callback, e.g. `https://directfin.example.com/browse/auth/oidc/callback`; do not use a wildcard. Use the realm's public issuer URL, e.g. `https://auth.example.com/realms/exampleRealm`, which must exactly match the discovery issuer. Include `preferred_username` and, when ready for Phase 3c, a Group Membership mapper in the ID token named `groups` with full paths, e.g. `/directfin` and `/directfin-admin`. The current flow requests `openid profile email`; make the groups mapper part of a default client scope or client-specific mapper so no extra requested scope is needed. Keep the client secret private. Live configuration and the SSO button arrive in subsequent phases. The callback is not reachable through the existing runtime yet.

## Dependencies and tests

Use the supported Go toolchain (CI and Containerfile use Go 1.27). Resolve the additional dependencies and commit both module manifests. Review resolved versions and run the existing vulnerability gate:

```sh
go get github.com/coreos/go-oidc/v3@v3.22.0 golang.org/x/oauth2@v0.38.0
go mod tidy
go test -race -count=1 -v ./internal/api/webauth ./internal/identity
go test ./...
go test -race ./...
go vet ./...
govulncheck ./...
node --test tests/*.test.cjs
```

`TestOIDCFlow` exercises CSRF, cookies, state consumption, expiration, replay, concurrent callbacks and issuer mix-up rejection using a mock provider. `TestOIDCPendingLimit` checks bounded transaction storage. `TestOIDCProviderVerification` uses a local TLS server as an identity provider, real RSA-signed JWTs, OIDC discovery/JWKS and token exchange with the actual libraries. It tests valid identity claims, PKCE and rejection of invalid signatures, issuer, audience, nonce, expiry, authorized party, subject, issued-at and access-token hash. These do not need a live Keycloak instance. Keep the disposable PostgreSQL test DSN set for the existing backend regression tests. No changes to deployment configuration are needed until live integration.

Phase 3c extends this flow with account provisioning and browser sessions; see [OIDC provisioning](oidc-provisioning-development.md). The server still does not mount it.
