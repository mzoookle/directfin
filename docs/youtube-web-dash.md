# YouTube Web — Phase 2b (adaptive MP4 DASH)

Apply after Phase 2a. Before compiling, run `sh scripts/vendor-dashjs.sh` on a
trusted build workstation with npm. Review and commit the pinned dash.js 5.3.0
UMD distribution and its license in `internal/api/web/youtube_assets/` so CI and
container builds embed the same reviewed bytes. The ordinary Go build can still
run without the bundle, but only progressive MP4 playback will be offered.
No runtime npm, CDN, additional service, port, secret, or migration is required.

The watch page prefers adaptive playback when the metadata supplies supported
MP4 video (AVC or AV1) and AAC audio with valid init/index byte ranges. Directfin
constructs a static SegmentBase MPD itself, using only fixed-origin media URLs
sealed into existing account-bound Web grants. It never relays upstream XML.
The manifest and each audio/video byte-range request require the current Web
session and YouTube permission; recheck before disclosure. External Videre
playback is unchanged. CSP permits same-origin script/connection and blob media
for Media Source Extensions, not external browser endpoints. Media requests
share the existing bounded eight-slot upstream budget. There is no transcoding.

Use Auto or select an available quality within a video codec family; select the
format when more than one compatible family is exposed by dash.js. 1080p/4K
require corresponding MP4 formats and browser/device codec support. WebM/VP9,
HDR guarantees, live/HLS, account history, captions, SponsorBlock and Cast remain
out of scope. Use the MP4 fallback button if present; adaptive-only videos have
no progressive fallback. Reload on expired grants or an upstream error.

During fullscreen playback the gear and fullscreen buttons hide after three
seconds of inactivity. Pointer, touch or keyboard activity reveals them.
They stay visible while paused or seeking, or while the settings menu is open.
The browser controls its native media controls independently.

Validate real playback in your browsers, seeking, bitrate changes, unavailable
formats, simultaneous audio/video requests, 1080p/4K where offered, cross-account
media grants, revocation and existing Videre/local playback. Run Go tests, race,
vet and build. Inspect Network to confirm all requests stay on Directfin.
