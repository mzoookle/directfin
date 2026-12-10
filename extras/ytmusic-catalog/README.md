# Independent Directfin catalog reference service

This is an optional, standalone, metadata-only HTTP adapter for `ytmusicapi`. It is not required by Directfin and does not provide audio or accept Google credentials. The example Compose file includes an opt-in `ytmusic` profile; independent deployments remain supported. Deploy it on a private network reachable only by trusted clients. It uses an unofficial upstream API; availability and accuracy are not guaranteed. Invidious remains responsible for authorization-compatible audio delivery.

After publication, use the matching `ghcr.io/mzoookle/directfin-ytmusic-catalog:1.2.0` image (or exact matching release/digest). Alternatively build it separately from this directory:

```sh
docker build -f Containerfile -t directfin-ytmusic-catalog:local .
```

Identify the existing Docker network used by your Directfin container (`docker inspect directfin --format '{{json .NetworkSettings.Networks}}'`). Substitute that network in the next command. No host port needs to be published:

```sh
docker run -d --name ytmusic-catalog --restart unless-stopped \
  --network YOUR_DIRECTFIN_NETWORK directfin-ytmusic-catalog:local
```

For Incus/Buildah, build the Containerfile with your normal tooling and attach the catalog container to a trusted network reachable by Directfin. The service listens on TCP 8080. Configure `DIRECTFIN_YTMUSIC_API_URL=http://ytmusic-catalog:8080` in Directfin, adjusting hostname to your actual network. Recreate Directfin. Removing the URL disables catalog integration; no other changes are required. Keep the service off public ingress; use a private network or trusted TLS proxy. This reference service has no inbound authentication.

Contract: `GET /v1/search?q=...&limit=30` returns `{"songs":[{"videoId":"abcdefghijk","title":"Song","artist":"Artist","album":"Album","durationSeconds":120}]}`. `GET /healthz` checks only the process, not the upstream. It accepts a maximum 200-byte query and 30 songs, filters unavailable/malformed entries, limits active connections to eight, and returns a sanitized error for upstream failures. Logs do not include queries. Directfin has its own request deadline and fallback.

Test locally with `python -m unittest -v` (mocked upstream; no Google credentials needed). Release CI builds the actual sidecar container, runs mock tests and checks installed Python dependency consistency. Maintainers separately scan both published architectures for OS and Python package vulnerabilities. Run a real search on your private network using `curlimages/curl` or any HTTP client. The actual ytmusicapi dependency installation, image build and upstream search must be verified in your environment. Review and update the base image and dependencies before publishing or production deployment. The service is not a hardened public web server.

### Artist and album contract

All endpoints are metadata-only JSON GET requests with the same private-network requirement. Search parameters remain `q` (1–200 UTF-8 bytes) and `limit` (1–30). IDs below are examples of the permitted formats, not live catalog IDs.

- `/v1/artists?q=Artist&limit=30`: `{"artists":[{"id":"UCabcdefghijklmnopqrstuv","name":"Artist"}]}`.
- `/v1/albums?q=Artist&limit=30`: `{"albums":[{"id":"MPREb_example123","title":"Album","artist":"Artist","artistId":"UCabcdefghijklmnopqrstuv","year":2001,"trackCount":12}]}`.
- `/v1/artist?id=UCabcdefghijklmnopqrstuv`: `{ "artist": { ...artist fields... }, "albums": [ ...album objects... ] }`. Up to 100 releases including singles; initial results are retained if full expansion fails.
- `/v1/album?id=MPREb_example123`: `{ "album": { ...album fields... }, "songs": [ ...song objects... ] }`. Each song has a 1-based `trackNumber` (original position), and may include `artistId` and `albumId`. Song search also returns these optional IDs. Maximum 100 original track positions; unavailable tracks omitted. No playback URLs are passed to Directfin. Artist, album and song objects may include an optional `artworkUrl` selected from upstream thumbnails (HTTPS image CDN allowlist only). Directfin validates and proxies these itself; the sidecar does not download or serve image bodies. Missing or unrecognized artwork is omitted.

When Directfin uses Docker host networking, publish the bridge-networked sidecar on loopback only (`-p 127.0.0.1:8080:8080`), and configure `DIRECTFIN_YTMUSIC_API_URL=http://127.0.0.1:8080`. Otherwise use the shared bridge network and service hostname without publishing a port.

### Song radio contract

`GET /v1/radio?id=abcdefghijk&limit=30` returns the same `{"songs":[...]}` envelope as search, preserving the order of recommendations from `get_watch_playlist(videoId=..., radio=True)`. The ID is a raw 11-character video ID; limit is 1–30. The seed, duplicate IDs, unavailable rows and malformed tracks are omitted. Watch playlist `length` strings are converted to seconds, and optional artwork uses the same allowlist. No audio, playlist mutations or account authentication are involved. Upstream availability is not guaranteed; a failed request returns a sanitized 502.

### Radio recording refinement

The reference sidecar prefers matching album-backed song results over music-video recommendations. It removes only recognized presentation labels for comparison, requires matching title and artist, a duration difference of at most three seconds, and compatible known artist/album IDs and album names. Ambiguous matches are kept as originally returned unless an exact song/video counterpart or original ID disambiguates them. At most eight additional song searches are attempted per mix, with eight outstanding enrichment workers globally and a three-second wait budget. Each worker uses an independent HTTP session; late, failed, or uncertain lookups leave original tracks in place. Successful substitutions retain recommendation position, use the matched song ID and its catalog artwork, and are deduplicated against the seed and other results. Unrefined tracks can still have video thumbnails. Logs report attempted/refined/returned counts without IDs or queries. The Directfin radio request budget is nine seconds, within an overall fourteen-second budget including local seed resolution. No API contract, configuration or playback-path changes are needed. Rebuild both services.

### Lyrics

`GET /v1/lyrics?id=abcdefghijk` returns `{ "synced": true, "lines": [{"start": 0, "value": "Original example line"}], "source": "Provider attribution" }`. `start` is track-relative milliseconds and is omitted from plain text lines. An unavailable lyric returns `{ "synced": false, "lines": [] }`. The reference adapter uses `get_watch_playlist` and `get_lyrics` with timestamps where available, without writing lyrics to disk. Rebuild the sidecar to enable the endpoint.
