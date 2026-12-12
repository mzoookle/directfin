# Invidious compatibility: optional music discovery (Phase 3a.2b)

The adapter can enrich the first page of an explicitly music-oriented search using the same optional ytmusicapi sidecar already used by Directfin's remote music provider. This is a compatibility preview; keep the listener private. Set `DIRECTFIN_YTMUSIC_API_URL` to the private HTTP(S) origin of the existing sidecar (no path, credentials, query or fragment). The existing sidecar `/v1/search` contract is unchanged. No new service, database schema or credential is required.

Videre's music and video searches share the same `/api/v1/search` parameters. Directfin cannot infer the activity from these parameters. Ordinary requests remain untouched. To opt in, set `X-Directfin-Catalog: music` as an additional custom request header on a saved music connection, along with the existing `X-Directfin-API-Key`. Current Videre source permits multiple saved accounts for the same URL and distinct per-activity primary connections. Keep the original account as the video primary, add a music account pointing at the same origin with the extra header, and select it as the music primary. Disable Authentik mode. No second hostname is required by this implementation. Verify that the installed client version supports these account controls.

Only unfiltered first-page `video`, `all`, or unspecified-type search requests are enriched. The upstream search must succeed with a JSON array first; no sidecar request occurs on an upstream refusal. The catalog supplies up to 20 validated real YouTube video IDs, with matching canonical rows preserved (including visibility and uploader information) and deduplicated by exact ID. Additional catalog rows precede the ordinary results, preserving non-duplicate upstream rows. The sidecar is not region-aware; region-specific availability is checked by the existing playback path, not asserted by catalog search. Later pages, explicit sort/date/duration filters, suggestions, trending, and playback routes remain unchanged. Explicit first-page channel and playlist searches have the optional discovery behavior below. Results may overlap between the enriched first page and later upstream pages. This preview does not offer independent catalog pagination.

Song rows include catalog title, artist and optional album metadata in the `musicMetadata` object, and a normal Invidious video thumbnail path. Videre versions may not display every catalog field in search. No raw sidecar artwork URL is forwarded, and no synthetic artist/album or playlist IDs are invented. Artist and album discovery, detail enrichment and artwork proxying are described below. Local tracks and shared provider refactoring are subsequent increments. Actual playback still uses Invidious and the account-bound encrypted grant flow, not the catalog sidecar.

Security: the same Invidious authentication and permission gate runs before any lookup. The catalog header cannot authorize a request. Requests use a fixed operator-configured origin and path; do not forward client keys, cookies, authorization, or other headers. Catalog fetches are capped at 4 seconds, four concurrent operations and 1 MiB per response. Invalid or unavailable sidecar responses fall back to the ordinary Invidious results. No redirect is followed. No new API is exposed to the sidecar.

Example (use your existing private key and URL):

```bash
curl -fsS -G -H "X-Directfin-API-Key: $KEY" \
  -H 'X-Directfin-Catalog: music' \
  --data-urlencode 'q=Daft Punk' --data 'type=video' --data 'page=1' \
  "$BASE/api/v1/search" | jq '.[0:5] | map({videoId,title,author,musicMetadata})'
```

Compare without the catalog header, verify a catalog result plays in Videre, then stop the sidecar in a development deployment and verify ordinary search still works. Existing Subsonic and Web catalog behavior should remain unchanged.

## Artist and album discovery (Phase 3a.2a)

With the same music header, explicit `type=channel` searches prioritize up to 20 validated catalog artist channel IDs. Canonical matching upstream rows are preserved; new rows use real channel IDs, not synthetic Topic labels or verification flags. Videre verifies the actual channel through Invidious, so a catalog hit may still be omitted by the client if the channel lacks music-specific evidence.

Explicit `type=playlist` searches prioritize up to four catalog albums. The sidecar album detail response now includes an optional `playlistId`, sourced only from a valid `audioPlaylistId` returned by YouTube Music. Directfin never treats an `MPREb_` browse ID as a playlist ID. The entire discovery and detail lookup has a four-second context deadline, with at most four detail requests and the existing shared catalog slot limit. Missing or invalid playlist IDs, mismatched album IDs, older sidecars, and failures retain normal Invidious results. Normal playlists are preserved. A catalog album without canonical artwork uses an existing video-thumbnail route where available. Mixed `type=all` searches retain Phase 3a.1 song discovery.

Rebuild the existing ytmusic-catalog sidecar when deploying this patch; the additive `playlistId` field does not change existing Subsonic album IDs. No new environment variable or database migration is required. Artist and album detail pages use the ordinary Invidious routes, with the optional catalog augmentation and limited fallback described below. A catalog hit is not a guarantee of upstream playlist/channel availability.

Test `type=channel` and `type=playlist` with and without the music header. Confirm real channel/playlist IDs, canonical row preservation, and normal playlist visibility. Open the artist and album results in Videre to verify live detail and playback compatibility. A missing `playlistId` in the sidecar `/v1/album?id=MPREb_...` response means the album cannot be represented by the current client contract and should not be synthesized.

