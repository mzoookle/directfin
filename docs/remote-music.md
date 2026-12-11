# Optional hybrid music

For v1.3.0 multiuser mode, see the [multiuser guide](multiuser.md) for credentials, independent local/remote music permissions and the dedicated Cast receiver prefix. The legacy examples below use single-user authentication.

Directfin can optionally supplement local Subsonic and built-in browser song search results using an existing Invidious instance. Disabled by default; no extra service is required; no database, transcoder or permanent audio downloads are introduced. Video adapters, DLNA, library indexes and scan counts remain local-only. The optional catalog adds artist and album search and on-demand browsing. Without the optional catalog, discovery uses general YouTube video search; an optional external song catalog can improve metadata and discovery. Only stream content you are authorized to access; unavailable, paid, premium-marked, live and upcoming results are excluded where upstream metadata identifies them.

## Configuration

Keep the normal Subsonic authentication and music mount. Set these environment variables in the Directfin container:

```dotenv
DIRECTFIN_API_SUBSONIC=true
DIRECTFIN_REMOTE_MUSIC_ENABLED=true
DIRECTFIN_INVIDIOUS_URL=https://invidious.example.net
DIRECTFIN_REMOTE_MUSIC_SEARCH_MODE=combined
```

- `DIRECTFIN_REMOTE_MUSIC_ENABLED`: false by default. When true, requires Subsonic and a valid HTTP(S) origin without credentials, path, query or fragment. Prefer HTTPS, or use a trusted internal service network.
- `DIRECTFIN_REMOTE_MUSIC_SEARCH_MODE`: `combined` (local song results first, remote results fill remaining slots) or `fallback` (remote results only if there are no local song matches). Disable the feature entirely to return to local-only behavior.
- Search adds `music` to the query and asks Invidious for videos. A maximum of 30 remote results per query are considered; remote results are not persisted or included in the local library indexes. Conservative matching normalizes case, whitespace, common dash/quote variants, the ` - Topic` artist suffix, and recognized presentation labels such as `(Official Audio)`. It recognizes a title prefix matching the author, while preserving version labels such as live and remix. Matching local tracks are preferred; artist/title queries can span metadata fields. General video search may still return non-music or duplicate recordings; remote paging is best effort, not a snapshot.
- Audio is resolved fresh on each playback or `getSong` call. Remote playback supports only upstream audio-only AAC/M4A (MP4 container) from the configured origin's `/videoplayback` or `/companion/videoplayback` routes. A remote search hit is not a guarantee that a playable format is available. Other codecs, DASH assembly, transcoding, remote downloading and automatic queue replenishment are out of scope.
- Directfin proxies audio through the existing authenticated `/rest/stream` endpoint and signed `/browse/audio/` links in the built-in browser. It forwards a single byte range and the upstream range response; seek support depends on the upstream stream. Directfin does not forward client credentials or cookies upstream, or expose upstream signed stream URLs to clients. Metadata and thumbnails are limited to 2 MiB per response. Separate pools allow eight concurrent audio responses and eight metadata operations; time budgets vary by operation. Audio is streamed without buffering entire tracks. Upstream redirects are rejected. A remote outage leaves local search and local playback usable.

## Verify Invidious before enabling

Use the same configured origin that Directfin will reach, with no browser login. Verify `/api/v1/search`, `/api/v1/videos/<videoId>?local=true`, `/vi/<videoId>/mqdefault.jpg`, and the actual same-origin playback path returned by the API. The existing reverse proxy policy must allow the requests from Directfin; do not expose the internal Companion API or administrative routes. A response that redirects to a login page is not playable. If the instance emits separate-origin CDN or Companion URLs rather than the permitted same-origin proxy URLs, this implementation deliberately refuses them. Inspect sanitized status codes, not signed URLs. A private service-to-service route is preferable where practical.

## Acceptance test

1. Deploy a separate test instance using the matching release (or keep the prior image available). Keep ARVIO pointed at the existing Subsonic endpoint until ready to test. Verify local MP3/FLAC search, artwork, playback and seek with remote music disabled.
2. Enable the settings above and restart Directfin. Search for a song you own and a different song not in your library. Search for an artist with both local and remote results. Local matches should appear first; with the catalog enabled, artists and albums include remote results.
3. Inspect the authenticated Subsonic `search3` response (`f=json`) for a song with an ID beginning `yt:`. `getSong`, `getCoverArt` and `stream` should accept the same ID. Check the artwork and playback on Android and Web, seek within the track, and queue one local and one remote track. Remote tracks should not need an extra ARVIO music server.
4. Stop the Invidious service briefly and verify local search and playback continue. Restore it and repeat remote search. Disable remote music and verify remote IDs no longer resolve. Do not clear or change local files.
5. Test a real known authorized audio track and record whether the upstream serves an audio-only MP4 stream and honors ranges. A 502 from `stream` indicates that the configured instance did not provide a usable approved audio response (or was busy). The server intentionally does not fall back to a separate extraction service.

