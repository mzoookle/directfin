# Directfin Invidious compatibility — production deployment

Directfin exposes an optional, dedicated Invidious-compatible API for independent
clients such as Videre. It is not a full Invidious server or upstream account
proxy. Existing Jellyfin, Emby, OpenSubsonic and Web functionality is independent.
This integration is introduced in v1.4.0. Use the exact published release once
available, or a tested local candidate until then. Older stable releases do not
include the dedicated listener.

## Architecture and requirements

```text
Videre -> HTTPS reverse proxy -> Directfin :8098 -> private Invidious (+ Companion)
                                      |          -> optional music catalog :8080
                                      |          -> read-only indexed music
                                      +----------> existing identity DB
Web/Keycloak -> separate HTTPS origin -> Directfin :8096
Prometheus -> private :8096/metrics (separate bearer token)
```

Use multiuser mode, Web enabled (for issuing credentials), a trusted fixed
Invidious origin that can serve approved proxied media and Companion paths,
and a public HTTPS origin for Videre. Local music requires Subsonic indexing,
even if nobody uses a Subsonic client. The optional catalog sidecar improves
song, artist and album discovery; use the version built from the candidate's
`extras/ytmusic-catalog` sources or a compatible pinned image. It must return
real album playlist IDs, not just browse IDs. No transcoder is required.

Review the [multiuser guide](multiuser.md) first for database, identity, secret,
OIDC and permissions setup. Keep media mounts read-only. Leave Plex, DLNA and
public artwork disabled in multiuser mode.

## Configuration

Merge this into the existing private `.env.multiuser` (not a replacement for
its database, Web, OIDC, media mount or other API settings):

```dotenv
DIRECTFIN_MULTIUSER_ENABLED=true
DIRECTFIN_API_WEB=true
DIRECTFIN_API_SUBSONIC=true
DIRECTFIN_API_INVIDIOUS=true
DIRECTFIN_INVIDIOUS_LISTEN=0.0.0.0:8098
DIRECTFIN_INVIDIOUS_AUTH_MODE=multiuser
DIRECTFIN_INVIDIOUS_URL=http://invidious:3000
DIRECTFIN_INVIDIOUS_PUBLIC_URL=https://videre.example.net
DIRECTFIN_INVIDIOUS_UPSTREAM_PUBLIC_URL=https://invidious.example.net
DIRECTFIN_INVIDIOUS_GRANT_SECRET=REPLACE_WITH_INDEPENDENT_64_HEX
DIRECTFIN_INVIDIOUS_LOCAL_MUSIC=true
DIRECTFIN_INVIDIOUS_HISTORY=true
# Optional; existing compatible private sidecar:
# DIRECTFIN_YTMUSIC_API_URL=http://ytmusic-catalog:8080
```

Generate the grant secret independently using `openssl rand -hex 32`, store it
securely and persist across restarts. Do not reuse the Web token secret, music
encryption key or monitoring token. Remove `DIRECTFIN_INVIDIOUS_TEST_KEY` entirely.
Use `127.0.0.1:8098` instead if the proxy shares the host network namespace and
no separate container needs to reach it. The all-interface bind above is for
private container networking, not a public port.

| Variable | Meaning / default |
| --- | --- |
| `DIRECTFIN_API_INVIDIOUS` | Opt-in, disabled if unset. |
| `DIRECTFIN_INVIDIOUS_LISTEN` | Dedicated listener; default `127.0.0.1:8098`. |
| `DIRECTFIN_INVIDIOUS_AUTH_MODE` | Set `multiuser` for production. Unset/preview uses a shared test key, never public. |
| `DIRECTFIN_INVIDIOUS_URL` | Actual trusted upstream HTTP(S) origin, no path or query. Also used by optional Subsonic remote music. |
| `DIRECTFIN_INVIDIOUS_PUBLIC_URL` | Exact client-facing origin, no path/query/fragment. Required in multiuser mode. |
| `DIRECTFIN_INVIDIOUS_UPSTREAM_PUBLIC_URL` | Optional advertised upstream origin alias; not a second network destination. |
| `DIRECTFIN_INVIDIOUS_GRANT_SECRET` | Required in multiuser mode, independent 32-byte hex secret. |
| `DIRECTFIN_INVIDIOUS_LOCAL_MUSIC` | Default false; enables indexed local music with multiuser and Subsonic. |
| `DIRECTFIN_INVIDIOUS_HISTORY` | Default false; enables cookie login, history, subscriptions, feeds and private playlists. |
| `DIRECTFIN_INVIDIOUS_HISTORY_ALLOW_INSECURE_HTTP` | Development-only explicit true override. Leave unset in production. |
| `DIRECTFIN_YTMUSIC_API_URL` | Optional private catalog origin. |
| `DIRECTFIN_REMOTE_MUSIC_ENABLED` | Separate Subsonic/Web feature; not required for the Videre listener. |
| `DIRECTFIN_METRICS_TOKEN` | Optional independent monitoring token, minimum 32 characters. |

