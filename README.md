# Directfin

![Directfin — Less server. More media.](assets/branding/github-social-preview.png)

**Less server. More media.**
A lightweight Go, read-only movie/TV/music server implementing small Jellyfin-, Emby- and Plex-compatible API subsets. Optional Subsonic music API, LAN-only UPnP AV/DLNA, and an embedded browser with Google Cast. Local by default; optional Invidious remote music and a separately deployable YouTube Music metadata catalog add hybrid discovery, artwork, radio and lyrics. Single-user mode requires no database; opt-in multiuser mode supports bbolt or PostgreSQL, individual library permissions and optional OpenID Connect (OIDC). Plex and DLNA are single-user only. No FFmpeg, transcoding or STRM. Not affiliated with Jellyfin, Emby, Plex, ARVIO or YouTube.

## Brand and web experience

The following are approved **design concept boards**, not screenshots of the shipping web UI. They illustrate the Directfin identity and visual direction. The web interface implements the logo, library cards, browsing, unified search and single-file playback; the concept also depicts future local-library features such as watch history, watchlists, playlists and a persistent playback bar. The optional YouTube interface has separate shared history and playlists.
<!--
![Directfin brand identity system concept](assets/branding/brand-identity-concept.png)
-->
![Directfin web product experience concept](assets/branding/web-experience-concept.png)

[Brand guidelines and reusable logo assets](docs/branding.md) · [Grafana setup](docs/grafana.md) · [Importable Grafana dashboard](docs/directfin-grafana.json)

## Client compatibility — read before connecting

**Directfin is a minimal local file server, not a drop-in replacement for the official media servers.** Its optional built-in browser is not their web frontend. It does not ship their web frontends, implement their complete APIs, or provide their cloud account services. Prefer independent clients that render their own interface and accept manually configured local servers. Compatibility depends on the client and version; an enabled adapter alone is not a guarantee of playback.

| Client | Status |
|---|---|
| ARVIO (Jellyfin/Silo mode) | Movie/episode playback, local matching, seeking and multiple versions validated on earlier builds; artwork N/A (ARVIO uses its own TMDB metadata). |
| Findroid | Login, browsing, artwork and playback confirmed with signed source IDs enabled (now default). |
| Yamby (Emby) | Login, browsing, playback and artwork confirmed. |
| Official Jellyfin Android mobile | Not supported: requires the server-hosted Jellyfin Web frontend. |
| Official Emby app (tested client) | Not supported: requests `/emby/web/index.html`; no Emby frontend is bundled. |
| Plezy (Jellyfin and Emby modes) | Login, browsing, playback and artwork confirmed. |
| Plezy / Moonfin (Plex mode) | Account discovery not supported; local-only Plex adapter remains experimental. |
| Official Plex apps | Not supported: no Plex account claiming, cloud discovery or account authentication. Do not provide Plex account tokens. |
| Moonfin (Jellyfin mode) | Login, browsing, playback and artwork confirmed. |
| VLC (DLNA) | Discovery, movies and TV hierarchy, artwork, playback and seeking confirmed. |
| Embedded web browser | Local video/music and hybrid music search, album browsing, artwork, page-local queues, radio and lyrics; optional YouTube video playback, history, subscriptions, private playlists and captions validated. |
| Google Cast receivers | Local movies/TV and MP3/FLAC plus single remote AAC/M4A tracks, metadata, artwork and seeking; optional progressive YouTube MP4 casting validated on compatible receivers.
| Wholphin (Jellyfin) | Login, browsing, artwork and playback confirmed. |
| ARVIO (Subsonic) and DSub2000 | Local music and server-side remote discovery/playback validated; client UI support varies. |
| Tempus | Local/remote music and Instant Mix (similar songs) validated. |
| Symfonium | Local library works with correct Web origin; synchronized local-index search does not discover on-demand remote catalog songs. |
| Substreamer | Connected to previous production Directfin over mobile data; development LAN login did not reach server. v1.2.0 compatibility unverified. |
| Videre (mobile/TV, Invidious adapter) | Local/remote music, remote videos, history, subscriptions, feeds and private server playlists validated; native Music Likes remain device-local. |
| Jellyfin Android TV, other independent clients | Not yet validated. |

No server-side transcoding or remuxing is available. Playback depends on the player's native media-format and codec support. Persistent watched IDs, remote-video resume positions, subscriptions, private playlists and Watch Later are shared by the optional Invidious account API and YouTube Web; the other media adapters do not gain this state. Resume positions require a compatible client; persistent playback queues are not implemented. Optional catalog-based song radio is available; remote results are not in the scanned library. Report the client/version and sanitized request logs when encountering errors.

