# Multiuser development — Phase 1

This is a development-only persistence foundation. Existing single-user authentication is unchanged. No new environment variables enable multiuser login yet; there is deliberately no partial runtime authentication mode. Do not use the development database for real accounts until the authentication and authorization phases are complete.

## Storage

- `internal/identity.Store` is the shared contract for bbolt and PostgreSQL. It supports create, lookup by immutable user ID or canonical username, and optimistic revision-checked updates. Account deletion and administrative listing are deferred until their authorization policies are implemented.
- bbolt: use a dedicated private local directory (0700) and an absolute filename; the file must be 0600. Do not use media roots, the disposable index cache, or a shared network filesystem. Only one process may open the file. Back up the database with a consistent snapshot or while closed.
- PostgreSQL: use a dedicated database and least-privilege service role with permissions to create the initial Directfin tables. Configure verified TLS for remote connections (`sslmode=verify-full` and the appropriate trusted CA). Use a separate disposable database for integration tests. The schema initializer serializes initialization using a transaction advisory lock. Do not share the development database with other applications. Back up and protect both backends as credential storage.
- User IDs are random UUIDv4-compatible 32-character strings. Usernames are immutable, ASCII, canonical lowercase, and unique. Passwords use independently salted Argon2id hashes; they are never stored as plaintext or exposed in public JSON. No password is also a valid state (future OIDC-only accounts). Authentication will require bounded concurrent hashing, rate limits, and disabled-user checks before being enabled.
- Schema version 1 contains account records only. OIDC identities, sessions, per-API credentials, permissions, and revocation are later migrations. Both storage drivers use the same contract tests. No database is opened by the running Directfin server in Phase 1.

## Dependencies and validation

Use the supported Go toolchain (currently CI and the container builder use Go 1.27). Resolve and commit the module manifests before running CI or building the container:

```sh
go get go.etcd.io/bbolt@v1.5.1 github.com/jackc/pgx/v5@v5.13.0 golang.org/x/crypto@v0.61.0
go mod tidy
go test -v ./internal/identity
go test ./...
go test -race ./...
go vet ./...
```

Dependency versions must pass the existing govulncheck gate. The new dependencies may raise the minimum Go version in go.mod; review that change and commit both go.mod and go.sum. The builder now copies both manifests. Existing single-user binaries still do not import the identity package in this phase.

Run the PostgreSQL contract using a **dedicated disposable database**; the test intentionally creates tables and persistent sample user rows, not a production migration. Supply `DIRECTFIN_TEST_POSTGRES_URL` from a private environment (do not commit a DSN):

```sh
# Set DIRECTFIN_TEST_POSTGRES_URL to your disposable PostgreSQL database URL.
go test -race -count=1 -v ./internal/identity
```

Without that variable, the PostgreSQL contract explicitly skips. Repeat with a fresh database or reuse the disposable test database. The bbolt contract always runs.

## Planned API connection center

The profile must distinguish globally enabled APIs from per-user permissions and unsupported authentication methods. Each enabled API will show its externally configured connection URL, username if relevant, credential type, client setup guidance and copy controls. Never derive public URLs from an untrusted Host header. Passwords cannot be retrieved after hashing: offer set/reset and copy during entry or immediately after generation. Generated bearer tokens are shown once, stored as hashes, independently revocable, and never placed in logs. Legacy Subsonic salted-MD5 authentication needs a separate generated, recoverable application password protected by authenticated encryption with a dedicated key; support is deferred until the protocol security design and client compatibility are tested. DLNA is shared LAN access, not a per-user API. Existing shared Plex and DLNA access must not bypass multiuser permissions when the mode is activated.

Next: shared authentication principal and token storage, adapter-by-adapter authorization and isolation tests, then OIDC and the profile/admin UI. Production mode stays disabled until all enabled adapters enforce user authorization, including signed playback and Cast URLs.

## Phase 2a — shared authentication and session storage

Phase 2a migrates the development-only identity store to schema version 2 in both drivers. Back up the database before opening it with the new code; schema v1 binaries will refuse v2 databases. Existing account records are retained. No new environment variables or live authentication paths are enabled yet. The server still runs in legacy single-user mode.

