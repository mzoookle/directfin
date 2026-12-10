# Multiuser music playback (Phase 5c)

Phase 5c supersedes the [authentication preview](multiuser-music-preview.md).
The multiuser Subsonic/OpenSubsonic HTTP adapter now serves the existing
read-only music commands after checking the individual credential on each
request. No new database migration (schema 6), key or required service.
The legacy single-user adapter retains its existing authentication behavior.

## Local music

Keep the existing multiuser and web authentication configuration, and set:

```yaml
DIRECTFIN_API_WEB: "true"
DIRECTFIN_API_SUBSONIC: "true"
DIRECTFIN_SUBSONIC_ENCRYPTION_KEY: "<existing independent key>"
DIRECTFIN_MUSIC: /media/music
DIRECTFIN_REMOTE_MUSIC_ENABLED: "false"
DIRECTFIN_API_CAST: "false"
DIRECTFIN_API_PLEX: "false"
DIRECTFIN_API_DLNA: "false"
```

Keep the same encryption key as Phase 5b.2. Mount your music read-only. Generate
an individual app password or API key in `/browse/auth/music`. Configure ARVIO
or another compatible client with the server origin (not the `/rest` suffix),
Directfin username and app password, or API key alone where supported. These
are not the Jellyfin/Emby credentials or Keycloak password. Use HTTPS in
production; HTTP development is still explicitly opt-in.

Available operations include artist/album/track browsing, search, artwork,
local lyrics, range streaming, local downloads, scan status and the existing
read-only compatibility endpoints. Remote downloads are not supported.
Playlist writes, favorites, saved queues, history, user mutations and other
state-changing music commands remain unsupported (scrobble is a no-op).
The library is shared among enabled accounts; per-library restrictions have
not been implemented yet. The web browser remains video-only until Phase 5d.

## Optional remote music

After local playback validation, use the existing provider settings:

```yaml
DIRECTFIN_REMOTE_MUSIC_ENABLED: "true"
DIRECTFIN_INVIDIOUS_URL: http://invidious:3000
DIRECTFIN_REMOTE_MUSIC_SEARCH_MODE: combined
DIRECTFIN_YTMUSIC_API_URL: http://ytmusic:8000
```

Replace the example URLs with the actual operator-configured provider origins.
The catalog sidecar is optional; omit its URL for Invidious-only operation.
`fallback` is also supported. Remote metadata, search, artwork, radio/similar
songs, lyrics and streaming use the same existing shared bounded provider,
not per-account clients. The configured upstream does not receive the
Directfin credential parameters, cookies or authentication headers. Provider
credentials are not managed here. Preserve upstream access restrictions and
redact credential-bearing query strings and form bodies in reverse-proxy logs.

## Authentication and revocation

Only extension discovery is public. All other commands pass the existing
individual credential service. No fallback to the single-user password.
The database authentication slot is released before library or network work;
long streams keep the original request context and use the existing remote
stream limits. Protected responses use private/no-store, including artwork.
Every new stream or range request rechecks the credential. In-progress
responses are not forcibly interrupted by rotation, revocation or disabling.
Administrator member revoke/reset/disable behavior remains unchanged.

## Testing

Run `go test -race -count=1 -v ./internal/api/subsonic ./internal/config ./internal/server ./internal/identity ./internal/api/webauth` with a disposable
`DIRECTFIN_TEST_POSTGRES_URL`. `TestMusicDispatchRequest` checks the request
sanitization and cache policy; `TestMultiuserMusicCommands` covers local and
mock Invidious streams, range requests, and the command boundary. The existing
`TestMultiuserMusicPreviewBolt` and `TestMultiuserMusicPreviewPostgres` now
check authenticated library search and playback, including revocation and
other-account isolation. Run the full Go/race/vet/govulncheck/Node regression
suite. Test real client playback against the actual optional providers after
rebuilding. Verify local playback with remote services unavailable.
