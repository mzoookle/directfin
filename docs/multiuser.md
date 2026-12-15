# Multiuser deployment and operations (v1.4.0)

Multiuser is opt-in. Single-user remains the default and does not open an identity database. This guide is the current deployment reference; earlier `multiuser-*`, `oidc-*` and `web-auth-development.md` phase notes describe historical implementation stages, not supported deployment combinations. See [configuration](configuration.md) for common options and [security](../SECURITY.md) for the trust model.

## Choose a mode and database

| Capability | Single-user (default) | Multiuser |
|---|---|---|
| Identity storage | None | bbolt or PostgreSQL (schema 13) |
| Credentials | Shared | Individual accounts and protocol credentials |
| Jellyfin / Emby | Yes | Yes |
| Subsonic / OpenSubsonic | Yes | Yes, requires Web for credential management |
| Web / Cast | Optional | Optional, Cast requires Web |
| OIDC / Keycloak | No | Optional, requires Web |
| Plex | Experimental | Rejected |
| DLNA | Explicit trusted LAN only | Rejected |
| Public artwork / Emby public user | Optional | Rejected |

Use bbolt for a simple single-process deployment with a private persistent local volume. Use PostgreSQL if you already operate a database service and want centralized backups/administration. PostgreSQL support does not imply supported horizontal clustering: throttles and caches are process-local. Do not run multiple processes against one bbolt file. Media indexes remain in memory; neither backend stores audio/video files. Optional music metadata caching is separate and disposable.

DLNA is deliberately not an account-aware protocol here. If you need it, run a separate **single-user** Directfin instance with its own server ID, ports, configuration, secrets and cache, mounting only the media you intend to expose to that trusted LAN. Do not forward DLNA or share the multiuser identity database with it. Plex client compatibility remains experimental even in single-user mode.

## Install with Compose

Obtain the example files from the matching source release. The examples select v1.4.0; before that release is published, set `DIRECTFIN_IMAGE` (and optional `DIRECTFIN_YTMUSIC_IMAGE`) to an actually published RC or a locally built image. Do not change production to an unvalidated tag.

```sh
umask 077
cp .env.multiuser.example .env.multiuser
chmod 600 .env.multiuser
# Generate independently; paste into the private environment file.
openssl rand -hex 32 # signing secret
openssl rand -hex 32 # Subsonic encryption key
openssl rand -hex 32 # optional metrics token
```

Edit `.env.multiuser`: replace the example HTTPS origin, set the generated secrets, and enable only desired adapters. The example enables Jellyfin, Emby, Web and local music; remote music, OIDC and Cast are off. Keep both video directories (empty is fine), mount music read-only or disable Subsonic and remove its mount. If Subsonic is disabled its encryption key is not required. Keep the token secret, encryption key and server ID stable. Do not commit the environment file; Compose interpolation and env-file parsing have quoting rules, so quote literal values containing `$` appropriately. Never paste rendered Compose configuration into public reports.

### bbolt

Edit [compose.multiuser.example.yaml](../compose.multiuser.example.yaml) with existing media paths and a dedicated `/data` bind mount. Create the host directory first, with mode 0700 and ownership that maps to UID/GID 65532 in the container. For rootful Docker without user namespace remapping, for example:

```sh
sudo install -d -m 0700 -o 65532 -g 65532 /srv/directfin/identity
```

Set the source of the `/data` mount to `/srv/directfin/identity`. The database is `/data/identity.db` (0600); `/data` must exist and not overlap any media or cache root, including through symlinks. Never put it on an untrusted or shared media mount. Use a local filesystem and a single process. Copy the selected Compose file to `compose.yaml` in your deployment directory:

```sh
cp compose.multiuser.example.yaml compose.yaml
docker compose --env-file .env.multiuser config --quiet
docker compose --env-file .env.multiuser pull
```

