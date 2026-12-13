# YouTube Web (v1.4.1 development — Phase 1)

The built-in multiuser browser can optionally search remote YouTube videos and
load thumbnails through Directfin's existing private Invidious transport. This
first increment is a search preview, not a video player. Native playback,
account synchronization, captions, SponsorBlock and Cast are later increments.

Merge into your existing multiuser Web + Invidious configuration:

```dotenv
DIRECTFIN_API_YOUTUBE_WEB=true
```

Default: `false`. The option accepts Go boolean values; use `true` or `false`.
It requires `DIRECTFIN_MULTIUSER_ENABLED=true`, `DIRECTFIN_API_WEB=true`,
`DIRECTFIN_API_INVIDIOUS=true` and `DIRECTFIN_INVIDIOUS_AUTH_MODE=multiuser`,
including the existing required public origin and grant secret. See
[invidious-deployment.md](invidious-deployment.md). No new secret, migration,
public port, service or frontend runtime is needed. Neither Subsonic nor the
optional catalog is required by this remote-only feature. Existing Videre
credentials, account cookies and playback grants are unchanged.

Sign into the existing Directfin Web interface using local login or Keycloak.
Administrators can access YouTube; members must have both Remote video and
Remote music enabled, as for the Invidious API. No dedicated API key is needed
in the browser. The navigation link is shown only when permitted. Browse
`/browse/youtube/` on the existing Web origin; enter a search term. Results
are limited to 50 validated remote video rows per page; page numbers are 1–100
and search terms are limited to 200 UTF-8 bytes. An empty search does not call
upstream. Reserved local music IDs and explicitly nonlisted/private rows are
excluded. The result cards deliberately have disabled playback controls.

Search and thumbnail routes resolve the existing Web session and permissions
before upstream work and recheck before disclosure. The adapter uses the same
fixed upstream HTTP transport and eight-slot metadata admission limit as the
existing listener; no new arbitrary proxy is exposed. Thumbnails are served
only via a fixed validated video-ID path. Redirects and invalid content are
rejected. No API key or browser cookie is forwarded upstream, and no raw upstream
metadata or playback URL is returned to the browser. Search result text is HTML
escaped. Keep the regular Web origin protected and never bypass its session
authentication. Do not add public Pomerium exceptions for `/browse/youtube/`.

## Validation

- Check disabled mode (no link, 404) and startup rejection of incompatible settings.
- Sign in as an admin and as a permitted member without an Invidious API key;
  confirm search and thumbnails. Denied members must not see the navigation link
  or retrieve direct search/image routes (403). Anonymous page requests redirect
  to login; anonymous images return 401. Revoke permission and repeat.
- Check search pagination, empty search, invalid queries, escaped HTML, upstream
  errors and existing Videre API-key authentication. Verify no external Invidious
  calls from the browser and no credentials in upstream logs.
- Run `go test ./...`, `go test -race ./...`, `go vet ./...`, and build.
