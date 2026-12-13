# Invidious compatibility preview (Phases 1a–1c)

> Historical implementation notes, not current production configuration.
> For multiuser deployment, account permissions and the current feature set,
> see [Invidious deployment](invidious-deployment.md).

This experimental read-only adapter is disabled by default and uses a dedicated
listener. It validates the client's custom key and forwards approved browsing
GET requests to a fixed Invidious upstream. It does not use or expose local
library data, existing account credentials or existing Directfin permissions.
The preview key is a single deployment-wide test credential, not a per-user
credential. Keep the listener on a trusted development network or VPN. Do not
publish it to the Internet. Use HTTPS for any connection carrying the key.

```dotenv
DIRECTFIN_API_INVIDIOUS=true
DIRECTFIN_INVIDIOUS_LISTEN=127.0.0.1:8098
DIRECTFIN_INVIDIOUS_URL=http://invidious:3000
DIRECTFIN_INVIDIOUS_TEST_KEY=<random 32 or more printable characters>
```

The default bind is loopback. To test from a phone, explicitly bind to a trusted
network interface and restrict ingress via firewall/VPN, or use a private TLS
reverse proxy. For container networking, an internal listener and private proxy
may be required. Do not replace existing production Pomerium routes. Generate a
unique key with `openssl rand -hex 32`; never commit it.

Use Videre with the new Directfin listener origin, Protected by Authentik off,
and custom header `X-Directfin-API-Key` set to the generated key. Do not use
Invidious account login during this phase.

Test `/api/v1/stats`, `/api/v1/search?q=example`, search suggestions, channel
browsing, trending/popular (upstream dependent), and thumbnails. Without the key,
requests must return 401. Unlisted routes return 404 after authentication. API
responses use bounded JSON; artwork is limited to known image MIME types. Client
cookies and authorization are not forwarded; upstream redirects are rejected.

The stats response identifies as Invidious for client detection and labels the
version as directfin-preview. It does not imply general Invidious compatibility.
Video details, playback and manifests are optional in Phase 1b (below). Account
APIs, local music mapping, per-user credentials and metrics for this listener
remain unimplemented.
Some artwork or advanced Videre discovery operations may remain unavailable.
Existing Directfin API listeners and remote music settings are unchanged.

## Phase 1b: remote playback

Set `DIRECTFIN_INVIDIOUS_PUBLIC_URL` to the exact origin Videre uses (no path,
query or fragment). Playback remains disabled if this variable is absent; all
Phase 1a behavior is unchanged. For example:

```dotenv
DIRECTFIN_INVIDIOUS_PUBLIC_URL=https://directfin-invidious.example.net
DIRECTFIN_INVIDIOUS_URL=http://invidious:3000
DIRECTFIN_INVIDIOUS_UPSTREAM_PUBLIC_URL=https://invidious.example.net
```

The optional upstream public URL is an explicitly trusted advertised origin
alias, not an additional network destination. All requests go to the configured
`DIRECTFIN_INVIDIOUS_URL`, including `/companion` routes. The upstream must
actually serve those paths. If it does not, use a trusted reverse proxy that
routes both Invidious and Companion paths correctly. Do not change production
routes just to test this adapter. The public URL should use HTTPS on the
private development network/VPN; the listener must still not be exposed to the
Internet. No changes to Videre settings are required except the matching origin.

Video details and DASH manifests require the existing test key. Directfin asks
upstream for local/proxied media and rewrites approved query-style playback
URLs to the configured Directfin origin. A single approved manifest redirect to
the same video ID under `/companion` is supported. The adapter does not follow
arbitrary redirects or contact CDN hosts. Static SegmentBase MPDs with approved
BaseURL values are supported; HLS, live streams, SegmentTemplate/SegmentList,
path-style playback URLs and local music are deferred. Captions and storyboards
are covered in Phase 1c below.
Unsupported stream rows are omitted; an unsupported manifest fails closed.

The new `/videoplayback?df=...` endpoint accepts an encrypted, authenticated,
route-scoped bearer grant with a two-hour maximum validity, subject to upstream
URL expiry. This allows players to fetch byte ranges even when they do not
propagate custom headers to every media request. It is not anonymous access:
only authenticated metadata/manifest requests can mint grants. Treat the full
playback URL as a credential; do not log query strings, share playback links,
or cache these responses in a proxy. Rotating the preview key invalidates prior
grants. The key and client cookies are never forwarded to Invidious. This is not
per-user authorization; the deployment-wide key and preview network boundary
remain in force. Use a randomly generated unique key per deployment.

Media streams support GET and HEAD and a single HTTP byte range. Separate
bounded metadata and media connection pools prevent long playback requests from
occupying the metadata pool; no full video buffering, disk cache or transcoding
is introduced. The preview does not guarantee playback of every upstream codec
or manifest. Reopen a video if its upstream URL or grant has expired.