Full integration testing requires a running instance and the real clients. Mock tests cover search filtering/deduplication, metadata resolution, range forwarding, credential isolation, unsafe URLs, redirects and HTML artwork rejection.

## Troubleshooting

Set `DIRECTFIN_DEBUG=true` and recreate the container. Startup logs show whether the Invidious provider was initialized. Search logs show whether a request was selected or skipped, the upstream HTTP status or a fixed transport-error category, and received/accepted result counts. No search strings, URLs, credentials or raw transport errors are logged. For Docker, a disposable curl container sharing Directfin's network namespace can test upstream reachability; its CA store may differ from Directfin's. Do not disable TLS verification.

## Built-in browser

Enable `DIRECTFIN_API_WEB=true` with the usual Web credentials and token secret. Use Music search or global search with All/Music scope. Remote song cards follow local results, show Invidious stream, and use authenticated artwork and signed audio links; no remote URL is exposed. Fallback mode skips remote search when local songs match. With remote music enabled, the Up next queue holds up to 100 tracks on the current page only; navigation or reload clears it. Use Add to queue and Play next; the next queued track plays when audio ends. Local and remote single-track casting use the existing optional Cast controller and scoped signed audio/artwork URLs. Remote casting requires receiver access to the configured Directfin origin and compatible AAC/M4A playback; no Invidious URL is exposed to the receiver. Full album and queue casting are not supported. Local and remote single-track casting passed maintainer hardware tests; receiver codec support still varies. No persistent queue or playlists are added. Catalog tracks display their metadata source separately from the Invidious playback source.

For scratch images, include a real CA bundle copied from the build stage (dereference any symlink and verify the bundle is nonempty). Invidious behind HTTPS should advertise the public hostname and external port, typically `external_port: 443` with `https_only: true`, while keeping the internal listener on 3000. Allow the exact required proxy paths for trusted Directfin clients; `/videoplayback` and `/companion/videoplayback` are distinct paths. Keep administrator routes protected. Do not disable TLS or allow arbitrary redirects.

## Optional YouTube Music catalog

Set `DIRECTFIN_YTMUSIC_API_URL` to a trusted HTTP(S) origin (no credentials, path, query or fragment). The optional service implements `GET /v1/search?q=...&limit=30` returning `{ "songs": [{ "videoId": "abcdefghijk", "title": "Song", "artist": "Artist", "album": "Album", "durationSeconds": 120 }] }`. The metadata-only reference implementation is in `extras/ytmusic-catalog`. The example Compose profile `ytmusic` is opt-in: set `DIRECTFIN_YTMUSIC_API_URL=http://ytmusic-catalog:8080` in `.env`, then run `docker compose --profile ytmusic up -d`. Use matching Directfin and catalog release images (see deployment steps below). By default no port is published for the catalog; keep it private because it has no inbound authentication. For existing external services, set the URL and omit the profile. With Compose host networking, service-name DNS is unavailable to Directfin. For the bridge-networked sidecar, uncomment its loopback-only port mapping (`127.0.0.1:8080:8080`) and set `DIRECTFIN_YTMUSIC_API_URL=http://127.0.0.1:8080` in Directfin. Do not publish the unauthenticated catalog on all interfaces.

Catalog search has a four-second budget within a ten-second remote search budget. Unavailable or empty catalog results fall back to Invidious search. Metadata is cached in memory for up to 15 minutes (256 entries), not persisted. Stable IDs, local-first matching and validated Invidious audio delivery remain unchanged. Catalog results do not establish playback availability or authorization; fresh playback metadata is still validated. Remote artist and album artwork is supported when the catalog returns a permitted thumbnail; track artwork falls back to the existing Invidious thumbnail. Remove the URL to disable the catalog. Test catalog search, playback, and fallback by stopping the optional service.

## Artist and album discovery

Rebuild both Directfin and the reference catalog when upgrading from song-only catalog support. No new environment variables are required. The optional catalog adds `GET /v1/artists` and `/v1/albums` (same `q` and `limit` parameters as `/v1/search`), and `GET /v1/artist?id=...` and `/v1/album?id=...`. See the reference service README for response shapes. External services implementing only `/v1/search` retain song search and playback; unavailable discovery endpoints add no remote artists or albums. The three search categories retain their own local-first paging and fallback decisions. Invidious remains the fallback song catalog, not the artist/album catalog.

