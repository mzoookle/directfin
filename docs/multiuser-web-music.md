# Multiuser web music (Phase 5d)

With multiuser mode, Web and Subsonic enabled, the existing Music navigation,
artist/album/track browser, mixed search, local audio and optional remote
catalog are available in `/browse/`. A valid web session is sufficient; no
music app password or API key is needed. Browser playback links are same-origin
and contain no bearer grants. The existing page-local queue (when remote music
is enabled), radio, and lyrics use the same session. No listening history or
persistent playlists are added. Chromecast and DLNA remain disabled.

Keep the Phase 5c environment and encryption key. No schema migration is needed.
`DIRECTFIN_REMOTE_MUSIC_ENABLED=false` keeps the browser local-only. Both web
and Subsonic use the same provider instance and concurrency limits. Invidious
and the optional catalog service do not receive browser cookies or media
credentials. Proxy `/browse/` and `/rest/` without replacing Directfin's own
authentication; do not cache protected routes or log credential query strings.

Browser logout, account disable, and revision changes reject subsequent audio,
artwork and lyrics requests. Existing in-flight streams are not interrupted.
Rotating an app password or key does not revoke browser sessions. The library
remains shared across enabled users. Existing single-user signed URLs are
unchanged. Test both database backends and real browser playback, seeking,
lyrics, album/radio queues, combined search, and upstream outage behavior.