### Phase 1b validation

- Test authenticated video details and confirm stream URLs point only at the
  Directfin origin. Do not print/share the grant query strings.
- Verify progressive playback and audio, static DASH, seeking and switching
  videos in the stock Videre client. Test mobile first, then TV if available.
- Check unauthenticated metadata/manifest requests return 401; invalid media
  grants return 401; raw upstream playback requests and account paths are blocked.
- Confirm an upstream outage produces a controlled error and existing Directfin
  APIs keep working. Check concurrency with two streams and a search request.

## Phase 1c: captions, artwork and browsing compatibility

No new environment variables. The existing preview key is required on all of
these routes; the existing playback grant endpoint is unchanged. Keep the
listener private and use the same Directfin origin in Videre.

- Caption listings and WebVTT tracks (`/api/v1/captions/<videoId>`), including
  an explicitly addressed `/companion/api/v1/captions/<videoId>` where available.
- Structured transcript listings and transcript bodies (`/api/v1/transcripts/<videoId>`).
- Storyboard listings and static WebVTT sprite cues (`/api/v1/storyboards/<videoId>`),
  plus `/sb/<authority>/<videoId>/<storyboard>/<index>` image requests. Sprite
  URLs in VTT are rewritten to Directfin, preserving their crop fragments.
  Only known sprite paths for the requested video are accepted. Unsupported
  cue formats or foreign origins are rejected. The image request requires the
  preview key, just like thumbnails; compatibility depends on client headers.
- Additional playlist, channel and banner image routes (`/pl_c/`, `/s_p/`,
  `/tvfilm_banner/`, and comma-containing avatar size variants). Absolute artwork
  references on the configured upstream or advertised alias become relative
  paths. Unknown image routes are not proxied.
- `/api/v1/resolveurl` accepts one HTTP(S) URL on an allowlisted YouTube host
  (including youtu.be and music.youtube.com). Other destinations are refused.

Video metadata now retains validated caption and storyboard descriptors for
that video instead of dropping them. All new requests use the fixed upstream,
existing bounded metadata pool and response size limit. Upstream redirects,
HTML login responses, arbitrary paths and account operations remain blocked.
The HTML `/watch` caption fallback is intentionally not exposed. No HLS/live,
template-based DASH, path-style media, or local media support is introduced.

### Phase 1c validation

- Run `go test ./internal/api/invidious/...`, `go test ./...`, `go test -race ./...`,
  `go vet ./...`, and `go build ./cmd/directfin` on the repository checkout.
- In stock Videre, open a video with known captions, select a track, and test
  subtitle playback and the transcript view (when supported by the upstream).
  Try a video with multiple languages and an auto-generated track.
- Verify artist/channel and playlist artwork, and shared YouTube link resolution.
  Storyboards can be tested with authenticated API requests if the client has
  no storyboard UI. An unsupported upstream endpoint is not a client login failure.
- Repeat the successful Phase 1b playback and authentication checks, including
  unauthorized caption, transcript and storyboard requests (401), an unknown
  authenticated route (404), and an invalid playback grant (401).
- Confirm no upstream URLs or secrets appear in rewritten caption/storyboard
  descriptors or sprite cues. Avoid logging full URLs or credentials.

### Phase 1c.1: transcript extraction fallback

If a label-selected structured transcript returns HTTP 500 or 502 without
Retry-After, the adapter tries the same video's canonical caption endpoint
with the original label. Valid WebVTT cues are converted to Invidious transcript
JSON using their original timestamps. The fallback uses the existing metadata
slot, a five-second request deadline, and the existing response size limit.
It never follows redirects or forwards client credentials. Empty or malformed
caption responses leave the original error in place. Transcript listings,
other query shapes, upstream access refusals and rate limits do not trigger
fallback. No HTML watch-page scraping or Companion token generation is added.

### Phase 1c.2: signed Companion caption recovery

If the canonical caption request succeeds with an empty WebVTT body (including
an empty file), the adapter may privately fetch `/watch?v=<videoId>` from its
configured upstream. The limited player-markup scanner accepts only an exact
label-matched caption/subtitle track in `video#player` on the configured upstream
or advertised alias, with the same video ID and exactly one nonempty `check`
parameter. The signed query is retained, with literal spaces/UTF-8 escaped for
HTTP. Requests still use the fixed upstream, not the advertised alias. No client
credentials or HTML are returned or forwarded; `/watch` remains unavailable to
clients. Neither watch nor caption redirects are followed. Ambiguous or invalid
tracks and unusable WebVTT fail recovery. The recovered cues serve both the
canonical caption endpoint and the Phase 1c.1 structured transcript fallback.