- `search3` and `search2` include bounded remote artist and album results. Remote IDs use `ytartist:UC...` and `ytalbum:MPREb_...`, while audio still uses `yt:<videoId>`. `getArtist`, `getAlbum` and `getMusicDirectory` can resolve those IDs without prior searches. Local library indexes and existing IDs are unchanged.
- Remote artist pages include matching local artist releases first and then catalog releases. In combined mode, a local artist page is enriched when one exact normalized name matches the catalog. Same-name remote editions are retained because the local copy may be incomplete; name matching cannot establish artist identity definitively. Up to 100 releases (including singles) are shown; expansion may be partial if the upstream fails.
- Remote album pages show up to 100 available tracks in catalog order, excluding unavailable/malformed tracks. A local recording is substituted only when title, artist, album, known year and duration (within three seconds) agree. Ambiguous versions are left remote. The playable local track ID and path remain unchanged; no library records are written. Remote album and artist cards use catalog artwork when available; album details without artwork can reference a track's thumbnail.
- In the built-in browser, use Music search or global search (All/Music) to discover up to 10 remote artists, 15 remote albums and 30 remote songs per query. Artist and album cards are clickable, labeled YouTube Music catalog, and remote song cards distinguish catalog from playback source. On a remote album page, use Add album to queue, then Play next. The queue is page-local, limited to 100 tracks, and follows catalog ordering. Single-track remote casting is supported; whole-queue casting remains unsupported.
- Verify remote artist/album results, browse an artist, open an album containing a matching local track, inspect local/remote IDs, and play a mixed album queue in Web and ARVIO. Verify local-only functionality when the optional catalog is down. Actual client support and upstream catalog availability require live testing.

## Catalog artwork

Rebuild both containers to enable artwork; no new environment variables or Pomerium routes are needed. Catalog song, artist and album responses may include an optional `artworkUrl` from the upstream thumbnail metadata. Directfin validates the exact HTTPS image CDN hostname (supported `lh3`–`lh6.googleusercontent.com`, `yt3.ggpht.com`, and `yt3.googleusercontent.com`), uses its existing verified TLS client, rejects redirects and non-image bodies, and never sends client credentials to the CDN. Directfin itself needs outbound HTTPS to these image hosts. Only JPEG, PNG and WebP responses up to 2 MiB are accepted; image requests use existing authenticated artwork endpoints, not client-supplied URLs.

Artwork references are held in memory for 15 minutes (at most 1,024); successful image bodies are cached for five minutes (at most 64 entries and 8 MiB total). No image files or database are created. Remote album tracks prefer the album cover; catalog song search uses its supplied thumbnail. If catalog track art is missing or fails, Directfin uses the existing Invidious track thumbnail. Remote artists and albums with no usable image remain browsable without artwork. A catalog that does not supply `artworkUrl` retains the previous behavior. Local artwork is unchanged. The logs identify CDN requests with `operation=catalog_artwork` without exposing URLs.

## Song radio and related tracks

With the optional catalog enabled, choose Radio on a music track in the built-in browser. The radio page shows up to 30 recommendations in upstream order, excluding the seed and duplicate recordings. Choose Start radio to replace the current page-local queue and play the first recommendation; playback advances on track end. This is a finite batch, not an automatically replenished or persistent playlist. To generate another mix, choose Radio on another track or reload the radio page. Remote tracks still use validated Invidious playback and the existing artwork paths. Local matching uses title, artist, album and duration (within three seconds); uncertain matches remain remote. A local seed must resolve to a unique matching catalog recording; otherwise radio is unavailable. Explicit radio requests work in both search modes; ordinary search behavior is unchanged.

The authenticated Subsonic endpoints `getSimilarSongs` and `getSimilarSongs2` return the same ordered recommendations for song IDs (local or `yt:`), using local playable IDs where matched. `count` defaults to 20 and is capped at 30. Artist/album seeds are not implemented in this initial song-radio feature; unsupported seeds, disabled catalogs and upstream failures return an empty list. Client-specific radio UI support varies. No ARVIO changes are required to the server API, but a client must call the endpoint to expose it. Rebuild Directfin and the sidecar together; external catalog implementations can add `GET /v1/radio?id=<videoId>&limit=30` with the same song response envelope as search. Old sidecars continue to support existing features; radio is unavailable. No new environment variables or routes are needed. Debug logs identify `catalog_radio` and report accepted counts without logging seed IDs or signed URLs.

