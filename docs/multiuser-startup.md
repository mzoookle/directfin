# Multiuser development — Phase 2c.2

This is the first runnable multiuser development configuration, not a production-ready release. It supersedes earlier statements in multiuser-development.md that the adapter is not wired into startup. All users currently have access to the same indexed video libraries; fine-grained library permissions, OIDC, profiles and music authentication are not implemented yet.

Legacy single-user mode remains the default and does not open a database. Multiuser mode requires at least one of Jellyfin or Emby. Web, Subsonic, Plex, DLNA, Cast, remote music, public artwork and public user discovery must remain disabled. Invalid combinations fail startup; there is no fallback to the shared account. The existing token secret is used only as the playback signing secret in this mode. Generate a new private value with `openssl rand -hex 32` and keep it stable across restarts. Use HTTPS and redact query strings/authorization headers at the reverse proxy. Never use a publicly accessible development instance.

## Configuration

```yaml
DIRECTFIN_MULTIUSER_ENABLED: "true"
DIRECTFIN_DATABASE_DRIVER: bbolt
DIRECTFIN_DATA_DIR: /data
DIRECTFIN_TOKEN_SECRET: <private-random-secret>
DIRECTFIN_API_JELLYFIN: "true"
DIRECTFIN_API_EMBY: "true"
DIRECTFIN_API_WEB: "false"
DIRECTFIN_API_SUBSONIC: "false"
DIRECTFIN_API_PLEX: "false"
DIRECTFIN_API_DLNA: "false"
DIRECTFIN_API_CAST: "false"
DIRECTFIN_REMOTE_MUSIC_ENABLED: "false"
DIRECTFIN_PUBLIC_ARTWORK: "false"
DIRECTFIN_EMBY_PUBLIC_USER: "false"
```

Use the existing movie/TV mounts and other normal server settings. For bbolt, mount a private persistent local directory `/data` read/write, owned by the runtime UID/GID (65532:65532 in the scratch image, accounting for Incus mapping), mode 0700. The database is `/data/identity.db` (0600). Keep the directory outside media and cache roots, on a local filesystem, and separate from disposable cache data. The directory must already exist. Stop the server before running account commands against bbolt. For PostgreSQL use a separate dedicated database and a least-privilege role. Replace the driver and data directory settings with:

```yaml
DIRECTFIN_DATABASE_DRIVER: postgres
DIRECTFIN_DATABASE_URL: postgres://USER:PASSWORD@DB_HOST:5432/directfin_dev?sslmode=verify-full
```

Use your real verified TLS trust configuration and URL-encoded credentials, supplied privately. PostgreSQL does not require a local database volume. Both backends are opened before listeners start; an initialization error stops startup. Back up identity data separately from the media index.

## Operator account commands

Run the same binary/image and configuration used by the server, with the same database mount or database connectivity. The commands are intended for a trusted host/container operator, not a web endpoint. Use a stopped server for bbolt; PostgreSQL permits concurrent use. Never put passwords in command arguments, shell history, logs, or committed environment files. From Bash, for example (use `docker compose run --rm -T --no-deps directfin` in place of `./directfin` when appropriate):

```bash
read -r -s -p 'Media password: ' PW; printf '\n'
printf '%s\n' "$PW" | ./directfin user create alice admin
unset PW
read -r -s -p 'Media password: ' PW; printf '\n'
printf '%s\n' "$PW" | ./directfin user create bob member
unset PW
```

Password commands consume the first line of standard input (LF or CRLF), or a password terminated by EOF. They do not wait for EOF after a newline. Supply exactly one password line from a trusted host-side prompt or pipe; additional input is ignored. The container does not provide a hidden interactive password prompt. `directfin user passwd USER` accepts one new password on standard input; `directfin user disable USER` and `directfin user enable USER` do not read passwords. Usernames are unique and immutable. Password or status changes revoke existing sessions via revision changes. No admin privileges are exposed through the MediaBrowser APIs yet. The legacy environment username and password are ignored for authentication in multiuser mode.

## Test

Run `go test -race -count=1 -v ./internal/config ./internal/server ./internal/identity ./internal/api/mediabrowser` with `DIRECTFIN_TEST_POSTGRES_URL` set to your disposable test database. The PostgreSQL test creates unique persistent test accounts. Run all Go, race, vet, vulnerability and Node checks. Build the scratch container and start separate development instances with bbolt and PostgreSQL; test individual logins and playback, seeking, logout, restarts, and database outages. Do not point tests or this development configuration at your existing production identity database. Existing legacy deployments should remain unchanged.