- `identity.Service` is a shared, process-local authentication service. Password verification uses Argon2id with a two-operation concurrency cap (up to 128 MiB of Argon2 working memory) and a global token bucket of 20 initial attempts, replenished at one every two seconds. Unknown, disabled and passwordless accounts perform dummy hashing for valid-length attempts. The rate limit is not distributed; enforce proxy limits as appropriate. A future password-setting route must use bounded hashing too.
- Jellyfin and Emby sessions use random 256-bit bearer secrets and persist only SHA-256 digests, immutable user IDs, protocol, account revision and expiration. Tokens expire after 30 days; there is no automatic renewal yet. Tokens cannot cross protocols; logout deletes one session. At most 32 current sessions per account across both protocols; creation atomically checks the account revision and prunes expired or stale records. Any user-record update conservatively invalidates all existing sessions, including display-name changes. Token resolution checks the database on each request and never falls back to shared credentials on storage failure. In-flight requests are not interrupted by revocation.
- Do not expose storage records or raw database errors to HTTP clients. Only the credential issuance response should contain the raw token. The service is not yet connected to HTTP handlers, streaming grants, OIDC, profiles or application-password authentication. Do not enable multiuser access until all enabled routes have been reviewed and tested.

Run the same `go test -race -count=1 -v ./internal/identity` command with the disposable PostgreSQL URL exported to exercise both session contracts. The bbolt migration test creates a v1 fixture with an existing account. For a PostgreSQL migration check, reuse your existing disposable Phase 1 database, confirm its version is 1 before running tests, then verify version 2 and that the pre-existing users still exist. Reusing the test database intentionally preserves old test rows. The database schema is not a production migration yet.

## Phase 2b — MediaBrowser adapter boundary

`mediabrowser.NewMultiuserAdapter` builds an isolated Jellyfin/Emby adapter around the same `identity.Service` and media index. This constructor is intentionally **not called by server startup** yet. No environment variable activates it. The existing single-user paths remain unchanged. The adapter resolves the current principal from the database on every protected request, passes only that principal and bearer token to a fresh request-local adapter, rejects conflicting user IDs (including duplicate query parameters), and supports `POST /Sessions/Logout`. Admin roles do not grant MediaBrowser administrative privileges. Public discovery remains available, but account lists are empty and public artwork is disabled in the isolated adapter. Failed or disabled accounts and database errors never fall back to shared credentials. HTTP responses do not contain raw storage errors.

Playback in this test-only adapter currently requires an authenticated request using the ordinary bearer token, including for range requests. It does not issue or accept legacy signed grants or signed media source IDs. Headerless playback clients will require the user-bound, revocable grants in Phase 2c before multiuser activation. Per-user library permissions and all other adapters are still pending. Do not expose this incomplete multiuser mode in production. No database migration or dependency changes are needed for Phase 2b.

Run `go test -race -count=1 -v ./internal/api/mediabrowser` with the disposable `DIRECTFIN_TEST_POSTGRES_URL` exported to exercise both drivers. These tests create persistent unique test accounts in PostgreSQL; never use a production database. The bbolt test uses a private temporary file. Run the full existing Go and JavaScript regression suites as well.

## Phase 2c.1 — Revocable playback capabilities

`NewMultiuserAdapterWithGrants` adds headerless playback to the development-only adapter using a private signing secret of at least 32 bytes. The older token-only constructor still works. The new `df3` capabilities contain a session digest (not its bearer token), and authenticate the protocol, item ID, exact file/source ID and expiration using HMAC-SHA-256. They expire after at most 12 hours or when the session is no longer valid, whichever comes first. Jellyfin can optionally carry the same capability in a `dfsrc2` media source ID. Emby uses a scoped URL. Grants authorize GET/HEAD on only the original indexed file, including Range requests. They cannot authorize artwork, metadata, logout or another API. A valid user token may also be used for normal direct playback. Signed source requests carrying a bearer must resolve to the same user.

Each redemption checks current account revision and session state in the configured database. Logout, disabling a user, password changes and session expiration invalidate subsequent requests; in-progress streams are not interrupted. A database outage fails closed. Never log signed URLs or query parameters; capabilities are bearer credentials. Keep the signing secret private and stable across restarts; rotating it invalidates existing grants. Existing shared-account `df1`/`dfsrc1` grants remain rejected in the multiuser adapter.

No schema migration or dependency changes. Server startup is still unchanged; Phase 2c.2 will add explicit database configuration and reject APIs not yet migrated. Run `go test -race -count=1 -v ./internal/identity ./internal/api/mediabrowser` with the disposable PostgreSQL DSN set, then the full regression suite. The HTTP tests exercise both stores and preserve the original token-only contract.
