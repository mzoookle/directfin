# Changelog

## v1.4.1 — Native YouTube Web

- Optional authenticated YouTube browser with search, latest uploads, progressive MP4, static adaptive DASH (AVC/AV1 + AAC), quality selection and fullscreen controls.
- Shared Invidious account history, subscriptions and private playlists; no dedicated browser API key or new identity schema.
- Native WebVTT captions with Companion recovery, optional server-proxied SponsorBlock, colored seek bar and browser-local preferences.
- Progressive MP4 Chromecast through the existing session-bound receiver grants; no direct receiver access to Invidious.
- See [release notes](docs/releases/v1.4.1.md) and [YouTube Web deployment](docs/youtube-web.md) for limits and setup.

## v1.4.0 — Invidious and Videre integration

- Optional dedicated Invidious-compatible listener for Videre, with per-account API keys, bounded upstream access and encrypted playback grants.
- Unified local and remote music search, artist/album discovery, album reconciliation, radio and direct lossless playback; optional shared YouTube Music catalog cache.
- Cookie sign-in, persistent watched IDs, subscriptions, on-demand feeds and private mixed-source server playlists with pagination and management APIs.
- Identity schema v11 for bbolt and PostgreSQL; automatic migration from v7 even when the listener is disabled. Back up before upgrading.
- Administrator creation of local member accounts, Invidious request and limiter metrics, production deployment guidance and a separate Grafana dashboard.
- Native Videre Likes and bookmarks remain device-local; no full Invidious replacement, transcoding, live/HLS or cross-protocol watch-state synchronization.
- See [v1.4.0 release notes](docs/releases/v1.4.0.md) and [Invidious deployment](docs/invidious-deployment.md).

## v1.3.0 — Multiuser authentication

- Opt-in bbolt or PostgreSQL identity storage (schema v7), individual accounts, revocable protocol sessions and optional OIDC/Keycloak login.
- Token-protected first-run Web administrator setup and browser-only root redirect when Web is enabled.
- Account/profile menu, administrator controls, four independent library permission categories, encrypted music app passwords and digest-only API keys.
- Permission-aware Jellyfin, Emby, Subsonic, Web and session-bound Chromecast receiver grants; bounded authentication reads and Cast metrics.
- Single-user operation remains the default; Plex and DLNA are prohibited in multiuser mode. See [release notes](docs/releases/v1.3.0.md) and [multiuser deployment](docs/multiuser.md).

## v1.2.0 — Hybrid music

- Optional Invidious streaming and YouTube Music catalog, local-first search and artist/album discovery, artwork, finite radio, unified lyrics and single-track remote Cast.
- Independent bounded stream/metadata pools, sanitized diagnostics, OpenSubsonic discovery correction and catalog fallback.
- Optional separately published catalog image and updated deployment/security documentation. Local-only behavior remains the default.
- See [v1.2.0 release notes](docs/releases/v1.2.0.md) for upgrade steps, validated clients and limitations.

## v1.0.0 — Initial stable release

- Finalize the installation and upgrade guide and default Compose image reference.
- Document the reviewed release process and manual image verification gates.
- No media feature or runtime code changes from the final release candidate.

## v1.0.0-rc.2 — Release hardening

- Pin existing external GitHub Actions to upstream commit SHAs, retaining SHA-256 checkout support.
- Set release version from the tag for standalone and container builds; add `--version`.
- Add issue templates. No media feature changes.

## v1.0.0-rc.1 — Licensing and release preparation

- Adopt GNU AGPL v3 only, include the full license, contribution guidance and source-availability documentation.
- Include Directfin and Go license notices in the container.
- Add release workflow scaffolding; verify on GitHub before distributing.

## v0.9.1 — Source and security hardening

- Update release build base to the currently supported Go 1.27 branch; source language minimum remains Go 1.23. Release builds must use a supported, patched toolchain.
- Reject shipped example credentials and invalid configured web origins; enforce port range.
- Share authentication throttling across MediaBrowser, Web and Subsonic; reject extra JSON login data.
- Default to non-cacheable responses and browser defense headers across listeners; keep Cast-specific CSP and noncredentialed media CORS.
- Validate cached music paths and metadata bounds, cap persisted cache output, and avoid browser caching of signed embedded artwork.
- Add security regressions, deployment guidance, and an explicit audit/limitations report.
- Move historical version notes off the README, preserving the maintainer's edits.

## Historical development notes (archive)

These sections preserve earlier release documentation for reference. Configuration, compatibility claims, and future plans in this archive may have been superseded. Use the current README, configuration guide and security policy for deployment.

### v0.1.1
Adds series episode queries, Shows endpoints, season/episode filters, and optional DIRECTFIN_DEBUG=true query diagnostics.


