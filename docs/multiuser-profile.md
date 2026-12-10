# Multiuser profile and connection center (Phase 4a)

With multiuser Web enabled, the library's **Account / Sign out** link opens
`/browse/auth/session`. No new settings, packages or schema migrations are
required. Local and OIDC web authentication use the same profile route.

- Users see their own display name, role, username and whether a media password
  is set. Password hashes, existing passwords and session tokens are never shown.
- An authenticated user with no password can set their first media password.
  To change an existing password, they must provide the current Directfin media
  password, not the Keycloak password. Both new-password fields must match.
  Passwords are 12–1024 bytes; line breaks and NUL are disallowed for new values.
  Operator CLI `user passwd` remains the recovery path for forgotten passwords.
- Copy the new password before submitting if desired. HTTPS supports clipboard
  access when the browser permits it; HTTP development has a manual-copy fallback.
  Clipboard content is outside Directfin's control; clear it after use.
- Successful changes increment the account revision and revoke all of that
  account's Directfin web and media sessions, including playback grants. Already
  open stream responses are not interrupted. Sign in again and update media
  clients. Other accounts are unaffected. Keycloak's own session is not revoked.
- Jellyfin and Emby use the same Directfin username and media password. The
  connection center shows configured-origin URLs with `/jellyfin` and `/emby`
  prefixes on the shared listener. Ensure your proxy forwards those prefixes.
  Clients that cannot use a base path can use an appropriate configured dedicated
  listener or the shared root when the corresponding protocol owns that root.
  These are configuration-derived addresses, not externally probed URLs.
- Disabled APIs are not usable. No additional music, Plex, DLNA or Cast routes
  are enabled by this change. All users still see the same indexed library;
  per-user library permissions, administrator management and recovery via fresh
  SSO reauthentication are later phases.

Security: profile reads and changes require a valid web cookie, not a media
bearer token. Changes are POST-only, exact-origin and CSRF checked. The account
is derived from the session; requests never choose a target user. Password
hashing shares the existing bounded rate/concurrency controls. Database failures
fail closed. The password change is an optimistic revision-checked update;
concurrent account changes cannot be silently overwritten. The HTTP development
opt-in remains intended for isolated development only.

## Tests

Run `go test -race -count=1 -v ./internal/identity ./internal/api/webauth ./internal/server`
with `DIRECTFIN_TEST_POSTGRES_URL` pointing to a disposable database. The
profile contract is tested against both bbolt and PostgreSQL. Browser form tests
cover both HTTPS and explicit HTTP mode. The existing live adapter integration
contract now verifies profile rendering and password rotation.
