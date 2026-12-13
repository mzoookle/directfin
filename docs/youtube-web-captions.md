# YouTube Web captions

The watch page offers a Captions selector in the player gear menu for both
DASH and progressive MP4 videos. Captions start off on each watch page. Choose
an available language or Off. The browser renders native WebVTT text tracks,
including in fullscreen. No new configuration, dependencies or migrations are
needed. Caption formatting and positioning are intentionally not preserved.

Caption listings and selected tracks use the authenticated `/browse/youtube/captions`
route. It accepts only a remote video ID and (for tracks) an exact label, checks
current permissions through the existing browser router and rechecks them after
upstream I/O. All upstream traffic uses the existing bounded Invidious transport.
When a canonical caption response is empty, the existing validated Companion
fallback recovers the signed track server-side. Only plain-text timed cues and
bounded language metadata are exposed, not upstream URLs or signing checks.

An absent or unavailable caption track does not prevent video playback. The
browser may also offer its own caption control; the gear selector is the primary
track-selection interface. Translations, caption styling, and saved caption
preferences are outside this increment.