## v0.2.0 operations
- JSON logs on stderr: startup, scan duration/count, scan errors and shutdown. `DIRECTFIN_DEBUG=true` enables request and query-result logs; no query strings, tokens, filenames or request bodies in request logs. Filesystem error messages can include local paths. Configure reverse proxies to redact query tokens separately.
- `/healthz` liveness (HTTP 200 while serving); `/readyz` readiness (503 until all enabled libraries have completed their first successful scan and during draining). Failed later scans keep the last good index and readiness; monitor scan failures and last-success timestamp. `./directfin healthcheck` checks readiness locally; OCI HEALTHCHECK support varies by runtime.
- `/metrics` is disabled unless `DIRECTFIN_METRICS_TOKEN` (at least 32 characters) is configured. Use a separate bearer token, not the client token. Health endpoints are unauthenticated; restrict the server network as usual.
- SIGTERM/SIGINT stop periodic scanning and new requests, drain existing HTTP requests for up to `DIRECTFIN_SHUTDOWN_TIMEOUT` (default 30s), then close outstanding connections. Set the supervisor/container stop timeout longer than this. Long streams may be interrupted by a restart; no global response write timeout is imposed.
- Login uses a global token bucket (including successful attempts); a burst of 20 and sustained 30/minute. A shared limit can be exhausted by a malicious client, so keep proxy rate limits and restrict network access. Existing tokens and IDs are unchanged. Read-only media and a non-root process remain required.
- No filesystem watcher, per-directory incremental scan cache, or database. Full rescans remain deliberate; file sizes are cached and query strings parsed once per listing. Unchanged scans avoid publishing a replacement index, but still enumerate and read metadata. Scan measurements should guide further work.

### Prometheus scrape example
```yaml
scrape_configs:
  - job_name: directfin
    metrics_path: /metrics
    authorization:
      type: Bearer
      credentials_file: /etc/prometheus/secrets/directfin-token
    static_configs:
      - targets: ['directfin:8096']
```
Use a private network or HTTPS. Metrics include library counts by type, completed API requests/errors/bytes, active requests (including active video requests, not unique viewers), scan success/error counts, last scan duration and last successful scan timestamp. Health/metrics scrapes are excluded from API request counters. Use existing Incus/node metrics for CPU and RSS. Example PromQL: `time() - directfin_last_successful_scan_timestamp_seconds` and `increase(directfin_scan_errors_total[15m])`.

## v0.3.0: modular API architecture

`DIRECTFIN_API_JELLYFIN=true` (default) enables Jellyfin routes at their existing root paths and `/jellyfin/` aliases. Set `DIRECTFIN_API_JELLYFIN=false` to disable them completely (404); the shared scanner, health/readiness and separately authenticated metrics remain available. Changes take effect on process restart. Invalid values fail startup. As of v0.5.0, Emby and Plex are independently configurable; see below. When Emby is enabled without Jellyfin, unprefixed MediaBrowser routes serve Emby. Explicit disabled prefixes always return 404.

```text
cmd/directfin/           executable entrypoint
internal/api/jellyfin/   Jellyfin adapter
internal/api/mediabrowser/ Shared Jellyfin/Emby request and response mapping
internal/api/emby/       Emby adapter
internal/api/plex/       Experimental local Plex adapter
internal/api/dlna/       LAN-only UPnP AV MediaServer / SSDP
internal/api/web/        Embedded media browser and optional Cast sender
internal/library/        shared index and stable identifiers
internal/scanner/        local filesystem and NFO scanning
internal/streaming/      secure file opening and HTTP range serving
internal/auth/           shared credentials and rate limiting
internal/config/         environment configuration
internal/metrics/        request metrics and operational endpoints
internal/server/         wiring, refresh loop and shutdown
```

### Upgrade from Local Media

The executable and image name are now `directfin`. Replace all `MEDIA_*` variables with `DIRECTFIN_*`; the old names are not accepted. The default server identity is `directfin` and Prometheus metrics use the `directfin_*` prefix. Re-add the server in ARVIO and update Prometheus/Grafana configuration. Keep media mount paths consistent. The advertised Jellyfin API version is 12.0.0 for client version checks, not the Directfin release version or a claim of full Jellyfin 12 API coverage.

The existing full scan interval and snapshot strategy are unchanged. No API-specific duplicate index or extra background process is introduced. Future protocols will need their own routing/identity compatibility decisions. See docs/branding.md for the selected identity.


## v0.5.0 API preview: Emby and Plex

New adapters are **disabled by default**. All adapters share a single scanner, index and secure original-file range streaming. No external dependencies or services are added. Existing Jellyfin IDs and credentials are unchanged.

| Environment | Default | Purpose |
|---|---|---|
| `DIRECTFIN_API_JELLYFIN` | true | Jellyfin at `/jellyfin` and root |
| `DIRECTFIN_API_EMBY` | false | Emby at `/emby`; root only if Jellyfin disabled |
| `DIRECTFIN_API_PLEX` | false | Plex at `/plex` and distinct `/identity`, `/library/*`, `/search` root paths |
| `DIRECTFIN_PLEX_TOKEN` | unset | Separate local static token, minimum 32 characters when Plex enabled |