For browser setup, generate an independent `openssl rand -hex 32` token, set `DIRECTFIN_SETUP_TOKEN` in the private environment, start the service with `docker compose --env-file .env.multiuser up -d`, and open the external HTTPS origin in a browser. The bare origin redirects HTML requests to `/browse/`; an empty identity database with setup enabled redirects login to the welcome form. Enter the token, username and a new password twice. The first administrator is created atomically; sign in afterward. Remove the setup token from the environment and recreate the service after setup. Setup is unavailable once any account exists, even a disabled member. Local Web login must be enabled; with OIDC configured the setup screen offers a normal SSO login alternative. Never expose the token in URLs or logs. With no token configured the normal login remains available.

Alternatively create the first local administrator before starting the service using the existing CLI. In Bash (password is read from a hidden prompt and sent through stdin):

```bash
read -r -s -p 'New Directfin administrator password: ' PW; printf '\n'
printf '%s\n' "$PW" | docker compose --env-file .env.multiuser run --rm -T --no-deps directfin user create admin admin
unset PW
docker compose --env-file .env.multiuser up -d
```

Do not use `docker compose exec` to run account commands against an already open bbolt database. Stop the Directfin service first, run a one-off container with the same volume and environment, then restart. Never start a second bbolt writer while the service holds the file lock.

### PostgreSQL

Use [compose.multiuser-postgres.example.yaml](../compose.multiuser-postgres.example.yaml) instead; no local identity volume or additional database service is required. Create a dedicated database owned by a non-superuser login role, using your normal PostgreSQL administration workflow. For example, in a trusted `psql` session as an administrator:

```sql
CREATE ROLE directfin LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE;
\password directfin
CREATE DATABASE directfin OWNER directfin;
```

Do not reuse a production database used by another application. Permit network access only from the Directfin host/container. Set `DIRECTFIN_DATABASE_DRIVER=postgres` and `DIRECTFIN_DATABASE_URL` in the private environment file (the Compose example also sets the driver). Example shape, not a usable credential:

```dotenv
DIRECTFIN_DATABASE_URL=postgres://directfin:URL_ENCODED_PASSWORD@db.example.net:5432/directfin?sslmode=verify-full
```

Use the actual host name, URL-encoded credentials and trusted CA; the scratch image contains public CA certificates. Private CA deployments must provide appropriate trusted certificates to the container/client. Do not weaken verification to work around certificate errors. Directfin migrates the dedicated database automatically on startup; the role must be able to create and modify its own schema objects. No manual application schema SQL is needed. The connection pool is four open connections per process. The database must be reachable from the Compose network, not just the host.

Copy the PostgreSQL Compose file to `compose.yaml` instead of the bbolt example, then use the same validation, pull, account creation and start commands above. The CLI can operate against PostgreSQL while the server is running; use the same deployment configuration and database. For Incus see [the Incus example](multiuser-incus.md).

### Check the deployment

```sh
docker compose --env-file .env.multiuser logs --tail=100 directfin
curl -f http://127.0.0.1:8096/healthz
curl -f http://127.0.0.1:8096/readyz
docker compose --env-file .env.multiuser exec directfin /directfin --version
```

The samples publish the shared listener only on loopback for a same-host TLS proxy. Adapt the private network for a proxy on another host/container; never expose the raw HTTP service to the Internet. The external URL is the exact `DIRECTFIN_WEB_ORIGIN`, not a backend address or path. With HTTPS working, visit `https://directfin.example.net/browse/` and sign in. An OIDC discovery error or identity database initialization failure stops startup rather than falling back to shared credentials. Readiness reports library availability, not a comprehensive IdP/database health check.

## Account administration and clients

Usernames are unique, normalized lowercase, 1–64 characters (letters, digits, underscore, dot and hyphen; first character alphanumeric). Media passwords are 12–1024 bytes. Do not reuse an identity-provider password. The CLI is for trusted operators only; passwords go on stdin, not arguments or environment. Example commands after configuring the same environment and storage (with the bbolt server stopped):