## Videre / Invidious compatibility

Use the [production Invidious guide](docs/invidious-deployment.md) for configuration, private upstream access, Videre accounts, Incus and Pomerium routing, backup and rollback. See [monitoring](docs/invidious-monitoring.md) and the [Invidious Grafana dashboard](docs/directfin-invidious-grafana.json). The dedicated listener is disabled by default and is not a full Invidious replacement.

## Native YouTube Web

Optional, disabled by default. Enable the multiuser Web and Invidious adapters to use search, adaptive video, history, synchronized resume, subscriptions, playlists, Watch Later, captions, SponsorBlock and progressive Chromecast through the Directfin browser. See [YouTube Web deployment](docs/youtube-web.md). No API key is required for the Web session; Videre continues to use its existing credentials. Compatible ARVIO Android clients can use the authenticated Invidious-compatible API, including shared resume, Watch Later and SponsorBlock. ARVIO Web integration is developed separately; cross-origin browser account access is not part of this release. See [resume](docs/invidious-resume-api.md), [Watch Later](docs/youtube-watch-later.md) and [SponsorBlock API](docs/youtube-sponsorblock-api.md).

## Install

The official Linux AMD64 and ARM64 images are published to `ghcr.io/mzoookle/directfin`. For a new installation, download the [Compose example](compose.example.yaml) and [environment template](.env.example) from the same release, then follow the [installation guide](docs/installation.md) to configure credentials and read-only library mounts. Use `DIRECTFIN_IMAGE` in `.env` to select a specific release or a locally built image. The `latest` tag tracks stable releases only.

## Multiuser mode

Choose the [multiuser deployment guide](docs/multiuser.md) for account setup, database choice, library permissions, Keycloak, Cast, reverse-proxy routing and backups. Use [the multiuser environment template](.env.multiuser.example) and either [bbolt Compose](compose.multiuser.example.yaml) or [PostgreSQL Compose](compose.multiuser-postgres.example.yaml). [Incus configuration](docs/multiuser-incus.md) is also available. Existing single-user deployments remain the default and use the original examples.

## Run from source or a standalone binary

The following is a single-user example.

Requires Linux and a currently security-supported Go toolchain to build. Build with `go build -o directfin ./cmd/directfin` or use the Containerfile. Set both video library directories (even if one is empty) when any video adapter is enabled. A Subsonic-only configuration does not require video directories.

```sh
export DIRECTFIN_MOVIES=/path/to/movies DIRECTFIN_TV=/path/to/tv
export DIRECTFIN_USER=media
read -rs -p 'Media password (12+ characters): ' DIRECTFIN_PASSWORD; echo
export DIRECTFIN_PASSWORD
export DIRECTFIN_TOKEN_SECRET=$(openssl rand -hex 32)
./directfin
```
Persist the secret and password securely across restarts or existing client tokens will stop working. Default listen is :8096; set DIRECTFIN_LISTEN=127.0.0.1:8096 for local-only tests. Connect ARVIO as Jellyfin/Silo with the configured credentials. For a separate MediaBrowser/Plex/Subsonic web client that needs CORS, set DIRECTFIN_WEB_ORIGIN to its exact HTTP(S) origin, e.g. https://media.example.net. The built-in browser does not need this setting. HTTPS may be required by browsers; terminate TLS in your proxy. No built-in TLS. Keep on trusted LAN or behind a TLS proxy with rate limiting; single shared account, deterministic revocable token (rotate secret), shared login throttling (20-request burst, 30 requests/minute sustained; includes failed Web/Subsonic authentication and MediaBrowser login attempts). Do not expose raw HTTP publicly. Media mounts must be trusted and read-only; symlinks are skipped and file opens reject symlinks in every path component; trusted read-only mounts are still required (hardlinks and privileged mount changes are outside the protection model).

## Buildah and Incus
```sh
buildah bud -t localhost/directfin:local -f Containerfile .
```
Publish to a registry accessible by incus-compose, or import the OCI image using your existing workflow. Copy compose.example.yaml and update image name and mount paths in compose.yaml, copy .env.example to .env, set real secrets, then deploy with your incus-compose workflow. The container runs as UID/GID 65532; ensure mapped IDs can read the mounts. Compose is an example, not tested on Incus here. Keep .env private (chmod 600).