Use distinct client base URLs (e.g. `https://media.example.net/emby`, `https://media.example.net/plex`) when all adapters are enabled. For a Plex client that assumes a root URL, use a separate reverse-proxy host forwarding to the Plex prefix, avoiding double prefix rewriting. Plex uses protocol-relative resource keys, not absolute URLs; actual client URL resolution requires testing. The Jellyfin/Emby APIs share the same account/token and login rate limiter; Plex has a separate token. Generate it with `openssl rand -hex 32`, keep it secret, and rotate when needed. Never enter your real Plex account token into Directfin. Only use local clients that keep Directfin's token local; some clients, including the inspected ARVIO Android login flow, may transmit a supplied Plex token to plex.tv for account validation or discovery. Do not use that workflow with a Directfin token unless the client implements a local-only mode. ARVIO Web's direct server validation is a possible test target.

Emby uses the shared MediaBrowser-compatible API with Emby product identification, prefix routing, `X-Emby-Token`, `ApiKey` and existing user login. This is a limited JSON compatibility layer, not a complete Emby server. No XML responses in Emby mode.

Plex supports GET/HEAD `/identity`, `/library/sections`, `/library/sections/{id}/all`, `/library/all`, `/search`, `/library/metadata/{id}`, `/library/metadata/{id}/children`, `/library/metadata/{id}/allLeaves`, `/library/metadata/{id}/thumb`, `/library/metadata/{id}/art`, `/library/parts/{itemID-partID}/file[.ext]`. Empty collection listing is supported; collections themselves are not implemented. XML by default and JSON when `Accept: application/json` is supplied. Static token via `X-Plex-Token` header or query parameter. Stable opaque IDs, not Plex's typical numeric identifiers. Basic title/GUID/type filters, pagination and title sort; no added-date sorting, full Plex schema, account linking, discovery, session reporting, transcoding or cloud integration. No codec descriptors: player decides whether original format is playable. Version identification strings advertise compatibility targets, not actual upstream software versions. Official Plex apps and independent clients are not validated.

Test with `go test -race ./...` and `go vet ./...`. See `docs/api-testing.md` for local API smoke tests. No actual client or Incus testing was performed for this preview. Security model is unchanged: trusted read-only mounts, private LAN or TLS proxy, redact URL tokens from proxy logs.

### v0.5.1 client connectivity preview

With the respective APIs enabled, Emby listens on `:8097` and Plex on `:32400` by default in addition to the existing shared listener (`DIRECTFIN_LISTEN`, default `:8096`). Use host and port without a path. Emby accepts both root and `/emby` routes on its dedicated listener. The shared port retains the existing prefixed routes. Set `DIRECTFIN_EMBY_LISTEN` or `DIRECTFIN_PLEX_LISTEN` to another bind address or `off` to disable just the dedicated listener. Publish only the enabled ports you need. Keep these listeners on trusted networks or behind HTTPS. There is still one index, authentication configuration, metrics collector, scanner and streaming core; scrape metrics only once. Bind failures stop startup rather than silently dropping an API.

MediaBrowser adapters now answer `System/Ping`, `Users/Public` (empty, manual login), and `QuickConnect/Enabled` (false), and report direct-play-only user policy. Debug logs include sanitized route patterns and status codes, never query values, headers or arbitrary path segments. This is a connectivity preview, not a claim of full client compatibility. Official Jellyfin Android mobile relies on the Jellyfin Web frontend, which is not shipped. Plex uses a local token only; `/web`, Plex account claiming, plex.tv discovery and official Plex app compatibility are not implemented. No Plex account credentials should be supplied. Native-client testing remains necessary.

### v0.5.3 authentication compatibility preview

Expanded authentication and user DTOs with required Jellyfin Kotlin SDK policy, configuration and session fields. These are stateless compatibility responses, not persisted sessions or playback settings. `DIRECTFIN_EMBY_PUBLIC_USER=true` optionally lists the configured username for Emby visual login; default false. This exposes the username and user/server IDs, not credentials or library access. Login still requires the configured password. Debug mode distinguishes accepted login, invalid JSON, invalid credentials and missing/invalid tokens without logging secrets. Jellyfin public users remain hidden. Native client testing is pending.

### v0.5.4 home-screen compatibility preview

Authenticated home-screen requests for `/Items/Suggestions`, `/UserItems/Resume`, `/Items/Resume`, `/Shows/NextUp`, `/Users/{id}/Suggestions` and `/Users/{id}/Items/Resume` return empty query results. No watch history or recommendation engine is implemented. Other unknown routes still return 404 after authentication. Requests to unprovided `/web` frontend assets return a clear 404 without demanding authentication; this does not make official Emby or Jellyfin web-dependent apps compatible. No upstream frontend is bundled. The Compose example passes `DIRECTFIN_DEBUG` from `.env` explicitly.

### v0.5.5 UUID compatibility

Authenticated MediaBrowser user-ID checks accept the same 128-bit identifier in compact or standard hyphenated UUID form, case-insensitively. Malformed and different IDs are rejected; token authentication and stored identifiers remain unchanged. Debug logging distinguishes invalid ID format from a different user ID without printing IDs or query values. This targets the Findroid 403 observed on the home-screen routes; actual client retesting is pending.

### v0.5.6 client compatibility