### Radio recording refinement

The reference sidecar prefers matching album-backed song results over music-video recommendations. It removes only recognized presentation labels for comparison, requires matching title and artist, a duration difference of at most three seconds, and compatible known artist/album IDs and album names. Ambiguous matches are kept as originally returned unless an exact song/video counterpart or original ID disambiguates them. At most eight additional song searches are attempted per mix, with eight outstanding enrichment workers globally and a three-second wait budget. Each worker uses an independent HTTP session; late, failed, or uncertain lookups leave original tracks in place. Successful substitutions retain recommendation position, use the matched song ID and its catalog artwork, and are deduplicated against the seed and other results. Unrefined tracks can still have video thumbnails. Logs report attempted/refined/returned counts without IDs or queries. The Directfin radio request budget is nine seconds, within an overall fourteen-second budget including local seed resolution. No API contract, configuration or playback-path changes are needed. Rebuild both services.

## Lyrics

Lyrics are loaded on demand. For indexed local songs, Directfin first reads a UTF-8 `.lrc` file beside the audio file with the same physical basename (e.g. `01 - Song.mp3` and `01 - Song.lrc`). Uppercase `.LRC` and full audio filename plus `.lrc` or `.LRC` are also supported. Standard line timestamps, multiple timestamps per line and `[offset:...]` are supported. Plain text is accepted in a `.lrc` file too. Next, Directfin checks basic ID3v2.3/v2.4 USLT (MP3, uncompressed tags without unsynchronization or extended headers) and native FLAC Vorbis `LYRICS`, `UNSYNCEDLYRICS` and `SYNCEDLYRICS` comments. Embedded text containing LRC timestamps is treated as synchronized. Other embedded formats (including MP4/M4A and ID3 SYLT) are not supported in this initial implementation. Local lyrics do not require the remote provider and always take priority. If neither local source provides lyrics, an explicit lyrics request can use the optional catalog in either search mode. Directfin attempts a unique conservative song match using title, artist, compatible album metadata when known, and duration (within three seconds), then requests the matching catalog lyrics. Ambiguous or unmatched recordings return no lyrics. Remote timings may differ slightly from the local recording. This sends artist/title metadata to the configured catalog and may result in upstream searches. The combined lookup and lyrics request has a twelve-second budget. Disabling the catalog disables this fallback. No local audio is uploaded or replaced, no files are written, and no background lyrics scan is performed. No rescan is necessary. Files must be readable by Directfin; symlinked `.lrc` files are skipped.

Remote tracks request `GET /v1/lyrics?id=<videoId>` from the optional catalog. The reference sidecar resolves the lyrics browse ID from the watch playlist, requests timed lyrics when offered, and falls back to plain lyrics. Providers may return no lyrics; no independent scraping or account setup is required. No lyrics are stored persistently or logged. Requests are bounded (128 KiB text, 2,000 lines, eight seconds for the remote call; local embedded metadata scan limited to 2 MiB). Use only lyrics you are authorized to access. Rebuild both services; old sidecars return no remote lyrics. No additional environment variables or reverse proxy routes are needed.

In the built-in browser, start an audio track and expand Lyrics under the player. Timed lines highlight as playback progresses and can be clicked to seek. The panel updates on queue advancement; plain text is shown without invented timestamps. Subsonic clients can use `getLyrics` (artist/title, exact unique match, plain text) or `getLyricsBySongId` (local or remote ID, structured lines with millisecond starts when available). `getOpenSubsonicExtensions` advertises `songLyrics` version 1. Missing lyrics return an empty response rather than interrupting playback. Client support varies. Enhanced word-level lyrics are not implemented.

## Deploy matching release images

After v1.2.0 has been published, copy `compose.example.yaml` to `compose.yaml` and `.env.example` to `.env` from that release. Configure normal credentials, mounts and the Invidious origin first. For a reproducible deployment, set:

```dotenv
DIRECTFIN_IMAGE=ghcr.io/mzoookle/directfin:1.2.0
DIRECTFIN_YTMUSIC_IMAGE=ghcr.io/mzoookle/directfin-ytmusic-catalog:1.2.0
DIRECTFIN_API_SUBSONIC=true
DIRECTFIN_API_WEB=true
DIRECTFIN_REMOTE_MUSIC_ENABLED=true
DIRECTFIN_INVIDIOUS_URL=https://invidious.example.net
DIRECTFIN_REMOTE_MUSIC_SEARCH_MODE=combined
DIRECTFIN_YTMUSIC_API_URL=http://ytmusic-catalog:8080
```