The HTTP override affects account cookies only; it does not make HTTP safe.
Use HTTPS for all client credentials, and trusted private networking or verified
TLS upstream. Changing public origin invalidates existing SID cookies and grants;
changing the upstream origin invalidates playback grants. Rotating the grant
secret invalidates both. Key rotation or account revision changes require a new
client key and cookie login. Open streams are not forcibly terminated.

## Compose or Incus

For Compose use the existing [bbolt](../compose.multiuser.example.yaml) or
[PostgreSQL](../compose.multiuser-postgres.example.yaml) example and the
[Invidious overlay](../compose.multiuser-invidious.example.yaml). Set
`DIRECTFIN_IMAGE` in `.env.multiuser` to the tested candidate. Example (Postgres):

```sh
docker compose --env-file .env.multiuser \
  -f compose.multiuser-postgres.example.yaml \
  -f compose.multiuser-invidious.example.yaml up -d
```

Include the existing catalog overlay if needed and use the same file set for
subsequent commands. The example publishes port 8098 to host loopback only;
when Pomerium is a separate container use a trusted shared network instead and
omit the host publication. Verify network connectivity to Invidious and DB.

For Incus use the existing [multiuser Incus guide](multiuser-incus.md), retaining
its UID/GID 65532, read-only disks, database, networking and security settings.
Merge the following native instance configuration fragment; it is not a
standalone incus-compose manifest. Replace all origins and the secret privately.

```yaml
config:
  environment.DIRECTFIN_API_INVIDIOUS: "true"
  environment.DIRECTFIN_INVIDIOUS_LISTEN: "0.0.0.0:8098"
  environment.DIRECTFIN_INVIDIOUS_AUTH_MODE: multiuser
  environment.DIRECTFIN_INVIDIOUS_URL: http://invidious:3000
  environment.DIRECTFIN_INVIDIOUS_PUBLIC_URL: https://videre.example.net
  environment.DIRECTFIN_INVIDIOUS_UPSTREAM_PUBLIC_URL: https://invidious.example.net
  environment.DIRECTFIN_INVIDIOUS_GRANT_SECRET: REPLACE_WITH_INDEPENDENT_64_HEX
  environment.DIRECTFIN_INVIDIOUS_LOCAL_MUSIC: "true"
  environment.DIRECTFIN_INVIDIOUS_HISTORY: "true"
  environment.DIRECTFIN_API_WEB: "true"
  environment.DIRECTFIN_API_SUBSONIC: "true"
```

Use private DNS/routing between projects (including existing PostgreSQL and
catalog if enabled). Restrict port 8098 to the TLS proxy and intended trusted
clients; do not publish a raw HTTP listener on the Internet. The OCI image can
be built with `buildah bud -t localhost/directfin:local -f Containerfile .`
and deployed using the existing OCI import or incus-compose workflow. No new
privileged container, mount or capabilities are required. Actual Compose and
Incus integration depend on your runtime; validate the examples locally.

## Pomerium and Keycloak

Use a distinct HTTPS hostname for Videre, not the Web admin hostname and not the
upstream Invidious hostname. Native clients cannot complete interactive proxy
SSO on each API or media request. On this **dedicated** route only, delegate
client authentication to Directfin. Example Pomerium Core route fragment:

```yaml
routes:
  - from: https://videre.example.net
    to: http://directfin:8098
    allow_public_unauthenticated_access: true
    timeout: 0s
    idle_timeout: 5m
```