Root library DTOs omit absent parent IDs rather than sending empty UUID strings. UserData and MediaSources include required stateless compatibility fields; compact and dashed media IDs are accepted on lookup without changing stored IDs. Emby stream URLs retain their adapter prefix. The MediaBrowser adapters also accept `X-Emby-Token` and `X-MediaBrowser-Token` query parameters, in addition to the existing token carriers. All media and artwork still require valid authentication. Failed authentication logs include only the recognized token carrier name or `none`, not the token or query values. Use HTTPS for untrusted networks and avoid logging query strings at reverse proxies.

### v0.5.7 client compatibility

Authenticated `/Items/Latest` and `/Users/{id}/Items/Latest` return arrays of playable item DTOs ordered by newest media file modification time, not true import date. Supports parent and item-type filters and limits (20 default, 1000 maximum); GroupItems is not implemented. No extra filesystem pass or persistent state.

Emby PlaybackInfo returns a relative DirectStreamUrl with a stateless 12-hour signed `api_key` scoped to the selected item and media source. It cannot authorize library or artwork requests or the Jellyfin adapter. Rotating the account secret invalidates grants. Regular DTOs contain unsigned URLs and AddApiKeyToDirectStreamUrl. PlaybackInfo responses are no-store; protect URLs in logs and use HTTPS. Clients must preserve the URL/query or supply their own valid account token. Headerless artwork remains protected; Yamby playback subsequently confirmed by the user.


### v0.5.8 client compatibility

Jellyfin PlaybackInfo now returns signed original-file URLs like Emby, with a distinct protocol-bound HMAC domain. Existing Emby grants remain valid. Grants expire after 12 hours and authorize only GET/HEAD for the selected item and version; they cannot authorize another protocol, artwork, library access or playback reports. PlaybackInfo requires the full account token and is no-store. Clients must retain the returned URL/query or provide their account token independently. Findroid playback still requires client validation; a client that constructs its own unsigned URL will still receive 401.

Authenticated POST `/Sessions/Playing`, `/Sessions/Playing/Progress` and `/Sessions/Playing/Stopped` return 204 as stateless compatibility acknowledgements. No session, progress or watch history is stored. Artwork continues to require an account token; clients that omit it may display no posters. No anonymous video or artwork access is enabled.

### v0.5.9 local sidecars and artwork compatibility

Read existing local NFO title/year/provider IDs (unchanged) and common poster, fanart, backdrop, cover and episode thumb sidecars in JPG/JPEG/PNG/WebP. No downloads, image decoding, resizing, extra traversal, raw NFO serving or remote NFO image URLs. Image bytes are read on demand from the indexed path. The shared index serves artwork for all adapters; Plex still requires its own token.

`DIRECTFIN_PUBLIC_ARTWORK=true` permits headerless GET/HEAD on Jellyfin/Emby indexed Primary and Backdrop image routes only (single image, index 0). Default false; enable only on trusted networks or with suitable external access controls. Anyone reaching these endpoints with an item ID can retrieve its artwork, potentially exposing library information. Never expose anonymous video, metadata or session APIs. Invalid recognized tokens still fail. Clients requesting resizing receive the original file.

Authenticated `GET /MediaSegments/{itemId}` returns an empty query result for known items. No intro/credit analysis. Findroid's stream authentication remains unresolved; new debug diagnostics indicate presence of selected query keys without logging values. Plex cloud registration and claim codes remain unsupported.

### v0.5.10 experimental Jellyfin signed source IDs

Set `DIRECTFIN_JELLYFIN_SIGNED_SOURCE_IDS=true` to test clients (such as Findroid) that reconstruct a direct-play URL without a token but retain the `MediaSourceId` from authenticated PlaybackInfo. Default false. This option changes only PlaybackInfo's Jellyfin source IDs into scoped, stateless 12-hour bearer capabilities; ordinary library responses, item IDs, Emby responses and existing signed stream URLs are unchanged. The server verifies the signature, item, file version, protocol and expiry before serving GET/HEAD. Unsigned ordinary media IDs remain insufficient for anonymous streaming. A client that ignores the returned source ID will still fail. Use HTTPS and redact query values in any reverse proxy logs, since signed IDs are temporary credentials. No playback state or additional services.


## v0.6.0: optional DLNA, browser and Google Cast preview

Signed Jellyfin source IDs now default to `true`, including in Compose. Set
`DIRECTFIN_JELLYFIN_SIGNED_SOURCE_IDS=false` only if a client has trouble with
scoped source IDs. Existing `DIRECTFIN_PUBLIC_ARTWORK` defaults to false;
clients confirmed with anonymous artwork may need `true`. No video endpoint
in Jellyfin, Emby, Plex or the browser is made anonymously accessible by that flag.

### Configuration

| Environment variable | Default | Purpose |
|---|---|---|
| `DIRECTFIN_API_DLNA` | false | Enable LAN-only UPnP MediaServer |
| `DIRECTFIN_DLNA_LISTEN` | :8200 | Dedicated DLNA HTTP listener |
| `DIRECTFIN_DLNA_BASE_URL` | required for DLNA | Advertised HTTP origin with IPv4 address (including port when not 80) |
| `DIRECTFIN_DLNA_NETWORKS` | required for DLNA | Comma-separated trusted IPv4 CIDRs, no /0 |
| `DIRECTFIN_DLNA_INTERFACE` | system multicast default | Network interface name inside the process namespace |
| `DIRECTFIN_API_WEB` | false | Enable authenticated `/browse/` interface |
| `DIRECTFIN_API_CAST` | false | Enable optional Cast sender; requires web |
| `DIRECTFIN_CAST_MEDIA_BASE_URL` | required for Cast | Receiver-reachable HTTP(S) origin without path, query or credentials |

