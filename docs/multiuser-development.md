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