Recovery uses the existing metadata slot, bounded responses, and an eight-second
fallback deadline (shared with the canonical request for transcript recovery).
An upstream access refusal, rate limit or non-VTT response is not a trigger.
No new dependencies, token generation or configuration is required. The fixed
upstream must permit Directfin's internal `/watch` and `/companion/api/v1/captions`
requests. Keep the web route protected on the public proxy; use a trusted private
upstream that serves both paths. Never log the signed query or watch-page HTML.
This scanner intentionally supports the current Invidious player markup, not
arbitrary HTML layouts. Live integration requires a real Companion instance.

## Phase 2a: opt-in multiuser authentication (historical; superseded by Phase 2b)

This private preview can now reuse the existing revocable OpenSubsonic API key
from the authenticated web music credentials page. It is intentionally a
shared credential across these two APIs, not a dedicated Invidious key yet.
The feature is opt-in and requires multiuser mode and OpenSubsonic enabled.
Only enabled accounts with **all four** existing library permissions may use
this adapter until a separate remote-video policy is available. No role bypass
is granted. Existing permission defaults still apply; audit all accounts before
switching modes. Keep the listener private during this phase.

```dotenv
DIRECTFIN_INVIDIOUS_AUTH_MODE=multiuser
DIRECTFIN_INVIDIOUS_GRANT_SECRET=<unique random 64 hex characters>
```

Generate the grant secret with `openssl rand -hex 32`. Remove (unset)
`DIRECTFIN_INVIDIOUS_TEST_KEY` rather than leaving a shared-key fallback. The
existing public origin and upstream configuration are unchanged. An unset auth
mode retains the old private preview behavior. The multiuser mode fails startup
if its prerequisites are absent or if a preview key is configured. Switch Videre's
`X-Directfin-API-Key` custom header to the user's existing OpenSubsonic API key
(or generate one in the web profile). Do not use the web password/session token.
Rotating a key affects both APIs. A separate credential lifecycle is deferred.

Every protected request checks current key, enabled state and permissions.
Playback grants use a separate encryption secret and contain the user ID,
account revision and SHA-256 credential digest (never the reusable key).
Every new range/media request revalidates current state and permissions; a
provided API key must match the grant's original credential. Headerless media
requests retain bearer-grant semantics. Rotation, revocation, account disable,
revision change or permission restriction deny subsequent requests; already
open streams are not forcibly terminated. Old preview grants cannot be used in
multiuser mode. Continue to avoid logging signed URLs and headers. No database
migration or new external dependency is required. Account APIs remain blocked.

Run the adapter tests, full Go suite, race detector, vet, and build. Use a
separate test account to verify rotation/revocation and permission restrictions
without breaking other clients. Reopen playback after key rotation. Run the
PostgreSQL integration tests with a disposable test database via
`DIRECTFIN_TEST_POSTGRES_URL` when available.

## Phase 2b: dedicated Invidious credentials and remote video access

Multiuser mode now uses dedicated `dfiv.` API keys, not OpenSubsonic `dfsk.`
keys. The identity schema upgrades automatically to v8 for bbolt and PostgreSQL.
Back up the identity database before upgrading; older binaries cannot open v8.
The existing configuration stays the same, but multiuser Web and a configured
Invidious public origin are now required to issue keys. OpenSubsonic need not be
enabled. Do not change the grant secret or reintroduce the preview key.

In Administration, expand Remote video for a member and enable it explicitly.
All existing and new members default to denied; administrators retain access.
The mixed Invidious API requires both Remote video and Remote music for members,
not local movies, TV or local music. The Remote video permission is separate
from the original four-bit library mask. Changing it increments the member's
revision and invalidates sessions and Invidious credentials. Existing
OpenSubsonic credentials are not changed by Remote video permission edits.

Sign in again if required and open Your account > Invidious > Manage Invidious
credentials (`/browse/auth/invidious`). Generate a key, copy it once, and replace
the value of `X-Directfin-API-Key` in Videre. Never share the key. Rotation or
revocation does not affect OpenSubsonic. The key is stored only as a digest
bound to the current account revision; revision changes (including password
changes, disabling or admin revocation) require a new key. A disabled account
cannot use its old key after re-enabling. All new requests including playback
ranges revalidate key digest, revision and permissions in a single store snapshot.
Existing open streams are not forcibly terminated. No upstream account routes
are enabled. Preview mode remains separate and should not be publicly exposed.

Run all Go tests, race detector and vet, plus the dedicated bbolt and PostgreSQL
credential tests with a disposable database. Check the profile and administration
pages, key isolation, rotation, revocation, mixed permissions, and existing APIs.