### DLNA / UPnP

DLNA is a LAN-only, read-only preview. It deliberately permits unauthenticated
browsing, artwork and original-file playback **from the configured trusted
subnets**. Everyone on an allowed subnet can access the entire indexed library.
It checks the actual peer IP, not forwarded headers. Do not reverse proxy this
listener, expose it to the Internet, or allow untrusted networks. Use a host or
network firewall as well. Unlike Jellyfin/Emby, DLNA does not require a login.

On Linux Docker, remove the `ports:` block from compose.yaml and add
`network_mode: host` to the directfin service for multicast discovery. Check for
existing services using these ports (including SSDP). Example environment:

```yaml
DIRECTFIN_API_DLNA: "true"
DIRECTFIN_DLNA_LISTEN: "192.168.1.20:8200"
DIRECTFIN_DLNA_BASE_URL: "http://192.168.1.20:8200"
DIRECTFIN_DLNA_NETWORKS: "192.168.1.0/24"
DIRECTFIN_DLNA_INTERFACE: "enp3s0"
```

Replace address, CIDR and interface with your actual LAN. Incus should use a
LAN-connected NIC and an address reachable from your players, not just an
isolated NAT bridge. Select the interface visible inside the container (often
`eth0`). SSDP listens on IPv4 UDP 1900 / 239.255.255.250 and responds to active
M-SEARCH requests from allowed peers; publishing UDP 1900 on a Docker bridge
alone does not reliably forward multicast. The advertised device description is
`http://<LAN-IP>:8200/dlna/device.xml`. Allow TCP 8200 and UDP 1900 on the
trusted LAN only. No privileged container is needed. The main API port does
not expose DLNA routes, even if the DLNA adapter is enabled.

Try VLC's Local Network > Universal Plug'n'Play or a smart TV's media browser.
The preview implements device and service descriptions, active SSDP discovery,
ContentDirectory Browse (root, folders, movies, series, seasons, episodes and
separate file versions), basic title sort/pagination, ConnectionManager info,
local artwork and HTTP byte-range streaming. No UPnP renderer/control-point,
GENA event subscriptions, unsolicited SSDP NOTIFY advertisements, UPnP search,
DLNA certification, transcoding, codec detection, or device profile negotiation.
Some clients may need features not yet implemented. Original containers/codecs
must be playable by the receiver. Start with a known-compatible MP4.

### Embedded browser and Cast sender

Set `DIRECTFIN_API_WEB=true` and open `http://<server>:8096/browse/`. The browser
uses the existing Directfin username/password with HTTP Basic authentication;
use HTTPS when credentials cross an untrusted network. It lists indexed folders,
movies/episodes and versions, with local artwork, title search, pagination,
file-format labels and original-file playback links. No raw filesystem listing,
admin controls, frontend build toolchain or external metadata. The page is
embedded in the Go binary. Web and Cast share the existing index.

For Cast, additionally set:

```yaml
DIRECTFIN_API_WEB: "true"
DIRECTFIN_API_CAST: "true"
DIRECTFIN_CAST_MEDIA_BASE_URL: "https://directfin.example.net"
```

Use Chrome or another supported Cast browser on an HTTPS sender origin (some
browsers treat localhost as secure for local testing). The Cast SDK is loaded
from Google's `www.gstatic.com` only when Cast is enabled; an internet connection
and compatible Chromecast/Google Cast receiver are needed. The sender uses the
Default Media Receiver, not a custom receiver or Plex/Jellyfin frontend. The
receiver fetches the original file directly from the configured origin, not
through the browser. The receiver must resolve and reach that address; use a
trusted HTTPS certificate where possible and keep devices on a discoverable LAN.
Do not configure localhost as the receiver media origin. MP4/H.264/AAC is a
sensible first test; MKV and some codecs will not work. No remux fallback.

Signed `/browse/media/{item}/{source}?grant=...` links are bearer capabilities,
limited to a single file for 12 hours; refresh the page to obtain new links.
They allow GET/HEAD and noncredentialed CORS, not account or library access.
Do not share these URLs or log their query strings. If using Pomerium or
another authenticating proxy, the receiver cannot supply its interactive login:
permit only the signed `/browse/media/` prefix without interactive proxy auth
(and forward query strings and Range headers), while keeping the browser and
other API routes protected. Directfin validates the signature itself. Never
make the whole `/browse/` or `/dlna/` tree public. The receiver's browser may
still impose CORS, certificate, private-network or format restrictions.

This is a source preview. Automated tests exercise XML/SSDP, DLNA access
restrictions, file ranges, browser authentication, signature scope/expiry and
Cast page generation. VLC discovery, browsing, artwork, playback and seeking and embedded web browsing/playback have been user-tested on v0.6.0. Compatible-codec Cast playback was user-validated on v0.6.6; seeking remains unverified.