```bash
read -r -s -p 'New member media password: ' PW; printf '\n'
printf '%s\n' "$PW" | docker compose --env-file .env.multiuser run --rm -T --no-deps directfin user create alice member
unset PW
# Other supported commands (prefix with the same runtime command):
# directfin user passwd alice         # one new password line on stdin
# directfin user disable alice
# directfin user enable alice
# directfin user link-oidc alice ISSUER SUBJECT
```

In Web, use the upper-right profile circle → Account to set/change a media password, copy connection URLs and manage music credentials. Sign out revokes the current Directfin browser session. Administrators also see Administration; they can manage **members**, change permissions, disable/enable accounts, reset media passwords and revoke sessions. They cannot modify other administrators via that dashboard. Account creation and explicit identity linking are operator CLI or OIDC provisioning operations; role mapping can be managed by Keycloak. No public registration or self-service identity linking endpoint.

| Client | Server URL example | Authentication |
|---|---|---|
| Jellyfin / ARVIO | `https://directfin.example.net/jellyfin` | Username and media password |
| Emby | `https://directfin.example.net/emby` | Username and media password |
| Subsonic / OpenSubsonic | `https://directfin.example.net` | Username plus app password, or API key if client supports it |
| Web | `https://directfin.example.net/browse/` | Local login or configured OIDC |
| Chromecast | Web Cast controller | Resource-specific receiver grant, no media password |

