# Directfin environment variable reference

**Applies to Directfin v1.4.0 (Invidious & Videre integration).**

This reference describes the Directfin application's environment variables, their code-level defaults, accepted values, purpose, dependencies and security restrictions. It also lists Compose image selectors and the integration-test variable separately. Defaults are those of the executable, not necessarily the values selected by the supplied Compose templates.

For complete installation instructions, see [installation](installation.md), [configuration](configuration.md), [multiuser deployment](multiuser.md), [Invidious deployment](invidious-deployment.md), and the [security policy](../SECURITY.md).

## Contents

- [Configuration conventions](#configuration-conventions)
- [Core server and library](#core-server-and-library)
- [API switches](#api-switches)
- [Protocol listeners and compatibility](#protocol-listeners-and-compatibility)
- [Single-user credentials and monitoring](#single-user-credentials-and-monitoring)
- [Music and remote discovery](#music-and-remote-discovery)
- [DLNA and Google Cast](#dlna-and-google-cast)
- [Multiuser identity storage](#multiuser-identity-storage)
- [Web authentication and OIDC](#web-authentication-and-oidc)
- [Invidious and Videre](#invidious-and-videre)
- [Compose, build and test settings](#compose-build-and-test-settings)
- [Configuration dependency matrix](#configuration-dependency-matrix)
- [Example configurations](#example-configurations)
- [Client headers and fixed limits](#client-headers-and-fixed-limits)
- [Secrets, upgrades and operations](#secrets-upgrades-and-operations)
- [Source references](#source-references)

## Configuration conventions

- **Unset** means no nonempty value is supplied. Required values must be supplied when their associated feature is enabled. An empty string is not always equivalent to an unset variable.
- Use `true` or `false` for booleans. Most flags use Go's `strconv.ParseBool`, which also accepts `1`, `0`, `t`, `f`, `T`, `F`, `TRUE`, `FALSE`, `True`, and `False`. An explicitly empty value for a flag read through `config.APIEnabled` is invalid. Invidious's optional boolean settings treat an empty value as unset. `DIRECTFIN_DEBUG` and `DIRECTFIN_INVIDIOUS_HISTORY_ALLOW_INSECURE_HTTP` use an exact comparison to lowercase `true`.
- Durations use Go duration syntax, such as `30s`, `5m`, or `1h30m`. Bare numbers are not seconds.
- Listener addresses are TCP `host:port` strings; `:8096` listens on available interfaces, while `127.0.0.1:8096` restricts the listener to loopback. Ports must be usable and not conflict with other listeners. A listener is not a public URL.
- HTTP(S) origin settings use an absolute URL with a host and optional port, without credentials, a non-root path, query, or fragment. A trailing root slash is normalized or accepted by the applicable origin parser. OIDC issuer and redirect URI settings are exceptions: they deliberately contain paths. Use exact externally visible origins, not internal DNS names, for client-facing settings.
- Environment variables are read at startup. Recreate a container or restart the process after updating its environment; a media library rescan does not reload configuration.
- Docker Compose interpolation, `env_file`, and application runtime environment are distinct. A variable present in `.env` is not automatically passed into a container unless the service configuration does so. The multiuser templates use `env_file: .env.multiuser`; the single-user example explicitly maps selected variables. Inspect the effective configuration privately and never publish rendered secrets.
- Incus uses `environment.DIRECTFIN_...` configuration keys. Keep the instance unprivileged, preserve its OCI entry point, and account for mapped UID/GID 65532 when granting access to volumes.
- Invalid enabled-feature configurations generally fail startup. Settings for disabled features may be ignored or may still be validated by common configuration parsing; do not rely on invalid placeholders being harmless.

## Core server and library

| Environment variable | Default | Purpose | Accepted values / restrictions |
| --- | --- | --- | --- |
| `DIRECTFIN_LISTEN` | `:8096` | Main HTTP listener for shared media APIs, Web, health/readiness and metrics. | TCP address; bind privately or behind a TLS proxy. Also used by the `healthcheck` command. Not the Invidious or DLNA listener. |
| `DIRECTFIN_SERVER_ID` | `directfin` | Stable identifier input for server identity and protocol capabilities. | Keep stable across deployments; use a distinct value for independently deployed servers. |
| `DIRECTFIN_MOVIES` | `/media/movies` | Movie library root. | Existing readable directory when video indexing is required; trusted read-only mount recommended. |
| `DIRECTFIN_TV` | `/media/tv` | TV series library root. | Existing readable directory when video indexing is required; trusted read-only mount recommended. |
| `DIRECTFIN_MUSIC` | `/media/music` | Local music library root. | Readable directory when Subsonic indexing is enabled. Local Invidious music uses this same index. |
| `DIRECTFIN_SCAN_INTERVAL` | `5m` | Period between library refreshes. | Go duration, minimum `1s`. Short intervals increase filesystem and CPU load. Failed scans retain the last usable snapshot. |
| `DIRECTFIN_SHUTDOWN_TIMEOUT` | `30s` | Graceful shutdown deadline. | Positive Go duration. Container stop grace period should exceed this value. Active streams may be interrupted. |
| `DIRECTFIN_DEBUG` | `false` | Enables debug-level diagnostics, including sanitized request information. | Only exact `true` enables it. Filesystem errors can still reveal private paths; review proxy and application logs independently. |

Jellyfin, Emby, Plex, DLNA and Web require video indexing. Keep both movie and TV directories available (empty directories are acceptable). A single-user, Subsonic-only deployment can disable the video interfaces and omit video mounts. The current Web interface still requires video roots even when primarily used for music.

## API switches

| Environment variable | Default | Purpose | Accepted values / restrictions |
| --- | --- | --- | --- |
| `DIRECTFIN_API_JELLYFIN` | `true` | Enables the Jellyfin-compatible API subset. | Boolean. Shared listener and `/jellyfin/`; independent clients, not the official server-hosted frontend. |
| `DIRECTFIN_API_EMBY` | `false` | Enables the Emby-compatible API subset. | Boolean. Shared listener and optional dedicated listener. |
| `DIRECTFIN_API_PLEX` | `false` | Enables experimental Plex-compatible API. | Boolean. Single-user only; requires `DIRECTFIN_PLEX_TOKEN`. No Plex cloud account integration. |
| `DIRECTFIN_API_SUBSONIC` | `false` | Enables Subsonic/OpenSubsonic and music indexing. | Boolean. Multiuser requires Web and `DIRECTFIN_SUBSONIC_ENCRYPTION_KEY`. Required for Subsonic remote music and local Invidious music. |
| `DIRECTFIN_API_WEB` | `false` | Enables Directfin's embedded browser at `/browse/`. | Boolean. Multiuser requires a valid Web origin and a login mechanism. Required for Cast, OIDC and multiuser Invidious credential management. |
| `DIRECTFIN_API_DLNA` | `false` | Enables LAN-only UPnP AV/DLNA. | Boolean. Single-user only. Requires advertised IPv4 HTTP origin and trusted IPv4 CIDRs. No user authentication. |
| `DIRECTFIN_API_CAST` | `false` | Enables the optional Google Cast sender/controller and receiver media paths. | Boolean. Requires Web and `DIRECTFIN_CAST_MEDIA_BASE_URL`. Receiver must support the original media format. |
| `DIRECTFIN_API_INVIDIOUS` | `false` | Enables a separate Invidious-compatible listener for Videre and other compatible clients. | Boolean; unset/empty disables it. Requires a trusted Invidious origin and either preview or multiuser authentication. See [Invidious and Videre](#invidious-and-videre). |
| `DIRECTFIN_API_YOUTUBE_WEB` | `false` | Enables a separate Invidious-compatible listener for the YouTube in Web UI. | Boolean; unset/empty disables it. Requires a trusted Invidious origin and either preview or multiuser authentication. |


API switches select server implementations, not full protocol compatibility. No setting enables FFmpeg, transcoding, remuxing, full official media-server frontends, or STRM support.

## Protocol listeners and compatibility

| Environment variable | Default | Purpose | Accepted values / restrictions |
| --- | --- | --- | --- |
| `DIRECTFIN_EMBY_LISTEN` | `:8097` | Dedicated Emby TCP listener. | Address or exact `off` to disable only the dedicated listener. Emby remains available on its shared route if its API switch is enabled. |
| `DIRECTFIN_PLEX_LISTEN` | `:32400` | Dedicated Plex TCP listener. | Address or exact `off`; only used when Plex enabled. Single-user only. |
| `DIRECTFIN_EMBY_PUBLIC_USER` | `false` | Allows unauthenticated Emby login discovery to display the configured shared username. | Boolean. Forbidden in multiuser mode. Prefer disabled. |
| `DIRECTFIN_PUBLIC_ARTWORK` | `false` | Allows unauthenticated indexed Jellyfin/Emby artwork access. | Boolean. Forbidden in multiuser mode. Does not make all media or Invidious art public. |
| `DIRECTFIN_JELLYFIN_SIGNED_SOURCE_IDS` | `true` | Uses signed playback-only source identifiers for clients that reconstruct stream URLs. | Boolean. Retain the default for clients that need this compatibility behavior; disabling may break playback in those clients. It is not a global authentication bypass. |

When Jellyfin is disabled and Emby enabled, unprefixed MediaBrowser routes serve Emby. Explicit routes for disabled APIs are unavailable. See [configuration](configuration.md#interfaces).

## Single-user credentials and monitoring

| Environment variable | Default | Purpose | Accepted values / restrictions |
| --- | --- | --- | --- |
| `DIRECTFIN_USER` | `media` | Shared single-user account username. | Does not authenticate individual multiuser accounts. |
| `DIRECTFIN_PASSWORD` | Unset | Shared single-user media/Web password. | Required for single-user Jellyfin, Emby, Web or Subsonic. At least 12 bytes; shipped example placeholders rejected. Ignored for multiuser authentication. |
| `DIRECTFIN_TOKEN_SECRET` | Unset | Private signing secret for applicable Directfin protocol tokens and grants. | Required for Jellyfin, Emby or Web, and always in multiuser mode. At least 32 bytes; shipped placeholders rejected. Generate a unique random secret and persist it. |
| `DIRECTFIN_PLEX_TOKEN` | Unset | Separate local Plex token. | Required with Plex, at least 32 bytes and not a shipped placeholder. Do not supply a Plex cloud token. Forbidden to enable Plex in multiuser mode. |
| `DIRECTFIN_METRICS_TOKEN` | Unset | Protects `/metrics` using `Authorization: Bearer <token>`. | At least 32 bytes if supplied; shipped placeholders rejected. Unset disables metrics (404). Use a separate random token, not a media/API key. Invidious metrics are included on the shared listener, not port 8098. |

Length validation is not an entropy check. Generate each signing, encryption and monitoring secret independently. For example, `openssl rand -hex 32` produces 32 random bytes represented as 64 hexadecimal characters. Do not copy a sample placeholder into production.

## Music and remote discovery

| Environment variable | Default | Purpose | Accepted values / restrictions |
| --- | --- | --- | --- |
| `DIRECTFIN_MUSIC_SCAN_WORKERS` | `4` | Concurrent music metadata-reading workers. | Integer `1`–`32`. Parsed even when Subsonic is disabled. Higher values can increase I/O and memory use. |
| `DIRECTFIN_CACHE_DIR` | Unset | Optional persistent metadata scan cache. | Absolute dedicated directory, not `/`, outside all media roots. Keep separate from identity storage; private and writable by the service user. Disposable metadata, not audio storage or an identity backup. |
| `DIRECTFIN_REMOTE_MUSIC_ENABLED` | `false` | Enables remote music discovery/playback in Subsonic and applicable Web music features. | Boolean. Requires `DIRECTFIN_API_SUBSONIC=true` and `DIRECTFIN_INVIDIOUS_URL`. Independent of the dedicated Invidious adapter switch. |
| `DIRECTFIN_REMOTE_MUSIC_SEARCH_MODE` | `combined` (when remote music enabled) | Selects Subsonic/Web remote discovery behavior. | Exact `combined` (local and remote) or `fallback` (remote when applicable local matches are absent). Not Videre's source-selection setting. |
| `DIRECTFIN_INVIDIOUS_URL` | Unset | Trusted upstream Invidious HTTP(S) origin for remote music and/or the dedicated Invidious adapter. | Required when either feature is enabled. Configure a fixed trusted origin; no credentials, non-root path, query or fragment. The upstream must support required metadata/media routes; Companion must be reachable at the same configured origin when needed. |
| `DIRECTFIN_YTMUSIC_API_URL` | Unset | Optional private YouTube Music metadata catalog service. | HTTP(S) origin, e.g. `http://ytmusic-catalog:8080`. Used by enabled remote music and/or Invidious integrations; does not enable them by itself. Use a compatible sidecar version with real album playlist IDs. The sidecar has no inbound authentication; do not expose it publicly. |

The metadata cache may contain private paths and tags; it does not store remote recordings. It is optional and rebuildable. Local media remain original files and are served without audio transcoding. The shared catalog provider is used when both integrations are configured with the catalog; otherwise the applicable integration manages its own bounded caches. See [hybrid music](remote-music.md) and [Invidious music catalog](invidious-music-catalog.md).

## DLNA and Google Cast

| Environment variable | Default | Purpose | Accepted values / restrictions |
| --- | --- | --- | --- |
| `DIRECTFIN_DLNA_LISTEN` | `:8200` | Dedicated DLNA HTTP listener. | TCP address; bind to the trusted LAN IP when possible. Only used when DLNA enabled. |
| `DIRECTFIN_DLNA_BASE_URL` | Unset | Advertised DLNA media origin. | Required with DLNA; HTTP URL with a literal, non-unspecified IPv4 address and correct reachable port. No path/query/fragment. Not HTTPS or a hostname. |
| `DIRECTFIN_DLNA_NETWORKS` | Unset | Allowed networks for DLNA access. | Required with DLNA; comma-separated explicit IPv4 CIDRs, e.g. `192.168.10.0/24,192.168.20.0/24`. IPv6 and `/0` rejected. No wildcard. |
| `DIRECTFIN_DLNA_INTERFACE` | Unset | Optional interface name for SSDP multicast. | Actual interface visible to the process, e.g. `enp3s0` on a host or the container's LAN NIC. Unset lets discovery choose suitable interfaces. |
| `DIRECTFIN_CAST_MEDIA_BASE_URL` | Unset | Advertised origin that Google Cast receivers use for media grants. | Required with Cast; exact reachable HTTP(S) origin. Use HTTPS for production, actual LAN IP for isolated HTTP tests. `localhost` is not receiver-reachable. Web sender requires a secure context except supported localhost development. |

DLNA exposes the entire indexed video library to allowed peers without login. Restrict TCP and UDP 1900 multicast to the trusted LAN, never expose DLNA via a public proxy, and use a separate single-user deployment if multiuser operation is needed. Cast uses signed, resource-scoped URLs and supports a single selected media resource, not whole-queue server-side casting. Keep receiver grants private and preserve Range requests.

## Multiuser identity storage

| Environment variable | Default | Purpose | Accepted values / restrictions |
| --- | --- | --- | --- |
| `DIRECTFIN_MULTIUSER_ENABLED` | `false` | Enables individual accounts and durable identity data. | Boolean. Requires at least Jellyfin, Emby or Web; private token secret; no Plex, DLNA, public artwork or Emby public-user discovery. |
| `DIRECTFIN_DATABASE_DRIVER` | `bbolt` (multiuser) | Selects the identity storage backend. | Exact `bbolt` or `postgres`. Only loaded in multiuser mode. |
| `DIRECTFIN_DATA_DIR` | Unset | Private bbolt identity directory containing `identity.db`. | Required for multiuser bbolt. Existing absolute non-root directory, private permissions (0700 recommended), writable by service UID. Must not overlap media/cache roots in either direction, including resolved symlinks. Database file must be private regular file (0600 recommended). One writer process only. |
| `DIRECTFIN_DATABASE_URL` | Unset | PostgreSQL connection string/DSN for identity storage. | Required for multiuser `postgres`. Valid pgx DSN, e.g. `postgres://directfin:REPLACE_ME@db.example.net:5432/directfin?sslmode=verify-full`. URL-encode credentials, use verified TLS and a dedicated DB/role with migration privileges. Protect the DSN as a secret. Not required for bbolt. |
| `DIRECTFIN_SUBSONIC_ENCRYPTION_KEY` | Unset | Encrypts stored multiuser Subsonic app passwords. | Required with multiuser Subsonic. Exactly 64 hexadecimal characters representing a nonzero 32-byte key; must differ from `DIRECTFIN_TOKEN_SECRET` (case-insensitive comparison). Persist and back up separately. |

Identity schema is **v11** in this release. Multiuser databases migrate at startup even if the Invidious listener is disabled. Single-user operation does not open the identity database. PostgreSQL's pool is fixed at four open and two idle connections per process. PostgreSQL support does not imply multi-instance clustering support. See [multiuser deployment](multiuser.md).

## Web authentication and OIDC

These settings control the multiuser Web authentication layer, except `DIRECTFIN_WEB_ORIGIN`, which is also a common setting for single-user CORS.

| Environment variable | Default | Purpose | Accepted values / restrictions |
| --- | --- | --- | --- |
| `DIRECTFIN_WEB_ORIGIN` | Unset | Exact browser-facing origin; CORS origin and multiuser login/callback base. | Absolute HTTP(S) origin, no wildcard or path/query. Mandatory HTTPS origin for multiuser Web unless its isolated HTTP override is enabled. Separate from the Invidious and Cast origins. |
| `DIRECTFIN_WEB_ALLOW_INSECURE_HTTP` | `false` (multiuser) | Permits HTTP multiuser Web origin for isolated development. | Boolean. Leave false/unset in production. Does not relax the HTTPS requirement for OIDC issuer or enable HTTP Invidious cookie login. |
| `DIRECTFIN_LOCAL_LOGIN_ENABLED` | `true` (multiuser) | Enables local Web username/password login and permitted local member creation. | Boolean. If false, Web requires OIDC. Does not disable protocol-specific media credentials. Setup token requires local login enabled. |
| `DIRECTFIN_SETUP_TOKEN` | Unset | One-time first-administrator Web bootstrap authorization. | Exactly 64 hex characters representing nonzero 32 bytes. Requires multiuser Web and local login. Must differ from token secret, Subsonic key, OIDC client secret and metrics token. Works only before any account exists; remove after bootstrap and restart. |
| `DIRECTFIN_OIDC_ENABLED` | `false` (multiuser) | Enables OpenID Connect login (e.g. Keycloak). | Boolean. Requires Web, exact HTTPS issuer and confidential client credentials. |
| `DIRECTFIN_OIDC_ISSUER` | Unset | Trusted OIDC issuer used for discovery and token validation. | Required with OIDC. Exact HTTPS issuer, up to 1024 bytes; no trailing slash, credentials, query, fragment, wildcard or whitespace. Issuer paths such as `/realms/media` are supported. |
| `DIRECTFIN_OIDC_CLIENT_ID` | Unset | OIDC confidential client identifier. | Required with OIDC; nonempty, at most 256 bytes. |
| `DIRECTFIN_OIDC_CLIENT_SECRET` | Unset | Private OIDC confidential client secret. | Required with OIDC; nonempty, at most 4096 bytes; shipped placeholders rejected. Keep confidential. |
| `DIRECTFIN_OIDC_PROVISIONING` | `linked-only` (OIDC enabled) | Controls automatic account provisioning. | Exact `linked-only` (pre-linked users only) or `self` (eligible new users can provision). Self requires allowed group or explicit allow-all. Never silently links a username collision. |
| `DIRECTFIN_OIDC_ALLOWED_GROUP` | Unset | Required exact group claim for OIDC admission, when configured. | Up to 256 bytes; no leading/trailing whitespace, NUL, CR, LF or tab. Use exact full group path, e.g. `/directfin-users`. For self-provisioning, mandatory unless allow-all explicitly enabled. |
| `DIRECTFIN_OIDC_ADMIN_GROUP` | Unset | Maps an exact OIDC group to administrator role. | Same group string restrictions. Admin group does not bypass allowed-group requirement; assign intended admins to both groups if applicable. Leave unset if not mapping an admin group. |
| `DIRECTFIN_OIDC_ALLOW_ALL_USERS` | `false` (multiuser) | Explicit opt-in allowing self-provisioning without specifying an allowed group. | Boolean. Does not override an explicitly configured allowed group. Prefer false and a restricted group. |
| `DIRECTFIN_OIDC_REDIRECT_URI` | Derived from Web origin | OIDC callback registered with provider. | If supplied, must exactly equal `DIRECTFIN_WEB_ORIGIN` + `/browse/auth/oidc/callback`. Example: `https://directfin.example.net/browse/auth/oidc/callback`. |

OIDC and local Web authentication do not directly authenticate Videre; issue a dedicated Invidious key in the account page after Web login. OIDC group changes take effect at subsequent login; use local disable/revocation for immediate enforcement on new requests. See [multiuser deployment](multiuser.md) and [local account creation](local-account-creation.md).

## Invidious and Videre

`DIRECTFIN_API_INVIDIOUS=true` enables this independent, dedicated API. The upstream `DIRECTFIN_INVIDIOUS_URL` and optional `DIRECTFIN_YTMUSIC_API_URL` are shared setting names documented under [Music and remote discovery](#music-and-remote-discovery).

| Environment variable | Default | Purpose | Accepted values / restrictions |
| --- | --- | --- | --- |
| `DIRECTFIN_INVIDIOUS_LISTEN` | `127.0.0.1:8098` | Dedicated Invidious-compatible HTTP listener. | TCP host:port. For a private container network use `0.0.0.0:8098` and restrict ingress. No `off` value; disable the adapter with its API switch. |
| `DIRECTFIN_INVIDIOUS_AUTH_MODE` | Unset (preview) | Chooses shared preview key or dedicated account keys. | Exact `preview` or `multiuser`; unset selects preview. Production should use `multiuser`, requiring Directfin multiuser, Web, a public origin and grant secret. |
| `DIRECTFIN_INVIDIOUS_TEST_KEY` | Unset | Shared preview-only `X-Directfin-API-Key` credential. | Required in preview, 32–256 printable ASCII characters excluding spaces (ASCII 33–126). Must be unset/empty in multiuser. Keep preview private; not per-user auth. |
| `DIRECTFIN_INVIDIOUS_GRANT_SECRET` | Unset | Private master secret for multiuser playback grants and SID account cookies. | Required in multiuser; exactly 64 hex characters encoding nonzero 32 bytes. Must be unset/empty in preview (preview uses random startup-only grant key). Use an independent secret and keep stable; do not give it to clients. |
| `DIRECTFIN_INVIDIOUS_PUBLIC_URL` | Unset | Exact client-facing Directfin Invidious origin, used for rewritten playback URLs and cookie audience. | HTTP(S) origin; required in multiuser. Preview without this is metadata-only; playback needs a configured public origin. Production HTTPS; account sync requires HTTPS unless its separate development override is set. |
| `DIRECTFIN_INVIDIOUS_UPSTREAM_PUBLIC_URL` | Unset | Optional trusted alias for the origin advertised inside upstream media/asset references. | HTTP(S) origin. Requires `DIRECTFIN_INVIDIOUS_PUBLIC_URL`. It is an approved alias, not a second upstream network destination; requests still use `DIRECTFIN_INVIDIOUS_URL` for approved Invidious routes. |
| `DIRECTFIN_INVIDIOUS_LOCAL_MUSIC` | `false` | Exposes indexed local tracks, artists, albums, art and direct audio playback through Invidious. | Boolean; requires Invidious `multiuser` mode and `DIRECTFIN_API_SUBSONIC=true`. Account must have Local music access as well as required remote permissions. Does not enable local movie/TV playback via this API. |
| `DIRECTFIN_INVIDIOUS_HISTORY` | `false` | Enables account cookie login, watched IDs, subscriptions, personalized feeds and private synchronized playlists. | Boolean; requires Invidious `multiuser` and client-facing HTTPS origin (except explicit development override). This is the shared opt-in for all these account features; there are no separate subscription or playlist environment switches. |
| `DIRECTFIN_INVIDIOUS_HISTORY_ALLOW_INSECURE_HTTP` | `false` (unset) | Allows HTTP origin for account cookie login in isolated development. | Only exact lowercase `true` enables it, and only when history is enabled. The HTTP cookie is not Secure; credentials and account data lack transport protection. Leave unset in production. Separate from the Web HTTP override. |
| `DIRECTFIN_INVIDIOUS_CORS_ALLOWED_ORIGINS` | `` (unset) | CORS domains to allow from a preflight option in reverse proxies. | List of urls Example: https://arvio.example.net,https://arvio-dev.example.net

Multiuser account access requires a dedicated `dfiv.` key. Members need both **Remote video** and **Remote music** permissions; private local music also requires **Local music**. Administrators retain their normal access. Remote video is separately managed in Administration; enabling the listener does not grant it to every member. A local-only music search preference does not bypass the account gate. Generate keys under Your account → Invidious (`/browse/auth/invidious`). Rotation/revocation and account revision changes invalidate old credentials on new requests. Already-open streams may finish.

History sync stores watched IDs, not playback position; native Videre Likes/bookmarks and queue state remain device-local. The Invidious account API is independent of upstream Invidious accounts. No upstream login credentials are required or forwarded.

See [production deployment](invidious-deployment.md), [security](invidious-security.md), [subscriptions](invidious-subscriptions.md), [private playlists](invidious-playlists.md), and [music synchronization](invidious-music-sync.md).

## Compose, build and test settings

These are **not** Directfin runtime configuration flags.

| Name | Default / scope | Purpose and restrictions |
| --- | --- | --- |
| `DIRECTFIN_IMAGE` | `ghcr.io/mzoookle/directfin:latest` in the single-user Compose file; versioned tag in multiuser examples (`1.4.0` for this release) | Compose image selector. Set a published exact tag, digest or tested local image. Changing it does not alter application configuration. |
| `DIRECTFIN_YTMUSIC_IMAGE` | `ghcr.io/mzoookle/directfin-ytmusic-catalog:latest` in the single-user example; matching versioned tag in multiuser catalog overlay | Compose selector for optional catalog sidecar. Pin a compatible image; preferably match the main release. |
| `DIRECTFIN_TEST_POSTGRES_URL` | Unset | Go identity integration tests. Must point to a **disposable, dedicated test database**, never production. Tests may skip without it and modify schema/data. Not required for production PostgreSQL (use `DIRECTFIN_DATABASE_URL` there). |
| `VERSION` | `dev` | Main Containerfile build argument (not a runtime environment variable). Injects version during compilation. Release workflow supplies tag version. |

The optional catalog's own Containerfile sets `PYTHONDONTWRITEBYTECODE=1` and `PYTHONUNBUFFERED=1` for Python's runtime. The catalog application uses its fixed service port 8080; the Directfin environment variables above are configured on the **Directfin** service, not on the catalog. The optional Compose `ytmusic` profile controls the sidecar in the single-user example; the separate multiuser catalog overlay is another way to start it. These are deployment controls, not server feature flags.

Standard Go/runtime or dependency variables (e.g. `GOMEMLIMIT`, `GOGC`, `GOMAXPROCS`, CA certificate and PostgreSQL client settings) are outside the Directfin-specific contract. They can affect the underlying runtime or tools, but are not additional application features. A runtime memory target is not a hard process RSS cap. Configure container limits separately. The Invidious adapter's fixed upstream HTTP transports explicitly disable environment HTTP proxy selection.

## Configuration dependency matrix

| Feature | Required settings and restrictions |
| --- | --- |
| Default single-user Jellyfin | `DIRECTFIN_PASSWORD` and `DIRECTFIN_TOKEN_SECRET`; movie and TV roots. |
| Single-user Subsonic only | `DIRECTFIN_API_JELLYFIN=false`, `DIRECTFIN_API_SUBSONIC=true`, shared password and music root; keep other video interfaces off to avoid requiring video roots. |
| Multiuser | `DIRECTFIN_MULTIUSER_ENABLED=true`, signing secret, at least Jellyfin/Emby/Web, identity backend; disable Plex, DLNA, public artwork and public Emby user discovery. |
| Multiuser bbolt | `DIRECTFIN_DATABASE_DRIVER=bbolt` and private existing `DIRECTFIN_DATA_DIR`. |
| Multiuser PostgreSQL | `DIRECTFIN_DATABASE_DRIVER=postgres` and `DIRECTFIN_DATABASE_URL`. |
| Multiuser Web | Web enabled, external HTTPS Web origin, local login and/or OIDC. |
| First-run Web bootstrap | Multiuser Web, local login, independent `DIRECTFIN_SETUP_TOKEN`, empty identity DB. Remove token after creation. |
| OIDC / Keycloak | Multiuser Web, OIDC enabled, issuer, client ID and secret, matching callback. Self-provisioning requires allowed group or explicit allow-all. |
| Multiuser Subsonic | Multiuser Web, Subsonic enabled, independent Subsonic encryption key, music root. |
| Subsonic/Web remote music | Subsonic, `DIRECTFIN_REMOTE_MUSIC_ENABLED=true`, Invidious upstream; optional catalog. |
| DLNA | Single-user, DLNA enabled, video roots, advertised IPv4 HTTP origin and trusted IPv4 CIDRs. |
| Google Cast | Web enabled, Cast enabled, reachable Cast media origin. |
| Invidious preview | Invidious enabled, upstream origin and preview key; no grant secret, local music or history. Public origin needed for playback. Private test deployment only. |
| Invidious multiuser | Invidious enabled, auth mode `multiuser`, Directfin multiuser + Web, upstream + public origins and independent grant secret; no preview key. |
| Local Invidious music | Multiuser Invidious plus Subsonic index and local music flag; Local music permission. |
| Invidious account sync | Multiuser Invidious plus history flag and HTTPS client-facing Invidious origin. |
| Monitoring | Separate `DIRECTFIN_METRICS_TOKEN`; scrape shared `/metrics`, typically port 8096. |

## Example configurations

All examples are excerpts, not complete secret-bearing deployment files. Generate real independent secrets, supply the required media mounts, and restrict networking before starting. Use matching release image tags or tested local builds. Do not commit real `.env` files.

### Single-user Subsonic-only

```dotenv
DIRECTFIN_API_JELLYFIN=false
DIRECTFIN_API_SUBSONIC=true
DIRECTFIN_MUSIC=/media/music
DIRECTFIN_USER=media
DIRECTFIN_PASSWORD=REPLACE_WITH_A_LONG_UNIQUE_PASSWORD
```

### Multiuser PostgreSQL with Web, Keycloak and music

```dotenv
DIRECTFIN_MULTIUSER_ENABLED=true
DIRECTFIN_DATABASE_DRIVER=postgres
DIRECTFIN_DATABASE_URL=postgres://directfin:REPLACE_ME@db.example.net:5432/directfin?sslmode=verify-full
DIRECTFIN_TOKEN_SECRET=REPLACE_WITH_RANDOM_64_HEX
DIRECTFIN_SUBSONIC_ENCRYPTION_KEY=REPLACE_WITH_DIFFERENT_RANDOM_64_HEX
DIRECTFIN_API_JELLYFIN=true
DIRECTFIN_API_WEB=true
DIRECTFIN_API_SUBSONIC=true
DIRECTFIN_WEB_ORIGIN=https://directfin.example.net
DIRECTFIN_LOCAL_LOGIN_ENABLED=true
DIRECTFIN_WEB_ALLOW_INSECURE_HTTP=false
DIRECTFIN_OIDC_ENABLED=true
DIRECTFIN_OIDC_ISSUER=https://sso.example.net/realms/media
DIRECTFIN_OIDC_CLIENT_ID=directfin
DIRECTFIN_OIDC_CLIENT_SECRET=REPLACE_WITH_PROVIDER_SECRET
DIRECTFIN_OIDC_PROVISIONING=self
DIRECTFIN_OIDC_ALLOWED_GROUP=/directfin-users
DIRECTFIN_OIDC_ADMIN_GROUP=/directfin-admin
DIRECTFIN_OIDC_ALLOW_ALL_USERS=false
DIRECTFIN_API_PLEX=false
DIRECTFIN_API_DLNA=false
DIRECTFIN_PUBLIC_ARTWORK=false
DIRECTFIN_EMBY_PUBLIC_USER=false
```

For bbolt instead, set `DIRECTFIN_DATABASE_DRIVER=bbolt`, remove the PostgreSQL DSN, set `DIRECTFIN_DATA_DIR=/data`, and mount a private existing writable identity directory there. Do not share the DB directory with media/cache.

### Add Videre to the multiuser deployment

```dotenv
DIRECTFIN_API_INVIDIOUS=true
DIRECTFIN_INVIDIOUS_AUTH_MODE=multiuser
DIRECTFIN_INVIDIOUS_LISTEN=0.0.0.0:8098
DIRECTFIN_INVIDIOUS_URL=http://invidious:3000
DIRECTFIN_INVIDIOUS_PUBLIC_URL=https://videre.example.net
DIRECTFIN_INVIDIOUS_UPSTREAM_PUBLIC_URL=https://invidious.example.net
DIRECTFIN_INVIDIOUS_GRANT_SECRET=REPLACE_WITH_ANOTHER_RANDOM_64_HEX
DIRECTFIN_INVIDIOUS_LOCAL_MUSIC=true
DIRECTFIN_INVIDIOUS_HISTORY=true
# Optional existing private sidecar:
# DIRECTFIN_YTMUSIC_API_URL=http://ytmusic-catalog:8080
# Optional Subsonic/Web remote music, independent of Videre:
# DIRECTFIN_REMOTE_MUSIC_ENABLED=true
# DIRECTFIN_REMOTE_MUSIC_SEARCH_MODE=combined
```

Omit the upstream public alias if the upstream does not advertise a different origin. Remove the preview key and both insecure HTTP overrides in production. The all-interface bind is for a private container network; use a TLS proxy dedicated to this hostname. Do not expose the upstream UI, catalog, database or main Web administration using the Videre proxy exception. Preserve credentials and Range headers for Directfin, but redact all secrets and grant queries from logs. See [Invidious deployment](invidious-deployment.md) for complete Pomerium and Incus guidance.

### Add monitoring

```dotenv
DIRECTFIN_METRICS_TOKEN=REPLACE_WITH_ANOTHER_RANDOM_SECRET
```

Scrape the main listener's `/metrics` using the separate Bearer token. See [Grafana](grafana.md) and [Invidious monitoring](invidious-monitoring.md).

## Client headers and fixed limits

The following are **HTTP client headers**, not environment variables:

| Header | Purpose |
| --- | --- |
| `X-Directfin-API-Key` | Dedicated `dfiv.` key in multiuser Invidious, or the test key in preview. Never the grant secret. |
| `X-Directfin-Catalog: music` | Explicit music-oriented discovery and presentation preference. Not authorization. |
| `X-Directfin-Music-Source: local` | Local-only music discovery on the music connection; requires local support and permission. |
| `X-Directfin-Music-Source: remote` | Remote-only music discovery on the music connection. |
| `X-Directfin-Music-Source: combined` | Combined local/remote discovery on the music connection. |

Videre can use separate named video and music connections to the same origin. Use the catalog header and optional source header on the music connection. Without an explicit source preference, ordinary search behavior remains remote; account feeds default to all permitted subscriptions. An explicitly opened saved playlist is not source-filtered. Cookie login for account synchronization uses the dedicated key as the password, with `directfin` as the login name; subsequent account calls require the key and SID cookie. See [Videre setup](invidious-deployment.md).

Important Invidious limits are currently constants, not tunable environment variables: 16 concurrent authentication checks, 8 general upstream metadata operations, 8 remote media operations, 4 admitted account operations, 2 concurrent feed assemblies, 4 feed workers, 4 catalog operations and 2 radio discovery jobs. These are per-process bounds, not guaranteed throughput. Non-media HTTP writes have a 30-second deadline; streaming is exempt. Playback grants have a maximum lifetime of two hours, subject to upstream expiry and authorization. Account SID cookies expire after 30 days. History stores at most 1,800 IDs, subscriptions at most 512 entries, and private playlists at most 32 playlists and 500 recordings per playlist, subject to a 4 MiB stored playlist data ceiling per account. These limits may change in subsequent versions. See [Invidious security](invidious-security.md), [monitoring](invidious-monitoring.md) and [playlists](invidious-playlists.md).

## Secrets, upgrades and operations

- Protect passwords, OIDC client secret, database URL, token secret, Subsonic encryption key, Invidious grant secret, preview key, setup token, metrics token and issued API credentials. Use restricted files/runtime configuration and encrypted backups. The application consumes environment values; a `_FILE` suffix is not a documented Directfin secret-file mechanism.
- Persist token secret, Subsonic encryption key, Invidious grant secret, server identity and mount paths across deployments. Changing signing secrets can invalidate grants/tokens. Changing the Subsonic encryption key without a recovery plan can make stored app passwords unreadable. Rotating the Invidious grant secret invalidates playback grants and SID cookies; changing the client-facing origin also invalidates both, while changing the actual upstream origin invalidates playback grants. Issued account keys have their own lifecycle.
- Do not use either insecure HTTP override in production. They are development switches, not network protection. Directfin does not terminate TLS itself. Use private network access or a trusted TLS reverse proxy and protect the upstream/catalog/DB separately.
- Never log complete playback URLs, query strings, cookies, authorization headers or `X-Directfin-API-Key`. A signed/encrypted URL is still a bearer capability until invalidated or expired. Review logs and tracing at every layer.
- `/healthz`, `/readyz`, `/readyz/video`, `/readyz/music` and protected `/metrics` are shared-listener operations. The dedicated Invidious listener is not the metrics endpoint. Use readiness in addition to liveness, and monitor scan errors and last successful refresh.
- Back up identity storage before upgrading. Schema v11 is not backward compatible with v1.3.0's schema v7. Stop bbolt writers before copying the database; use a coordinated PostgreSQL dump and test restore. Rollback requires matching old binary, configuration and pre-upgrade database. Review restored accounts and rotate credentials if the restored state revives revoked access.
- Keep media roots read-only and trust their contents. Cache and identity storage must be private; do not share them between deployments. Use container resource limits and proxy connection/rate/inactivity controls; application concurrency limits alone do not guarantee denial-of-service resistance.

## Source references

The reference is based on the v1.4.0 feature branch, reviewed revision [`b1b322e4a4ee9cc808408b4aa5f4b189c925d2172626da573a9a3c07eecefee1`](https://github.com/mzoookle/directfin/tree/b1b322e4a4ee9cc808408b4aa5f4b189c925d2172626da573a9a3c07eecefee1). Release documentation changes do not introduce new runtime settings. When adding a new configuration setting, update this reference and relevant examples together.

Primary implementation references (repository-relative):

- [`internal/config/config.go`](../internal/config/config.go): common flags, defaults, durations, credential and origin validation.
- [`internal/config/multiuser.go`](../internal/config/multiuser.go): backend selection, data-directory restrictions and multiuser compatibility.
- [`internal/config/webauth.go`](../internal/config/webauth.go) and [`internal/config/setup.go`](../internal/config/setup.go): Web authentication, OIDC, bootstrap token validation.
- [`internal/api/invidious/adapter.go`](../internal/api/invidious/adapter.go), [`playback.go`](../internal/api/invidious/playback.go) and [`history.go`](../internal/api/invidious/history.go): dedicated listener, upstream, auth modes, playback grants and account sync.
- [`internal/server/server.go`](../internal/server/server.go): startup dependencies, listener wiring and HTTP development override.
- [`internal/identity/bolt.go`](../internal/identity/bolt.go) and [`postgres.go`](../internal/identity/postgres.go): storage restrictions and migration.
- [Single-user environment](../.env.example), [multiuser environment](../.env.multiuser.example), [Compose examples](../compose.example.yaml), [Invidious overlay](../compose.multiuser-invidious.example.yaml), [Containerfile](../Containerfile), and [catalog Containerfile](../extras/ytmusic-catalog/Containerfile): deployment/build defaults.