## v0.6.1: Wholphin compatibility

Authenticated GET display preferences returns stateless defaults (not saved). Optional item extras (special features, local trailers, similar items, intros and theme media) return schema-correct empty results for existing items; no new media processing or storage. Unknown routes still return 404. Wholphin playback was subsequently confirmed by the user.

## v0.6.2: Cast discovery diagnostics

The Cast status message distinguishes insecure sender origins, SDK loading or
initialization failures, and an initialized SDK with no receivers. The file
Cast buttons follow the SDK receiver state. No new server-side discovery or
services were added.

For local testing on the Docker host, open `http://localhost:8096/browse/` in
desktop Google Chrome. A plain HTTP LAN IP is not a secure sender origin. Keep
`DIRECTFIN_CAST_MEDIA_BASE_URL` set to a receiver-reachable LAN address or
trusted HTTPS origin, never localhost. Check Chrome's own Cast menu for your
TV. DLNA discovery is not proof of Google Cast compatibility. For SDK errors,
inspect DevTools Console and Network without sharing signed media URLs.

Optional sender state tests: `node --test tests/cast-sender.test.cjs`. Node is
needed only for these development tests, not for building or running Directfin.
Real receiver testing remains pending.

## v0.6.3: Cast sender CSP compatibility

The Cast-only page policy now permits Chrome's built-in Media Router extension
(`pkedcjkdefgpdelpbcmbmeomcjbeemfm`) and SDK-injected styles. No script inline/eval
permissions are added, and Cast-disabled pages retain their original policy.
CSP initialization errors remain visible even if the SDK reports a later load
failure. Real receiver testing remains pending. Chrome's native Cast menu may
find mirroring targets even when the Default Media Receiver is unavailable.
If discovery still fails, report the visible Cast status and Console errors
(redact credentials and signed media URLs), along with the sender origin.

## v0.6.4: Cast SDK HTTPS subresources

On an HTTP localhost sender, Google's SDK may construct HTTP URLs for its
secondary scripts even though the initial SDK script uses HTTPS. The Cast-only
page CSP now includes `upgrade-insecure-requests`, so insecure subresource
URLs are upgraded before fetching instead of permitting plaintext scripts.
Cast-disabled pages keep the original policy. This does not add TLS to
Directfin's listener or change the receiver media base URL. Localhost remains
a development option; use a trusted HTTPS sender for deployment. Real browser
SDK initialization and receiver playback remain to be confirmed.

## v0.6.5: Cast media delivery diagnostics

Receiver discovery and connection passed on v0.6.4; playback has not passed.
The browser now shows the configured receiver media origin, reports the load
stage and SDK error code, and supplies an explicit content URL with autoplay.
Use Copy media URL to test the exact signed URL from a second LAN device.
Do not share that URL in issue reports: the query grant authorizes the file.
The server logs the media origin at startup and logs arrival and accepted
media grants at debug level, before any long-running response completes.
If no request arrives, verify LAN reachability and receiver HTTP/HTTPS policy.
If a request arrives and returns 206, investigate codec support and playback
status. Use a receiver-reachable LAN IP or trusted HTTPS origin, not localhost.

## v0.6.6: isolate Cast sender from HTTP browsing

The previous page-wide `upgrade-insecure-requests` policy also upgraded local
navigation and media requests, breaking HTTP-only deployments. Browse pages
now use a same-origin-only policy without scheme upgrades. Clicking Cast opens
an authenticated, dedicated controller tab, with a hash-authorized embedded
sender script and the HTTPS-only Google SDK upgrade policy confined to that tab.
Choose Cast this file there. The receiver URL remains exactly the configured
HTTP(S) origin. Copy media URL on the library page tests the signed file link
independently of the controller. Use localhost in desktop Chrome for testing,
or trusted HTTPS for normal sender use; plain LAN HTTP can browse and play
but is not a secure sender origin. Real receiver playback remains unverified.

## v0.7.0: optional Subsonic music API

Enable `DIRECTFIN_API_SUBSONIC=true` and mount the music library read-only at
`/media/music` (override with `DIRECTFIN_MUSIC`). Connect a Subsonic player to
`http://HOST:8096`, using the existing Directfin username/password. The client
appends `/rest/<method>.view`. Disabled by default; no music scanning when disabled.
A Subsonic-only deployment can disable every video adapter and omit video mounts.

Read-only subset of Subsonic 1.16.1, JSON and XML, GET/POST form requests,
legacy plaintext/hex-encoded password and salted MD5 challenge tokens. MD5 is a
protocol compatibility requirement, not a password storage mechanism.
Use TLS outside a trusted LAN; redact credentials/tokens in reverse proxy access
logs. No anonymous music, artwork or download access. `DIRECTFIN_PUBLIC_ARTWORK`
does not apply to Subsonic. No OpenSubsonic extension capabilities advertised.

