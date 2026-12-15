# Native YouTube Web (v1.4.1)

Directfin's optional multiuser browser plays remote YouTube videos through its
configured Invidious instance. It shares Directfin account history, subscriptions
and private playlists with compatible Videre clients, not an upstream Google account.

## Enable

Start with a working [multiuser deployment](multiuser.md) and
[Invidious configuration](invidious-deployment.md). Merge these settings into
that configuration (do not replace existing secrets or origins):

```dotenv
DIRECTFIN_MULTIUSER_ENABLED=true
DIRECTFIN_API_WEB=true
DIRECTFIN_API_INVIDIOUS=true
DIRECTFIN_INVIDIOUS_AUTH_MODE=multiuser
DIRECTFIN_API_YOUTUBE_WEB=true
DIRECTFIN_INVIDIOUS_HISTORY=true
# Optional; leave unset to disable SponsorBlock.
# DIRECTFIN_YOUTUBE_SPONSORBLOCK_URL=http://sponsorblock:8080
```

YouTube Web defaults to false. The existing Invidious public origin and grant
secret remain required, even if only the Web player is used. History enables
shared account features. Subsonic indexing and the optional YouTube Music
catalog are not required for remote YouTube video. Administrators and members
with both Remote video and Remote music permission can access the feature using
local login or OIDC. No dedicated Invidious API key is required in the browser.

For adaptive playback in a source build, use the reviewed, tracked dash.js
bundle in `internal/api/web/youtube_assets/`. See [DASH](youtube-web-dash.md)
for vendoring instructions. Do not fetch dependencies during container runtime.
Without the bundle, compatible progressive MP4 remains available.

## Network and security

Keep the configured Invidious upstream private and reachable by Directfin.
The normal `/browse/youtube/` routes require the Directfin Web session and
permissions; no anonymous reverse-proxy exception is needed. When using Cast,
retain only the existing scoped `/browse/cast-receiver/` receiver exception
on the configured Cast origin. Receivers require resource-bound, expiring grants,
not a Web cookie. The normal Cast controller is authenticated. Use trusted TLS
origins and redact query strings from reverse-proxy and access logs, including
Cast grants and encrypted media tokens. Treat them as temporary credentials.

Search, images, captions, manifest generation and streaming use validated IDs
and the configured upstream, not browser-supplied destination URLs. SponsorBlock
is a separate trusted, administrator-configured service with hash-prefix lookups;
there is no automatic public-server fallback. Authorization is rechecked for
subsequent media requests; already-open streams may continue after revocation.

## Use and limitations

- Open `/browse/youtube/`. Latest uploads is the default when account features
  are enabled; use Search, Subscriptions, History and Playlists to browse.
- Supported static DASH uses AVC or AV1 MP4 video and AAC audio. Quality and
  4K availability depend on upstream formats and browser/device support.
  Progressive MP4 (typically 360p/720p) is a fallback where offered.
- The gear menu includes quality, codec, captions, and optional SponsorBlock.
  Fullscreen controls hide during inactivity. Native controls are a fallback
  where custom controls are unavailable.
- History records watched video IDs and compatible clients share remote-video
  resume positions. Subscriptions, private playlists and the dedicated Watch
  Later collection share the existing account store; refresh clients to see
  changes. Feeds are bounded and can be partial. Local-music records are not
  exposed in the YouTube Web views. Mixed playlist deletion and remote-only native reorder operations are protected.
- Captions support available languages and Companion recovery. Upstream styles
  and positions are not preserved. SponsorBlock preferences are browser-local,
  not account-synced; default auto-skip categories are Sponsor, Self-promotion,
  Interaction reminder and Non-music section.
- Cast requires existing Cast configuration, a compatible receiver and an
  available progressive stream. DASH-only videos cannot be cast in this release.
  Cast-side captions, SponsorBlock, resume handoff and watched-state reporting
  are not implemented. No live/HLS, WebM/VP9 guarantee or transcoding.

## Feature reference

[Playback](youtube-web-playback.md) · [DASH](youtube-web-dash.md) ·
[History](youtube-web-history.md) · [Subscriptions](youtube-web-subscriptions.md) ·
[Playlists](youtube-web-playlists.md) · [Captions](youtube-web-captions.md) ·
[SponsorBlock](youtube-web-sponsorblock.md) · [Cast](youtube-web-cast.md) ·
[Resume](youtube-web-progress.md) · [Watch Later](youtube-web-watch-later.md).
These development-phase notes describe individual increments; this overview
and the release notes supersede earlier statements of planned features.

## Validate before production

Run Go tests, race detector, vet, the SponsorBlock, resume and Watch Later JavaScript tests,
and CI/security checks. Exercise anonymous/denied access, cross-account token substitution,
CSRF, revocation, upstream failure, DASH/MP4 seeking, captions, shared account
state and physical Cast playback. Inspect browser and receiver traffic to
confirm private upstream URLs are not contacted directly. See
[release engineering](releasing.md) for image and artifact verification.