### Shared bridge network (default)

```sh
docker compose --profile ytmusic pull
docker compose --profile ytmusic up -d
```

No catalog host port is required. The sidecar is optional: omit the profile and leave the catalog URL unset for Invidious-only discovery. Disable remote music entirely for local-only operation; stop the sidecar separately if it is no longer needed. For an independently managed catalog, omit the profile and configure a trusted reachable origin instead. The sidecar is not an Invidious replacement.

### Directfin host networking (e.g. DLNA)

Remove Directfin's `ports` block and add `network_mode: host` to that service. Keep the sidecar on the bridge network; uncomment only its `127.0.0.1:8080:8080` mapping and set `DIRECTFIN_YTMUSIC_API_URL=http://127.0.0.1:8080`. Recreate both services with the profile. Do not publish port 8080 on all interfaces. A bridge-networked Directfin cannot use its own loopback address to reach a separate sidecar. In Incus, use the private service address reachable from Directfin's instance, not Docker-specific DNS assumptions.

### Build from source / external catalog

From the matching source checkout:

```sh
docker build -f Containerfile -t directfin:local .
docker build -f extras/ytmusic-catalog/Containerfile -t directfin-ytmusic-catalog:local extras/ytmusic-catalog
```

Set `DIRECTFIN_IMAGE=directfin:local` and `DIRECTFIN_YTMUSIC_IMAGE=directfin-ytmusic-catalog:local`; then start the profile without pulling. Buildah can use the same Containerfile and context. The [catalog contract](../extras/ytmusic-catalog/README.md) is available for independently managed compatible HTTP services.

## Troubleshooting quick reference

| Symptom | Check |
|---|---|
| Catalog initialized but general video titles appear | Initialization is not a connectivity test. Look for `catalog_search` status 200 **and** `remote music search complete` with source `ytmusicapi`. `unavailable_or_empty` triggers Invidious fallback. |
| Catalog DNS or immediate network failure | Verify both containers share a bridge network, or use the loopback mapping with Directfin host networking. `docker compose port ytmusic-catalog 8080` should report the loopback mapping only in the host-network setup. |
| Catalog health OK, search fails | Health checks only the HTTP process. Test a real search inside the sidecar; upstream availability can change. |
| Invidious TLS failure | Check the real CA bundle and certificate chain; never disable TLS verification. |
| Invidious metadata OK but stream fails | Check advertised origin and port, permitted playback path, supported AAC/M4A and HTTP status. Login redirects or other-origin URLs are rejected. |
| Missing local lyrics | Include the physical track-number prefix and exact case; verify the sidecar file is visible/readable beside the audio in the mounted volume. No rescan needed. |
| Missing catalog artwork | Check `catalog_artwork` status and outbound HTTPS; a missing/unsupported URL may fall back to a video thumbnail or no image. |
| Cast playback fails | Use a secure sender origin (localhost or trusted HTTPS), a receiver-reachable Directfin origin, compatible codec, and the appropriate [Cast path exceptions](configuration.md#cast) for the selected account mode. |

```sh
docker compose logs --since 5m directfin | grep -E 'catalog|search complete|local music lyrics'
docker compose exec -T ytmusic-catalog python -c 'import urllib.request; print(urllib.request.urlopen("http://127.0.0.1:8080/v1/search?q=example&limit=3", timeout=20).read().decode())'
```

## Privacy, limitations and resource usage

Remote discovery and local recording matching transmit song/artist/album metadata to configured providers. Remote artwork may contact approved Google image CDN hosts. Local audio, account credentials and signed Directfin grants are not sent to these services. Keep providers trusted and private where possible; use only authorized content. No persistent remote catalog, audio or lyrics are stored. Remote IDs are not enumerated by local library synchronization, and availability may change upstream. Do not expect a full streaming-service API or unlimited catalog pagination.

Eight simultaneous remote audio responses and eight metadata operations are supported independently. Song metadata: 256 entries / 15 minutes. Artwork references: 1,024 / 15 minutes; image payloads: 64 entries, 8 MiB total, 2 MiB each, five minutes. The Python service has eight request slots and bounded radio enrichment; these are not whole-process memory limits. Monitor container CPU/RSS and enforce suitable deployment limits. No remote download, transcoding, persistent playlists, artist/album-seeded radio, or whole-queue Cast. See [security policy](../SECURITY.md) and [release audit](remote-music-audit.md).