- `ping`, `getLicense`, `getMusicFolders`, `getArtists`, `getArtist`, `getAlbum`,
  `getSong`, `getIndexes`, `getMusicDirectory` (synthetic artist/album tree),
  `getAlbumList[2]`, `search2/3`, `getGenres`, `getRandomSongs`, `getSongsByGenre`,
  `getUser`, `getScanStatus`, `stream`, `download` (single track), `getCoverArt`.
- Empty compatibility results for favorites, playlists, play queue, bookmarks,
  artist/album info and similar songs. Scrobbles acknowledged but not stored.
  No persistent favorites/playlists/history, ratings, podcasts, lyrics, remote metadata.
  Unsupported mutations return errors instead of pretending to save data.
- Original audio bytes only (range support). Requested transcoding formats and bitrates
  ignored; players must decode the original. MP3, FLAC, M4A, AAC, Ogg, Opus,
  WAV, AIFF, ALAC and WMA extensions recognized.
- Embedded tags: common ID3v2.3/v2.4 text frames in MP3, FLAC Vorbis comments and
  STREAMINFO. MP3 duration uses Xing/Info count or approximate first-frame bitrate.
  Other formats use folder/filename fallback with unknown duration. Advanced ID3
  variants and other embedded tags are not implemented. See v0.7.1 notes below.
  Prefer `Artist/Album/01 - Song.ext`. Albums grouped by album artist + album title;
  same-name editions may merge.
- Local cover/folder/album/poster/front JPG, JPEG, PNG or WebP next to audio;
  served unchanged without resizing or caching image bytes.
- Video indexing unchanged. Music shares the atomic library snapshot but has separate
  artist/album/track records, not exposed in video APIs. Each refresh still walks
  music directories and checks file size/mtime, reusing unchanged tags in memory.
  This is a metadata cache, not full incremental directory scanning. In v0.7.0/v0.7.1, restart rereads
  tags. Same-size/same-mtime edits may be missed until restart. A failed combined scan
  retains previous complete snapshot; initial scan failure keeps readiness false.
  Mounts must remain trusted and read-only.

New metrics: `directfin_library_items{type="Audio"}` (also `MusicArtist`, `MusicAlbum`),
`directfin_last_music_scan_duration_seconds` (music only),
`directfin_active_audio_requests` (HTTP requests, not unique listeners).
`directfin_last_scan_duration_seconds` includes both music and video.

```yaml
environment:
  DIRECTFIN_API_SUBSONIC: "true"
  DIRECTFIN_MUSIC: /media/music
volumes:
  - /path/to/music:/media/music:ro
```

ARVIO and DSub2000 were user-validated for browsing, search, local artwork,
MP3/FLAC playback and seeking on v0.7.0. Substreamer login remains a compatibility
backlog item. Production performance and offline downloads remain unverified.


## v0.7.1: music artwork and metadata

- Local cover files still take precedence; otherwise use embedded MP3 ID3v2.3/v2.4
  APIC or native FLAC PICTURE blocks. Prefer front cover, then generic artwork,
  then back cover. Track, album and artist IDs resolve to artwork; album/artist
  images are selected deterministically from their tracks/albums. Track-specific
  art is used if present and no local album or track cover exists.
- Index stores only file offsets, lengths, MIME types and selection rank. No image
  blobs in the snapshot, resizing, disk cache, or remote artwork fetching. Authenticated
  requests stream a bounded section of the original file with GET/HEAD and ranges.
  Embedded JPEG, PNG, GIF and WebP are recognized by signature; maximum image size
  16 MiB. Skip linked images, ID3 compressed/encrypted/unsynchronized frames, APIC
  descriptions exceeding the bounded 4 KiB prefix, and unsupported formats. Reject
  stale image offsets after size/mtime changes until the next scan.
- Recognize ID3 extended headers (untransformed frames only), compilation tags
  (fallback to Various Artists if album artist is absent), CD/disc/disk subfolders,
  parent-folder covers and disc-aware track ordering. Prefer nonempty album year/genre.
- Report MP3 sample rate/channel count and FLAC sample rate/channel count/bit depth
  when known, using optional OpenSubsonic Child fields. Bitrate estimates exclude leading metadata. No claim of full OpenSubsonic
  conformance. MP3 bitrate/duration remain estimates; same-name album editions may merge.
- M4A/ALAC and Ogg/Opus tag/artwork parsing, multiple genres/artists, richer identifiers,
  music web browsing and persistent user state remain future work.
- No config changes. First scan after upgrade rereads tags; unchanged file tag/art
  descriptors are reused on later scans. Compare v0.7.0 and v0.7.1 production metrics
  separately. Embedded cover behavior in physical clients still requires validation.

## v0.7.2: music scan performance and readiness