## Catalog-backed details and artwork (Phase 3a.2b)

No sidecar rebuild or new environment settings are required after Phase 3a.2a. With the music header, matching artist profiles can receive the sidecar portrait and a `releases` tab when the catalog supplies releases. The first releases page prioritizes up to four resolved album IDs and preserves canonical results and continuation. Artist uploads and later pages remain Invidious-owned. A catalog artist profile is returned on a JSON 404/500/502 only when the matching catalog artist has releases. No Topic or verification badge is fabricated.

Album search and artist release discovery remember up to 32 album mappings (up to 100 validated tracks each, 15-minute TTL). The first playlist page for a remembered real `OLAK5uy_` ID can use the catalog track list if Invidious returns a JSON 404/500/502 without Retry-After. Repeated tracks remain separate occurrences with zero-based positions. Successful canonical playlists keep their track order, membership and visibility; the catalog can supply cover art and missing music labels for matching tracks. Explicitly unlisted canonical playlists are not enriched and their cached mapping is removed. Gateway HTML, redirects, 401/403/429, other errors, and Retry-After do not trigger recovery. The cache is not a persistent ID registry; after a restart or expiration, an album may need to be rediscovered before fallback is possible. No visibility claim is invented for fallback playlist details.

Artwork references use authenticated `/ggpht/dfcatalog_<sha256>` paths. Only validated HTTPS artwork URLs registered from the configured catalog can be requested; only the exact Google image hosts already accepted by the sidecar are permitted, with no credentials, alternate port or redirects. The adapter sends a fresh HTTPS request, validates the image MIME and signature and caps the response at 4 MiB. The shared catalog admission cap and 4-second timeout apply. Up to 512 references are retained for 15 minutes; expired artwork URLs may require rediscovery. No images are persisted or transcoded. Directfin needs outbound HTTPS access to these image hosts; the client does not. Existing video thumbnails remain available; whether square covers appear in every Videre view depends on the client consuming the catalog fields. The art route is covered by the existing `/ggpht/` path pattern. The same Directfin key is required even when the client does not send the catalog preference on image requests.

Test artist search/profile/releases, album search/track listing, playback, and direct authenticated artwork GETs. Test an album after a search with a simulated upstream JSON failure and confirm that a forbidden/rate-limited upstream response does not trigger fallback. Verify regular video searches and normal playlists, sidecar failure, and unauthorized artwork requests. Live Google artwork and Videre rendering require deployment testing.

## Phase 3b.1: shared catalog transport primitives

The Invidious and OpenSubsonic/Web adapters now use `internal/musiccatalog`
for fixed sidecar endpoint construction, bounded metadata response reads and
catalog artwork origin validation. Each caller still owns authentication,
concurrency admission, HTTP transport, timeouts, cache state and presentation.
The Invidious adapter retains its strict JSON MIME check and 1 MiB limit;
OpenSubsonic retains its existing 2 MiB limit and tolerant JSON content type
behavior. The shared endpoint builder accepts only the seven existing catalog
v1 routes. No client-selected origins, credentials or new network routes are
introduced. Artwork validation treats DNS hostnames case-insensitively.

This is a refactor, not a new search feature. Sharing live provider instances,
metadata caches and image cache state is deferred until their lifetimes and
concurrency budgets can be unified explicitly. No sidecar or configuration
change is required.

## Phase 3b.2: process-scoped catalog cache

When both Invidious and OpenSubsonic remote catalog support are enabled, server
startup supplies the same `musiccatalog.Provider` to both adapters (the Web
player already shares the OpenSubsonic remote provider). Exact artist and album
sidecar detail requests are keyed by configured origin, route and entity ID.
A validated matching JSON response is retained for 30 seconds, up to 64 entries
and 4 MiB total. Each adapter still validates the decoded response and applies
its existing byte limit. Search, radio and lyrics are never cached here; failures,
redirects, Retry-After and mismatched detail IDs are not stored. This is an
explicit internal application metadata cache, not an HTTP intermediary cache;
client-facing Cache-Control and the sidecar HTTP no-store header are unchanged.

Validated catalog artwork bytes share a separate cache of at most 64 entries,
8 MiB and five minutes. The existing independent artwork reference checks happen
before each cache lookup, so a cache hit never grants access to a new reference.
With the shared provider the Subsonic image byte cache is replaced, not doubled.
The 2 MiB Subsonic and 4 MiB Invidious per-image limits still apply. The local
entity references and playlist mappings stay protocol-specific; they retain
their previous expiration behavior. No private library data, user tokens,
media URLs or playback grants enter this cache. A cached detail or image may
remain available briefly after an upstream outage. Concurrent cache misses
are not coalesced; existing HTTP clients and admission limits remain intact.

No new configuration, persistence, sidecar rebuild or database migration is
needed. If only one catalog integration is enabled, its behavior is unchanged.
