# Configuration and deployment
dependencies, restrictions and deployment examples.
Directfin runs as one read-only local media process on Linux. Use a supported Go toolchain for source builds; the Containerfile uses Go 1.27. See the [security policy](../SECURITY.md) before exposing any service. Use `.env.example` as a template, not as a source of real secrets. Set a unique password and generate secrets independently with `openssl rand -hex 32`.

The original settings below apply to single-user mode unless noted. For multiuser-only environment variables, example files and deployment rules see the [multiuser guide](multiuser.md#configuration-reference). Multiuser mode is off by default. For the optional dedicated Invidious-compatible listener, see its [configuration reference](invidious-deployment.md#configuration).

## Environment variables

- [Environment variable reference](docs/environment-variables.md) — complete configuration options, defaults, 

| Variable | Default | Purpose |
|---|---|---|
| `DIRECTFIN_LISTEN` | `:8096` | Shared HTTP listener |
| `DIRECTFIN_MOVIES` | `/media/movies` | Movies directory |
| `DIRECTFIN_TV` | `/media/tv` | TV directory |
| `DIRECTFIN_USER` | `media` | Shared account username |
| `DIRECTFIN_PASSWORD` | unset | Single-user Jellyfin, Emby, Web or Subsonic password; minimum 12 characters; ignored in multiuser mode |
| `DIRECTFIN_TOKEN_SECRET` | unset | Required for Jellyfin, Emby or Web; minimum 32 characters |
| `DIRECTFIN_SERVER_ID` | `directfin` | Stable server identity input |
| `DIRECTFIN_METRICS_TOKEN` | unset | Separate metrics bearer secret; minimum 32 characters; unset disables metrics |
| `DIRECTFIN_SCAN_INTERVAL` | `5m` | Full directory enumeration interval, at least one second |
| `DIRECTFIN_SHUTDOWN_TIMEOUT` | `30s` | Graceful shutdown deadline |
| `DIRECTFIN_DEBUG` | `false` | Sanitized request diagnostics |
| `DIRECTFIN_WEB_ORIGIN` | unset | Exact HTTP(S) CORS origin; mandatory external HTTPS origin for multiuser Web (isolated development HTTP opt-in only) |
| `DIRECTFIN_API_JELLYFIN` | `true` | Jellyfin adapter |
| `DIRECTFIN_API_EMBY` | `false` | Emby adapter |
| `DIRECTFIN_API_PLEX` | `false` | Experimental Plex adapter |
| `DIRECTFIN_API_SUBSONIC` | `false` | Subsonic music adapter |
| `DIRECTFIN_REMOTE_MUSIC_ENABLED` | `false` | Optional remote music; requires Subsonic |
| `DIRECTFIN_INVIDIOUS_URL` | unset | Required HTTP(S) Invidious origin when remote music enabled |
| `DIRECTFIN_REMOTE_MUSIC_SEARCH_MODE` | `combined` | Local first, or `fallback` when no local matches |
| `DIRECTFIN_YTMUSIC_API_URL` | unset | Optional trusted catalog HTTP(S) origin |
| `DIRECTFIN_API_DLNA` | `false` | LAN-only UPnP AV / DLNA |
| `DIRECTFIN_API_WEB` | `false` | Built-in authenticated browser |
| `DIRECTFIN_API_CAST` | `false` | Optional Google Cast controller; requires Web |
| `DIRECTFIN_EMBY_LISTEN` | `:8097` | Dedicated Emby listener; `off` disables dedicated port |
| `DIRECTFIN_PLEX_LISTEN` | `:32400` | Dedicated Plex listener; `off` disables dedicated port |
| `DIRECTFIN_PLEX_TOKEN` | unset | Separate local token; minimum 32 characters when Plex enabled |
| `DIRECTFIN_EMBY_PUBLIC_USER` | `false` | Allow the Emby login screen to display configured username |
| `DIRECTFIN_PUBLIC_ARTWORK` | `false` | Allow unauthenticated indexed Jellyfin/Emby artwork only |
| `DIRECTFIN_JELLYFIN_SIGNED_SOURCE_IDS` | `true` | Signed playback-only source IDs for clients that rebuild stream URLs |
| `DIRECTFIN_MUSIC` | `/media/music` | Music directory |
| `DIRECTFIN_MUSIC_SCAN_WORKERS` | `4` | Bounded metadata concurrency (1–32) |
| `DIRECTFIN_CACHE_DIR` | unset | Private writable absolute directory outside media roots |
| `DIRECTFIN_DLNA_LISTEN` | `:8200` | Dedicated DLNA HTTP listener |
| `DIRECTFIN_DLNA_BASE_URL` | required with DLNA | Advertised HTTP origin with IPv4 address and port |
| `DIRECTFIN_DLNA_NETWORKS` | required with DLNA | Comma-separated trusted IPv4 CIDRs; no /0 |
| `DIRECTFIN_DLNA_INTERFACE` | unset | Optional multicast interface |
| `DIRECTFIN_CAST_MEDIA_BASE_URL` | required with Cast | Receiver-reachable HTTP(S) origin, including nondefault port |

API flags accept Go boolean values; use `true` or `false`. Invalid flags fail startup. Credentials and secrets must not equal the public example placeholders. Length checks do not establish randomness. Keep server ID, password and token secret stable across deployments unless intentionally invalidating client tokens. Keep Plex and metrics tokens separate. This describes single-user mode. Multiuser accounts use the identity database instead.

## Interfaces

Jellyfin uses `/jellyfin/` and root MediaBrowser routes. Emby uses `/emby/` and optionally its dedicated listener; when Jellyfin is off, unprefixed MediaBrowser routes serve Emby. Experimental Plex uses `/plex/`, `/identity`, `/library/` and `/search` or its dedicated port. Do not use Plex cloud credentials. Explicit disabled prefixes return 404. All video adapters share the same video index.

Web is at `/browse/`. Subsonic clients use the shared server origin, without adding `/rest/` unless a client specifically requires it. Subsonic requests use `/rest/<method>.view`, JSON/XML, and protocol-specific username/password or salted token parameters. Single-user Web uses HTTP Basic; multiuser Web uses browser sessions. Subsonic uses protocol-specific credentials. Use HTTPS for remote access. Music-only Subsonic deployments can disable all video adapters in single-user mode; the current Web adapter still requires video directory roots (empty directories are fine).

### Music

```yaml
environment:
  DIRECTFIN_API_SUBSONIC: "true"
  DIRECTFIN_API_WEB: "true"
  DIRECTFIN_MUSIC: /media/music
  DIRECTFIN_MUSIC_SCAN_WORKERS: "4"
  DIRECTFIN_CACHE_DIR: /cache
volumes:
  - /path/to/music:/media/music:ro
  - /path/to/directfin-cache:/cache:rw
```

This is an excerpt to merge into the Compose example, not a full deployment. Keep existing video mounts if Web or other video adapters are enabled. Create the cache directory privately and grant the container's UID/GID 65532 access (account for Incus UID mapping). Use one cache directory per Directfin instance. Cache records contain private local paths and tags, not audio or image blobs or credentials. The versioned JSON file is optional, limited to 256 MiB and atomically replaced; a missing/corrupt/incompatible/unwritable cache falls back to a normal scan. Stop Directfin before deleting the cache. Path, size and modification time determine tag reuse: edits that preserve those values may need cache deletion and restart. Media stays read-only. Do not place the cache inside any media root.

Recommended layout: `Artist/Album/01 - Track.flac`, optionally `CD1/` and `CD2/` subfolders. Local cover images take precedence over embedded MP3/FLAC art. MP3/FLAC tags, disc/track ordering, compilation tags, sample rate/channel count and FLAC bit depth are supported where available. Other supported audio file extensions use folder/filename metadata. No audio decoding, transcoding, persistent playlists, favorites or queue state. Requested cover resizing is not implemented. Embedded art is served as original bounded image bytes (maximum 16 MiB).

### Optional hybrid music

See [remote music](remote-music.md) for Invidious setup, the optional `ytmusic` Compose profile, bridge/host networking, local-first discovery, artwork, song radio, lyrics and resource limits. `DIRECTFIN_YTMUSIC_IMAGE` is a Compose image selector, not a Directfin runtime variable. Remote operations are on demand; they do not populate the scanned library. Local-only operation remains the default. For third-party browser/WebView clients, configure the exact required `DIRECTFIN_WEB_ORIGIN` (scheme, host and port); do not add broad CORS exceptions.

### Cast

```yaml
DIRECTFIN_API_WEB: "true"
DIRECTFIN_API_CAST: "true"
DIRECTFIN_CAST_MEDIA_BASE_URL: "https://directfin.example.net"
```

Use desktop Chrome at a trusted HTTPS sender origin, or localhost for development. The optional sender loads Google's SDK; the receiver retrieves the original media directly from the configured origin. For LAN testing use an actual LAN IP and port, e.g. `http://192.168.1.20:8096`, not localhost. Receivers must support the media's codec. MP4 H.264/AAC or MP3 are useful tests. Music Cast also sends track/artist/album metadata and available signed cover artwork. Single-file playback only.

If using Pomerium or another authenticating reverse proxy, the receiver cannot complete interactive authentication. In single-user mode only, bypass that authentication for the signed `/browse/media/`, `/browse/audio/` and `/browse/cast-art/` prefixes as needed. In multiuser mode the receiver uses only `/browse/cast-receiver/`; ordinary media and audio routes require a browser session. See the [multiuser proxy guide](multiuser.md#reverse-proxy-and-cast). Preserve query strings for routing, but redact them from logs. Preserve Range headers. Directfin verifies grants itself. Do not bypass authentication for `/browse/`, `/rest/`, `/metrics` or other API routes simply to make Cast work. Separate intentional client proxy policies may be necessary for API clients that cannot complete SSO. See [security policy](../SECURITY.md).

### DLNA

```yaml
DIRECTFIN_API_DLNA: "true"
DIRECTFIN_DLNA_LISTEN: "192.168.1.20:8200"
DIRECTFIN_DLNA_BASE_URL: "http://192.168.1.20:8200"
DIRECTFIN_DLNA_NETWORKS: "192.168.1.0/24"
DIRECTFIN_DLNA_INTERFACE: "enp3s0"
```

DLNA is prohibited in multiuser mode; run a separate single-user instance with only the intended video library if needed. This interface deliberately has no login. Every allowed peer can browse and play the entire indexed video library. Bind the dedicated listener to the trusted LAN IP and enforce the same network policy at the firewall. Never proxy this listener or publish it to the Internet. SSDP uses IPv4 UDP 1900 and multicast 239.255.255.250; the shared API listener does not expose DLNA. Docker host networking may be needed for multicast discovery; remove the `ports` block if using host networking. Incus should use an appropriately connected NIC, with the actual interface name visible inside the container. No privileged container or added capabilities are required.

## Operations

- `/healthz` is liveness; `/readyz` requires all enabled libraries; `/readyz/video` and `/readyz/music` report independent readiness (404 if disabled). On subsequent scan errors, each previously published library remains available. Monitor scan errors and last success as well as readiness.
- `/metrics` requires its own bearer secret and is disabled by default. See [Grafana](grafana.md).
- Debug request logs use route placeholders and avoid query strings, credentials and bodies. Filesystem error messages can contain private paths. Review reverse proxy/access logs separately.
- Keep media mounts read-only, run as non-root, keep cache and secrets private, and apply container resource limits appropriate to the deployment. When using a Docker-compatible runtime, consider a read-only root filesystem, dropped capabilities and `no-new-privileges`, while retaining a writable cache mount if enabled. Incus configuration differs.
- Permit enough shutdown time for the configured graceful drain. Long streams may be interrupted on restart. Do not impose a short absolute write deadline on active video streams; use proxy connection/concurrency limits and sensible idle-write timeouts to control stalled clients.