Jellyfin and Emby credentials are not browser cookies; protocol sessions are isolated. The samples disable the dedicated Emby listener (`off`) and use the shared port with `/emby`. Compatibility still depends on third-party clients and codecs. See the [README compatibility table](../README.md#client-compatibility--read-before-connecting). Official server-hosted client web apps are not bundled.

### Music credentials and remote music

When Subsonic is enabled, go to Account → Manage music credentials. Generate or rotate the app password and/or OpenSubsonic API key. Copy the secret at generation time; existing secrets cannot be displayed. The app password is independently generated and encrypted with AES-256-GCM at rest. API keys and sessions are stored as SHA-256 digests. A media password or Keycloak password is not a music credential. Web playback needs only the browser session, including SSO-only accounts without app credentials.

To enable optional remote music, set:

```dotenv
DIRECTFIN_REMOTE_MUSIC_ENABLED=true
DIRECTFIN_INVIDIOUS_URL=https://invidious.example.net
DIRECTFIN_REMOTE_MUSIC_SEARCH_MODE=combined
# Optional existing catalog service:
# DIRECTFIN_YTMUSIC_API_URL=http://ytmusic-catalog:8080
```

Use an existing trusted Invidious origin (no path/query); `combined` includes local and remote results, `fallback` queries remote when applicable local results do not match. The catalog is optional. To start it on the same private Compose network, set the catalog URL above, then run Compose with both `-f compose.yaml -f compose.multiuser-catalog.example.yaml` on every lifecycle command. The overlay publishes no catalog ports. See [hybrid music](remote-music.md) for upstream compatibility, artwork, radio and lyrics. Remote audio is streamed on demand; no remote downloads or permanent catalog index. Queues are page-local and Cast is single-resource playback.

## Library permissions

In Administration, expand a member's Library permissions. Four independent categories (Movies, TV Shows, Local Music, Remote Music) apply across all enabled multiuser adapters, including direct item requests, artwork, search, downloads, lyrics, video playback grants and Cast. Existing/new members default to full access; an explicit empty selection denies all four while allowing sign-in. Administrators always have full access. Stored member policy is retained if the member is promoted and restored if demoted. Global API/provider flags still take precedence: a permission cannot enable a globally disabled provider.

| Action | Effect on subsequent requests |
|---|---|
| Browser sign out | Current Web session and its Cast grants revoked |
| Permission change | Member sessions/grants invalidated; app password and API key retained and subject to new policy |
| Self-service media password change | Account sessions/grants invalidated; music credentials retained |
| Admin dashboard disable/reset/revoke | Target sessions/grants invalidated and music credentials revoked |
| Admin dashboard re-enable | Does not restore revoked credentials |
| CLI disable/enable | Suspends account access and invalidates sessions; preserved music credentials can work again after re-enable |
| CLI passwd | Changes media password and invalidates sessions; does not rotate music credentials |
| Music credential rotate/revoke | Only corresponding app credential affected |

After changes, reconnect clients and refresh cached catalogs. Previously downloaded files cannot be recalled; already-open streams may finish. A captured valid bearer credential can be replayed until expiry/revocation. Media sessions expire after 30 days, browser sessions after 12 hours, Cast grants after at most two hours (and earlier on session expiry/revocation). The server checks current account status and permission revision on protected requests. No continuously active Keycloak group polling.

## Keycloak / OIDC

This is an optional confidential OIDC client, not a requirement for local users. Configure Keycloak (or compatible OIDC provider) with verified HTTPS, an exact issuer, standard authorization-code flow, client authentication, PKCE S256 and RS256 ID tokens. Disable implicit flow and direct access grants for this client. Register the exact callback `https://directfin.example.net/browse/auth/oidc/callback`, not a wildcard; map full group paths into the ID token `groups` claim and include `preferred_username` for provisioning. The issuer must match discovery and signed tokens exactly, without a trailing slash.

A restricted self-provisioning example:

```dotenv
DIRECTFIN_OIDC_ENABLED=true
DIRECTFIN_OIDC_ISSUER=https://sso.example.net/realms/media
DIRECTFIN_OIDC_CLIENT_ID=directfin
DIRECTFIN_OIDC_CLIENT_SECRET=REPLACE_WITH_REAL_CLIENT_SECRET
DIRECTFIN_OIDC_PROVISIONING=self
DIRECTFIN_OIDC_ALLOWED_GROUP=/directfin-users
DIRECTFIN_OIDC_ADMIN_GROUP=/directfin-admin
DIRECTFIN_OIDC_ALLOW_ALL_USERS=false
DIRECTFIN_LOCAL_LOGIN_ENABLED=true
```

Assign admins to **both** the allowed and admin groups (the admin group does not bypass the allowed group). Keep local login enabled until SSO and a recovery path are tested. Use `linked-only` (default) to permit only operator-linked accounts. Before the first SSO login to an existing local account, explicitly link the trusted provider's issuer and exact client subject with `user link-oidc USER ISSUER SUBJECT`; do not infer subject from username or email. Self-provisioning creates an account only for a valid unused username; it never silently links a collision. New SSO accounts have no media password until they set one in Account or an operator does so. Full group paths must match exactly.

If you intentionally want every otherwise eligible user of the configured OIDC client to self-provision, set `DIRECTFIN_OIDC_PROVISIONING=self`, leave `DIRECTFIN_OIDC_ALLOWED_GROUP` empty, and set `DIRECTFIN_OIDC_ALLOW_ALL_USERS=true`. This is a broad opt-in, not the recommended default. A nonempty allowed group still applies. When configured, the admin group is authoritative at successful SSO login; role changes invalidate old sessions. If unset, existing roles are preserved. Group removal denies the next OIDC login, not existing Directfin sessions or local media credentials. Disable the account in Directfin for immediate enforcement on subsequent requests. Directfin sign-out does not end the Keycloak session. Coordinate IdP logout/access separately.

For SSO-only **Web**, set `DIRECTFIN_LOCAL_LOGIN_ENABLED=false` after verifying SSO and recovery; media passwords remain usable for Jellyfin/Emby, and music app credentials remain independent. Keep the client secret private. Directfin does not store provider access/refresh/ID tokens. No built-in TLS. An isolated development-only HTTP exception (`DIRECTFIN_WEB_ALLOW_INSECURE_HTTP=true`) uses distinct insecure cookies and must never carry production credentials or databases; the IdP still requires HTTPS.

## Reverse proxy and Cast

Terminate TLS at your trusted proxy. Forward the exact external origin; preserve request paths, query strings, methods, Origin and Range headers. Do not rewrite callback paths or inject another user's credentials. Restrict the backend to the proxy/private network. The browser's local and OIDC login endpoints must be reachable before a Directfin session exists. A proxy requiring its own SSO may interfere with Directfin's local login or with API clients: choose an explicit route policy rather than assuming a proxy session equals a Directfin account.

| Prefix / path | Directfin's authorization |
|---|---|
| `/browse/auth/login`, `/browse/auth/oidc/start`, `/browse/auth/oidc/callback` | Local/OIDC authentication flow; form CSRF where applicable |
| `/browse/auth/session`, `/browse/auth/admin`, `/browse/auth/music` | Browser session; admin role where required |
| `/browse/`, `/browse/media/`, `/browse/audio/`, `/browse/art/`, `/browse/music-art/` | Browser session; only fixed static assets are public |
| `/browse/cast` | Browser session, selected resource and permissions |
| `/browse/cast-receiver/` | Resource-bound Cast grant (GET/HEAD; OPTIONS for CORS) |
| `/jellyfin/`, `/emby/`, `/rest/` | Protocol-specific auth; limited public discovery/login only |
| `/metrics` | Separate metrics bearer token; keep private |
| `/healthz`, `/readyz*` | Unauthenticated availability; keep private |

If Pomerium or another authenticating reverse proxy protects the web origin, exempt **only** `/browse/cast-receiver/` for receiver access in multiuser mode. Preserve all other route policies; for noninteractive media clients use narrowly scoped API routes that forward to Directfin's own authentication, with network/rate limits. Do not exempt ordinary browser audio/media paths for Cast. In single-user mode the receiver instead uses the signed legacy `/browse/media/`, `/browse/audio/`, `/browse/cast-art/` paths. Remove obsolete receiver exceptions when switching modes. Never expose upstream catalog administration, DB ports or unauthenticated DLNA through this proxy. Do not log full URLs, queries, cookies or Authorization headers at any layer; even signed source IDs are bearer credentials.

Enable Cast only when wanted:

```dotenv
DIRECTFIN_API_CAST=true
DIRECTFIN_CAST_MEDIA_BASE_URL=https://directfin.example.net
```

Use a trusted HTTPS origin that the receiver can resolve/reach, not localhost. The sender runs in desktop Chrome at a secure origin, loads Google's optional SDK and opens a separate controller. It issues grants for one validated file/audio/artwork resource; receiver requests do not need browser cookies. Reopen the controller after grant expiration. Use compatible MP4 H.264/AAC or MP3 first; no transcoding, whole-queue casting or server-hosted official UI. Check the proxy does not redirect receiver requests to SSO, strip Range, or cache responses. Existing opened responses may finish even after revocation.

## Configuration reference

These are the additional runtime settings; see [common settings](configuration.md#environment-variables) for media, metrics, scan, listener, cache and provider variables.

| Environment variable | Default | Multiuser behavior |
|---|---|---|
| `DIRECTFIN_MULTIUSER_ENABLED` | `false` | Opt-in identity mode |
| `DIRECTFIN_DATABASE_DRIVER` | `bbolt` | `bbolt` or `postgres` |
| `DIRECTFIN_DATA_DIR` | unset | Required existing private absolute directory for bbolt |
| `DIRECTFIN_DATABASE_URL` | unset | Required PostgreSQL DSN; protect credentials and verify TLS |
| `DIRECTFIN_TOKEN_SECRET` | unset | Required private signing secret, at least 32 characters |
| `DIRECTFIN_SUBSONIC_ENCRYPTION_KEY` | unset | Required with multiuser Subsonic; independent nonzero 32-byte key encoded as 64 hex characters |
| `DIRECTFIN_WEB_ORIGIN` | unset | Exact external HTTPS origin required when Web enabled |
| `DIRECTFIN_WEB_ALLOW_INSECURE_HTTP` | `false` | Isolated development-only HTTP opt-in |
| `DIRECTFIN_LOCAL_LOGIN_ENABLED` | `true` | Local Web login; does not disable media passwords |
| `DIRECTFIN_OIDC_ENABLED` | `false` | Optional OIDC, requires Web |
| `DIRECTFIN_OIDC_ISSUER` | unset | Exact HTTPS issuer, no trailing slash |
| `DIRECTFIN_OIDC_CLIENT_ID` | unset | Confidential client ID |
| `DIRECTFIN_OIDC_CLIENT_SECRET` | unset | Confidential client secret |
| `DIRECTFIN_OIDC_PROVISIONING` | `linked-only` | `linked-only` or `self` |
| `DIRECTFIN_OIDC_ALLOWED_GROUP` | unset | Exact allowed group; required for self unless explicit allow-all opt-in |
| `DIRECTFIN_OIDC_ADMIN_GROUP` | unset | Exact group mapped to admin at successful SSO login |
| `DIRECTFIN_OIDC_ALLOW_ALL_USERS` | `false` | Explicit self-provisioning without an allowed group |
| `DIRECTFIN_OIDC_REDIRECT_URI` | derived | If supplied, exactly Web origin + `/browse/auth/oidc/callback` |

At least one of Jellyfin, Emby or Web must be enabled. Multiuser Subsonic requires Web; remote music requires Subsonic and Invidious. Cast requires Web and a receiver-reachable origin. Plex, DLNA, public artwork and Emby public user flags must be false. `DIRECTFIN_USER` and `DIRECTFIN_PASSWORD` do not authenticate multiuser requests. The original environment template and Compose file intentionally select single-user. Invalid configurations fail startup.

## Backup, restore and upgrade

Identity is durable data, not the optional metadata cache. Back up the identity database, corresponding release/configuration, stable signing secret, independent Subsonic encryption key, OIDC client settings, the independent Invidious grant secret (when enabled) and any private CA trust configuration. Invidious history, subscriptions and playlists are durable identity data too. See [Invidious deployment](invidious-deployment.md#backup-upgrade-and-rollback) for feature-specific backup and revocation guidance. Store encrypted backups with restricted access, separately from media. Keep password hashes, session digests, encrypted music records and API key digests private. The encryption key is necessary to decrypt stored app passwords; losing it makes the encrypted app passwords unusable. Restore the matching key if available; otherwise plan an operator-assisted credential reset and regeneration with a new key. Do not rotate it as a routine signing-secret rotation. Changing the signing secret invalidates signed grants but does not itself revoke database-backed media/browser sessions; use account/session revocation as needed.
 
### bbolt backup

Stop the service before copying the database, and keep the backup outside all library roots. With rootful Docker and the example host mount (adjust paths and access for your deployment):

```sh
docker compose --env-file .env.multiuser stop directfin
sudo install -d -m 0700 /srv/directfin-backups
sudo install -m 0600 /srv/directfin/identity/identity.db /srv/directfin-backups/identity-pre-upgrade.db
docker compose --env-file .env.multiuser start directfin
```

To restore, stop all processes using the identity file, preserve the current database separately, replace it with the matching backup, and restore ownership/mode (0600 file, 0700 directory). Use the correct mapped UID/GID. Never copy a live bbolt file with an ordinary filesystem copy.

### PostgreSQL backup

Use a dedicated database and a trusted PostgreSQL client with verified TLS and protected credentials (e.g. a mode-0600 `.pgpass`; do not put the password in shell history). For a coherent pre-upgrade checkpoint, stop Directfin first and take a custom-format dump with your normal backup account. Example using configured `PGHOST`, `PGPORT`, `PGUSER`, `PGSSLMODE=verify-full`, CA and `.pgpass`:

```sh
umask 077
pg_dump -Fc -d directfin -f directfin-pre-upgrade.dump
pg_restore --list directfin-pre-upgrade.dump
```

Restore into a new, empty dedicated database owned by the service role, using trusted operator access. For example `pg_restore --no-owner --no-privileges --exit-on-error -d directfin_restore directfin-pre-upgrade.dump` as the intended owner. Test the restored database with the corresponding image and keys before changing the production DSN. Protect dumps as credentials. Confirm schema version with `SELECT version FROM directfin_identity_schema;` (expected 13 for this release).
 
A restored database can revive sessions or music/Invidious credentials that were valid when the backup was taken. Restrict network access during restoration, review disabled accounts/roles/permissions and revoke or rotate affected credentials before admitting clients. Rotating only the signing key does not revoke database sessions. Do not run tests against the live identity database.

### Upgrade and rollback

1. Save the old image reference, private environment and mount configuration; stop the service and take a consistent identity backup if already using multiuser.
2. For a single-user upgrade, leave multiuser disabled. No identity migration is needed. To switch to multiuser, use the new examples, disable the four incompatible flags, initialize accounts (or SSO provisioning) and reconnect clients. Shared credentials/tokens are not imported as accounts. Libraries are rescanned from the same read-only media paths.
3. For v1.4.0 and v1.4.1 multiuser installations (schema 11), v1.5.0 migrates the identity database to schema 13 on startup, even if Invidious is disabled. Schema 12 adds remote-video playback progress; schema 13 adds Watch Later. Supported earlier schemas 1–12 also migrate to 13. Rehearse the direct upgrade using a restored copy for each backend in use. Back up first; never manually edit the schema marker. Verify logins, role/policy, music credentials, playback, Cast and any enabled Invidious accounts after upgrading.
4. Use an exact published version (or RC under test), pull and recreate. Review health, readiness, metrics and sanitized logs. For rollback, stop the new process and restore the old image, old configuration and matching pre-upgrade identity backup. Older binaries that do not support schema 13 reject it; do not point them at a migrated database. A rollback to single-user mode removes individual access control; only do so in a restricted environment after deliberately re-evaluating who can reach the shared library.

## Security and troubleshooting

Keep trusted media read-only, runtime UID/GID 65532 non-root, private database/cache and no unnecessary ports. Use a trusted TLS proxy and external request-rate/concurrency controls; the in-process authentication limits (32 read operations, cooperative five-second deadline, two concurrent password hash operations) are not a comprehensive DoS defense. bbolt lock acquisition cannot be canceled immediately. Database outages fail closed. See [hardening details](multiuser-hardening.md). Metrics count in-flight HTTP requests, not unique viewers. Monitor active video/audio requests, heap, goroutines and scan status; do not apply short absolute write deadlines to long playback.

| Symptom | Check |
|---|---|
| Startup fails | Incompatible flags, secret lengths, private data mount, DSN/TLS, exact Web origin or OIDC discovery |
| bbolt CLI fails to open database | Stop server first; verify mapped UID/GID and dedicated path |
| OIDC callback/login fails | Exact issuer/redirect, client secret, full group claim, allowed group, existing link or username collision |
| Local login unavailable | `DIRECTFIN_LOCAL_LOGIN_ENABLED`; recovery CLI remains an operator tool |
| Music app rejects credentials | Generate app password/key; do not use media password; check global flags and member permissions |
| Media no longer plays after permission change | Reconnect the client; check the stored policy and refresh cached results |
| Cast fails | Receiver-reachable TLS origin, dedicated grant path, proxy redirects, Range and receiver codec |
| HTTP 429 / 503 | Authentication admission or unavailable database/provider; check backend health and proxy load limits |

The maintainer validated bbolt/PostgreSQL integration, ARVIO and physical Chromecast playback, account isolation, profile menu, revocation, regression suites, vulnerability checks and container resource behavior during development. This is not an independent penetration test, multi-tenant security certification or guarantee of all client versions. See [release engineering](releasing.md) for final published-image validation.
