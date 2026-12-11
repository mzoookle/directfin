# Multiuser administration

The account page links administrators to `/browse/auth/admin`. The admin role
is still assigned by the operator or the configured OIDC administrator group
on successful SSO login. No new configuration, database migration or service
is required. Existing HTTP development opt-in remains supported.

The directory is sorted by username and paginated (50 accounts per page).
It shows account role, enabled/disabled state and whether a password exists.
It never displays password hashes, tokens or provider credentials.

Member actions:

- Disable: block future authentication and invalidate current sessions.
- Enable: permit authentication again; old sessions remain invalid.
- Revoke: invalidate all Directfin sessions and playback grants for that user.
- Reset password: set a new media password (12–1024 bytes, no CR/LF/NUL).
  Confirm it, share it privately, and ask the user to change it afterward.
  There is no enforced first-login password-change policy yet. This also
  replaces the local web password if local login is enabled.

All actions use the administrator's web session, POST, exact Origin and CSRF
validation. Database transactions recheck the administrator's current account
role, revision and session plus the target account revision. A stale form
returns 409. Actions increment the target's existing revision, so no migration
is needed. In-flight responses are not forcibly terminated; later requests and
seeks fail authentication. Revoking a Directfin session does not revoke the
identity-provider session; a permitted user can sign in again. Disable the
account to block subsequent sign-in. Group membership changes take effect on
successful SSO login, not continuously.

Administrator accounts (including the caller) cannot be modified by this
UI. Use the existing operator CLI for administrator password or status changes,
and Keycloak for group-mapped roles. Account creation, deletion, role editing,
OIDC linking, individual session listing and forced password change are not
part of this dashboard. The CLI remains available. Database failures fail closed.

Run `go test -race -count=1 -v ./internal/identity ./internal/api/webauth ./internal/server`.
Set DIRECTFIN_TEST_POSTGRES_URL to a disposable database to run PostgreSQL tests.
Verify member and administrator access in both local and SSO sessions, and
confirm that other users' playback is unaffected by a member reset or revocation.