- `DIRECTFIN_MUSIC_SCAN_WORKERS` (default 4, range 1–32) bounds concurrent tag reads. The directory walk and index assembly remain deterministic. Set 1 to compare serial scanning.
- `DIRECTFIN_CACHE_DIR` (unset by default) enables an optional versioned JSON music metadata cache. Pre-create and mount a **private writable directory outside the media roots**, e.g. `/cache`, accessible to UID/GID 65532 (adjust for Incus ID mapping). Only metadata is persisted, not credentials or image blobs. Keep media mounts read-only. Treat cache contents as private (paths and tags); do not share the directory across instances. A missing, invalid, incompatible or unwritable cache is nonfatal. Cache files are replaced atomically after successful scans. Delete the cache with Directfin stopped to force tag rereads. Size/mtime unchanged edits are not detected. Maximum cache file size 256 MiB. No database.
- Video is published first, followed by music; failures in either scan preserve its prior successful snapshot and do not prevent the other from becoming ready. `/readyz/video` and `/readyz/music` report enabled libraries separately (404 when disabled); `/readyz` and container healthcheck require all enabled libraries. Subsonic ping and scan status are available before music readiness; library requests return an API error until music is indexed.
- `directfin_library_ready{library="video"|"music"}`, `directfin_music_scan_cache_hits`, `directfin_music_scan_cache_misses`, `directfin_music_cache_loads_total`, `directfin_music_cache_writes_total`, `directfin_music_cache_errors_total`, `directfin_last_video_scan_duration_seconds`, `directfin_last_music_walk_and_read_duration_seconds`, `directfin_last_music_metadata_worker_seconds`, and `directfin_last_music_index_duration_seconds` provide scan observability. The walk/read wall duration includes overlapping worker activity; worker seconds are summed elapsed durations, not CPU time. Scan gauges describe the latest attempt.
- Go runtime metrics: `directfin_go_heap_alloc_bytes`, `directfin_go_heap_live_bytes`, `directfin_go_heap_goal_bytes`, `directfin_go_heap_released_bytes`, `directfin_go_memory_sys_bytes`, `directfin_go_heap_stack_bytes`, `directfin_go_gc_cycles_total`, `directfin_go_heap_allocated_bytes_total`, `directfin_go_heap_freed_bytes_total`, `directfin_go_heap_objects`, `directfin_go_goroutines`, `directfin_go_gomaxprocs`, `directfin_go_gc_cpu_seconds_total`, `directfin_go_user_cpu_seconds_total`. Runtime metrics are not container RSS; heap live is measured at the last GC. All are exposed through the existing authenticated `/metrics` endpoint.

## v0.8.0: web music and Grafana

When both `DIRECTFIN_API_WEB` and `DIRECTFIN_API_SUBSONIC` are enabled, the web library includes a Music link. Browse artists, albums and tracks, search music, and play individual tracks in the browser's native audio player. Album ordering follows disc/track numbers. Folder and embedded album artwork reuse the existing secure streaming implementation. Audio URLs are scoped to individual tracks and expire after 12 hours. Browser codec support applies; no transcoding, music Cast, queue, or persistent playback state is provided. The video browser is unchanged.

Import `docs/directfin-grafana.json` into Grafana (Dashboards → New → Import → Upload dashboard JSON file), select your existing Prometheus data source in the dashboard's Prometheus selector, then select the job and instance. It works with v0.7.2 and newer; no upgrade is necessary solely for the dashboard. See `docs/grafana.md` for setup and metric interpretation.

## v0.8.1: Music Cast and library landing page

The landing page includes Music alongside video libraries when music is enabled. Music navigation cards also include accessible decorative icons. Enable the existing Web, Subsonic and Cast adapters to cast individual tracks using the same isolated controller as video. The receiver gets the original audio file and track, artist, album, album artist and disc/track metadata, plus a signed album art URL when available. MP3 is a good initial test; FLAC and other formats depend on the receiver's codecs and hardware. No queues, playlists, transcoding or custom receiver are included.

For local testing, open the sender at `http://localhost:8096/browse/` in desktop Chrome and set `DIRECTFIN_CAST_MEDIA_BASE_URL` to the receiver-reachable LAN origin including the listening port (e.g. `http://192.168.1.20:8096`). If using an authenticating reverse proxy, allow only the signed `/browse/audio/` and `/browse/cast-art/` prefixes through without interactive login for music Cast, in addition to `/browse/media/` for video Cast. Preserve query strings and Range headers. Do not expose the library or ordinary `/browse/music-art/` routes. Track and artwork capabilities have separate signing scopes and expire after 12 hours. Do not log or share their query strings.

Automated sender and HTTP tests cover metadata, signed media/artwork and CORS; hardware playback requires user validation.

## v0.8.2: Unified web search

The main web search covers movies, series, episodes, artists, albums and tracks from the currently published indexes. All, Video and Music filters narrow the results; the dedicated music search remains available. Results are paginated (60 entries), with signed playback links generated only for the displayed page. Mixed search results select the appropriate native audio or video player; switching players stops and releases the previous stream. Existing Cast controls and authentication are unchanged. No additional configuration, cache schema changes, or dependencies are required.

## v0.9.0: Branding preview

Includes the approved identity and web experience concepts, standalone vector and raster logos, application icons, SVG/ICO favicon, and a 1280×640 GitHub social preview in `assets/branding/`. The live browser uses an embedded local SVG wordmark and favicon, responsive navigation cards, refreshed artwork/result cards and focus styling. The Cast controller includes the same fin mark inline so it does not need to fetch local assets under its isolated HTTPS-upgrade policy. No media API, cache schema, playback, authentication or dependency changes are intended. Existing deployment settings and Grafana dashboard remain compatible.