This disables Pomerium authentication and its total response timeout on that
hostname, **not** Directfin authentication. Restrict network ingress or rate
limit at the edge; do not copy this exception onto the Web/admin hostname,
upstream UI or metrics endpoint. A finite inactivity timeout is retained for
streams. Adjust for the installed Pomerium version and validate the actual
route before deployment. Preserve the client's custom key header, SID cookie,
Range, methods, paths and queries; do not rewrite origin paths, cache private
responses or redirect API/media requests to an SSO login page. The login POST
must return Directfin's own 302 and SID cookie; do not follow it as a proxy.
Grant media requests can legitimately omit the API key header. Do not strip
`df` or `dfl` query values from requests; redact them from logs only.

Use a private upstream origin that already serves Invidious and Companion
(e.g. `/companion/api/v1/...`). Directfin may internally retrieve `/watch` for
caption recovery, but that route is not exposed on its listener. Do not bypass
SSO on the upstream Web UI; if internal routing needs a proxy, restrict that
route to Directfin. Upstream account mutations and credentials must never be
forwarded. Catalog artwork may require outbound verified HTTPS to the approved
Google image hosts; the sidecar need not be public.

Example restrictive global Pomerium access-log fields (merge with your policy):

```yaml
access_log_fields: [authority, method, response-code, duration, size]
```