## Library layout
```
movies/The Matrix (1999) [tmdbid-603]/The Matrix (1999).mkv
movies/The Matrix (1999) [tmdbid-603]/The Matrix (1999) - 1080p.mp4
movies/The Matrix (1999) [tmdbid-603]/poster.jpg
movies/The Matrix (1999) [tmdbid-603]/fanart.jpg
tv/Breaking Bad (2008) [tmdbid-1396]/tvshow.nfo
tv/Breaking Bad (2008) [tmdbid-1396]/Season 01/Breaking Bad S01E01.mkv
```
One movie per top-level folder; multiple video files therein are treated as alternate versions (no extras handling). Loose movie files are also recognized. TV requires one top-level series folder and SxxExx filenames. Multi-episode files are not supported. NFO title/year/uniqueid tags override inferred data. Optional poster/fanart and episode thumb images are served unchanged. No downloaded artwork or metadata. The library is enumerated every five minutes (DIRECTFIN_SCAN_INTERVAL); unchanged snapshots are not published, and file sizes are cached at scan time. Failed refreshes retain the previous snapshot. IDs derive from paths and episode numbers, so renames can change IDs. Local video adapters do not persist watch state; see [configuration](docs/configuration.md) for the optional music metadata cache.

## API
Captured routes: GET System/Info/Public, POST Users/AuthenticateByName, GET Users/{id}/Views, GET Users/{id}/Items, GET Items/{id}/Images/Primary and Backdrop/{index}, GET/HEAD Videos/{id}/stream. Also basic Items, UserViews, Users/Me and PlaybackInfo routes. List supports ParentId, Recursive, IncludeItemTypes, ExcludeItemTypes, SearchTerm, Ids, Years, AnyProviderIdEquals, StartIndex, Limit, SortOrder. Other filters and SortBy semantics are not implemented. Source IDs select versions; original bytes served using http.ServeContent. No duration, codec probing, or embedded/external subtitle descriptors. Playback-report endpoints acknowledge authenticated reports but do not persist them. Browser/player codec support determines playback. No assertion of complete ARVIO or Jellyfin compatibility.

## Test
`go test -v ./...` and `go vet ./...`. Tests use synthetic byte files, not real video. Try login, Movies/TV browsing, catalog-to-local matching, multiple versions, playback and seeking in ARVIO. Report failed route/status and sanitized query parameter names, never tokens/passwords. Physical client compatibility and Incus deployment are separately user-validated as described above; automated tests use synthetic fixtures.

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
Use a private network or HTTPS. Metrics include library counts by type, completed API requests/errors/bytes, active requests (including active video requests, not unique viewers), scan success/error counts, last scan duration and last successful scan timestamp. Health/metrics scrapes are excluded from API request counters. Additional scan, cache and Go runtime metrics are included in the [Grafana dashboard](docs/directfin-grafana.json). Use existing Incus/node metrics for container CPU and RSS. Example PromQL: `time() - directfin_last_successful_scan_timestamp_seconds` and `increase(directfin_scan_errors_total[15m])`.

## AI
Disclosure of AI Use for some development, most testing, most branding, and some documentation.

## Documentation

- [Multiuser installation and operations](docs/multiuser.md) — accounts, databases, permissions, SSO, proxy routing and backup/restore.
- [Multiuser Incus deployment](docs/multiuser-incus.md) — native configuration and mapped storage.
- [Installation and upgrades](docs/installation.md) — Docker, Podman, Incus and standalone Linux binaries.
- [Environment variable reference](docs/environment-variables.md) — complete configuration options, defaults, 
- [Configuration and deployment](docs/configuration.md) — all environment settings, music, DLNA, Cast and cache options.
- [Hybrid music guide](docs/remote-music.md) — optional catalog, Invidious, radio, lyrics, network setup and troubleshooting.
- [Remote music audit](docs/remote-music-audit.md) — scope, limits and release gates.
- [API testing](docs/api-testing.md) — local compatibility smoke tests.
- [Security policy](SECURITY.md) and [source/security review](docs/security-audit.md) — deployment trust boundaries and audit findings.
- [Release engineering](docs/releasing.md) — CI and release process.
- [Changelog](CHANGELOG.md) — release history and upgrade notes.

## License

Directfin is licensed under the [GNU Affero General Public License v3.0 only](LICENSE) (`AGPL-3.0-only`). Commercial use is permitted. Modified versions offered as network services must offer their corresponding source to users as required by Section 13. Independent API clients do not automatically become AGPL-covered. See [source availability](docs/source-availability.md), [branding guidelines](docs/branding.md), and [contributing](CONTRIBUTING.md).