Omit query, path, referer, credential headers and cookies to avoid exposing
bearer grants, private IDs or search terms. Check authorize logs, Envoy/other
proxies and tracing separately; access-log configuration alone cannot guarantee
all log sinks are safe. See Pomerium's [public access](https://www.pomerium.com/docs/reference/routes/public-access),
[timeouts](https://www.pomerium.com/docs/reference/routes/timeouts) and
[access log fields](https://www.pomerium.com/docs/reference/access-log-fields).

## Account provisioning and Videre setup

1. Sign into Directfin Web through your normal local account or Keycloak OIDC
   flow. Provision members using the existing account policy; review permissions.
   Members need both Remote video (explicit opt-in) and Remote music. Local music
   additionally requires Local music permission. Administrators retain access.
2. In Your account > Invidious > Manage Invidious credentials
   (`/browse/auth/invidious`), generate a dedicated `dfiv.` key, copy it once and
   keep it private. Do not use a Web password, OIDC token or Subsonic `dfsk.` key.
3. Add the exact `https://videre.example.net` instance in Videre. Disable protected
   gateway/Authentik mode. Add `X-Directfin-API-Key` with the key. Name this
   connection Directfin Video and select it as the video primary if supported.
4. Add a second named connection at the same URL for Directfin Music, using the
   same key and these additional custom headers:

   ```text
   X-Directfin-Catalog: music
   X-Directfin-Music-Source: combined
   ```

   Set the music primary to this connection. `local` and `remote` are optional
   source preferences for supported search/discovery/feed routes, not permission
   controls or a global network deny switch. Omitting the catalog marker preserves
   ordinary browsing. Explicitly opened playlists retain all permitted entries.
5. With account synchronization enabled, choose **Cookie Login** on each named
   connection. Username `directfin`, password the same dedicated `dfiv.` key.
   Keep the custom header. Browser token login is not supported. SID expires
   after 30 days; possession of the key can mint a cookie, so this is not MFA.
6. Repeat on each device with the same Directfin account, or generate separate
   Directfin accounts for other people. Rotating a key replaces the user's prior
   key for all their devices. History may upload queued local records at sign-in;
   test with a disposable account first. Client UI labels depend on Videre version.

| Feature | Scope |
| --- | --- |
| Remote video/music | Approved proxied progressive media and supported static DASH; upstream/client codecs determine availability. |
| Local music | Indexed supported audio, direct bytes, no remux/transcoding. |
| Music catalog | Optional enrichment, artist/album discovery, reconciliation and radio; best-effort metadata matching, not fingerprinting. |
| History and subscriptions | Account-specific stored recording IDs and channel/artist follows. |
| Subscription feed | Bounded on demand; partial coverage possible, no unread cursor. Local date uses file mtime. |
| Private playlists | 32/account, 500 entries each, 4 MiB/account total; no public sharing. |
| Native Likes and music bookmarks | Device-local; use private server Favorites playlist as alternative. |
| Unsupported | Full Invidious API, browser token sign-in, HLS/live playback, playback position sync, local movies/TV through this adapter. |

See [music catalog](invidious-music-catalog.md), [music sync](invidious-music-sync.md),
[subscriptions](invidious-subscriptions.md), [playlists](invidious-playlists.md)
and [security](invidious-security.md) for details. Rename/reorder of server
playlists is API-only in the reviewed Videre client. Native music saves may
create device-local playlists; use the regular server-private playlist interface.

## Smoke test and troubleshooting

Check `/healthz` and `/readyz` on the **main** listener. On the Videre origin,
unauthenticated `/api/v1/stats` should return 401, not an SSO redirect. An
authenticated request should return JSON. In Bash, avoid placing keys in shell
history or curl process arguments; use a private temporary header file:

```bash
BASE=https://videre.example.net
umask 077
HDR=$(mktemp)
trap 'rm -f "$HDR"' EXIT
read -rs -p 'Invidious API key: ' KEY; echo
printf 'X-Directfin-API-Key: %s\n' "$KEY" > "$HDR"
unset KEY
curl -sS -o /dev/null -w '%{http_code}\n' "$BASE/api/v1/stats"
curl -fsS -H "@$HDR" "$BASE/api/v1/stats" | jq .software
```

Do not print complete playback metadata, signed links or login cookies in
shared logs. In Videre check remote video/DASH, local FLAC, seeking, background
play, music source selection, and create a private playlist mixing local and
remote tracks. Confirm a second device sees it and history/subscriptions sync.
Test a restricted member and separate account. Check the [monitoring guide](invidious-monitoring.md)
and [dashboard](directfin-invidious-grafana.json) for busy/partial feed rates.

| Symptom | Check |
| --- | --- |
| 302 to SSO / HTML instead of JSON | Wrong origin or Pomerium interception; use dedicated Directfin route. |
| 401 | Missing/rotated `dfiv.` key, expired cookie, account revision changed, expired grant; refresh metadata or sign in again. |
| 403 | Remote video/music permission missing, local music denied or cross-origin account request. |
| Startup says HTTPS required | Public URL must be HTTPS; isolated testing only may set `DIRECTFIN_INVIDIOUS_HISTORY_ALLOW_INSECURE_HTTP=true`. |
| 429 / 503 | Respect Retry-After; check protected limiter metrics, DB, upstream and index readiness. |
| Metadata works but no stream | Upstream must provide supported proxied media; check exact origin alias and Companion path; refresh grant, verify Range. |
| Missing album/art | Sidecar version, catalog header, network/TTL and canonical availability; rediscover. |
| Missing local song | Local music enabled, Subsonic index ready, permission, supported file format, source preference. |
| Feed incomplete | Bounded on-demand fetches, upstream failures or rate limits; inspect partial feed counter. |
| No synchronized heart icon | Native Likes are device-local; use a server-private playlist. |

## Backup, upgrade and rollback

Identity schema is v11 (migration at multiuser DB initialization, even if the
Invidious listener is disabled). Back up before upgrading and save the matching
image, private runtime configuration, grant secret, token secret, music encryption
key, OIDC settings and CA trust. Protect backups as credentials. For bbolt stop
all writers and copy the private `identity.db` (0600); preserve mapped ownership
and 0700 directory permissions. For PostgreSQL stop Directfin for a coordinated
checkpoint, use a trusted TLS-enabled PostgreSQL client and protected credentials:

```sh
umask 077
pg_dump -Fc -d directfin -f directfin-pre-upgrade.dump
pg_restore --list directfin-pre-upgrade.dump
```

Restore to a **new empty** dedicated database for validation, using the matching
binary and keys, before switching the DSN. `SELECT version FROM directfin_identity_schema;`
should return 11 after migration. See [multiuser backups](multiuser.md#backup-restore-and-upgrade)
for backend-specific restore commands. Never use production DB for integration
tests. Older binaries reject newer schemas and older v11 builds may reject
larger playlists; restore the corresponding pre-upgrade snapshot on downgrade.
A restored snapshot may revive revoked keys or sessions; restrict ingress,
review roles and disabled users, and revoke/rotate before reopening. Downgrade
loses changes since the snapshot. Local media IDs depend on library identity/path;
keep mount paths and server configuration stable.

Final release gate: full unit/race/vet/build, actual PostgreSQL and bbolt tests,
CodeQL and container/dependency scans, live mobile/TV smoke tests, proxy log and
TLS review, rollback rehearsal, and comparison of idle/active container RSS and
Go heap against the previous release. This guide and example fragments do not
constitute a deployment test or security certification.
