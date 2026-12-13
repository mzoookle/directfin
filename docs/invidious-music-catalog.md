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

### Local music direct lookup preview (Phase 4a.1)

`DIRECTFIN_INVIDIOUS_LOCAL_MUSIC=true` explicitly enables local track metadata
and direct audio streaming on the existing multiuser Invidious listener. The
existing Subsonic API must be enabled for the music index. Invidious credentials
must still satisfy remote video and remote music policy; local lookup and each
new media request also require the current Local music permission. Preview keys
cannot use this feature. No schema migration or media transcoding is introduced.

A stable 11-character alias is `df` + base64url(first 6 bytes of SHA-256 of
`directfin-local-track-v1\0` followed by the existing library track ID) + `B`.
It is independent of account or restart, but changes if the underlying library
ID changes. The reserved namespace is disjoint from canonical base64url YouTube
IDs (the final character B is noncanonical). The snapshot lookup rejects any
alias collision rather than selecting an arbitrary track. The compact alias is
not a credential; the encrypted stream grant binds the full original track ID,
file size, modification time, account, credential digest and expiry. Unknown or
colliding aliases cannot fall through to remote video lookup while enabled.

`GET /api/v1/videos/{alias}` returns source-bound (`isListed:false`) audio-only
metadata and an encrypted two-hour `/videoplayback?dfl=...` grant. GET/HEAD and
single byte ranges are supported. File opens use the existing no-symlink opener
and check the indexed size and modification time. Existing media concurrency
limits also apply. Do not log playback grant query strings.

Only MP3, FLAC, M4A, Ogg/Opus and WAV with indexed positive duration and size
are advertised in this increment. The file is served unchanged; client decoder
support and Videre's audio-format selection still need real device validation.
No DASH manifest, local artwork, artist/album navigation, or combined search is
implemented yet. Test by fetching an alias calculated from a known Subsonic
track ID, then GET/HEAD/range the advertised audio URL. Local files are not sent
upstream for playback. Local IDs are not published in normal search yet.

### Local artist and album detail preview (Phase 4a.2)

The same opt-in exposes synthetic local artist and album IDs, with independent
collision-checked lookup maps rebuilt on immutable music snapshot changes.
`LocalArtistID` hashes `directfin-local-artist-v1\0` + library artist ID, then
uses `UCdf` + the first 19 base64url characters + `B`. `LocalAlbumID` uses
`OLAK5uy_DFLOCAL_` + base64url(first 16 SHA-256 bytes of
`directfin-local-album-v1\0` + library album ID). These are local-only aliases,
not genuine YouTube links. Direct artist, artist releases/videos and album
routes resolve from the authorized local index. Album tracks are ordered by
disc, track number and ID; only supported tracks with positive size/duration
are included, with 100 rows per page. Artist continuation is a page offset;
ordering is library order (not YouTube popularity). No search injection yet.

Local track metadata advertises album and artist links when valid. Compilation
performers are not falsely linked to the album artist. Artwork references under
`/ggpht/dflocal_` resolve indexed cover files or embedded pictures using the
existing no-symlink opener and picture validation. Image payloads are limited
to 4 MiB. Responses stay private/no-store, require the Local music permission,
and do not enter the shared public catalog cache. No arbitrary file path or URL
is accepted. Local listings remain `isListed:false`; stock Videre filters
private release rows from some discovery views. Client rendering and eventual
private local album search compatibility still need testing. No new settings.

### Local and combined song search (Phase 4b.1)

Keep `DIRECTFIN_INVIDIOUS_LOCAL_MUSIC=true` and use the existing personal
Invidious key. On the saved music connection set `X-Directfin-Catalog: music`
and optionally `X-Directfin-Music-Source: combined`, `local` or `remote`.
Omitting the source header keeps the previously validated remote behavior.
An explicit source header on a search request requires the music catalog
header; invalid or repeated source headers return 400. These headers are
presentation preferences, not credentials.

- `combined`: prepend up to 20 authorized local playable tracks to the first
  unfiltered song/all search page, then existing remote results (50 total
  maximum). Prefer local over remote only when normalized title, artist and
  nonempty album match and duration differs by at most three seconds. Preserve
  distinct versions and all local copies. This is metadata matching, not audio
  fingerprinting. Only compare the displayed local page. Later pages remain
  upstream-owned; the combined first page may omit the remote tail.
- `local`: search only local songs, with 20 results per page, up to page 1000.
  Local matching uses case-insensitive terms across title, artist, album and
  album artist; exact title/artist matches rank first. No upstream calls for
  search or search suggestions (suggestions currently empty). Unsupported
  filters are rejected, artist/album search categories currently return an
  empty array. This is a search-only preference, not a network isolation
  policy for other endpoints or a way to obtain a local-only account.
- `remote`: retain existing remote catalog search and fallback behavior.

Combined search preserves existing remote-only behavior when Local music
permission is denied or the local index is unavailable. Local-only requests
fail closed. Local listings remain `isListed:false`, with no filesystem paths
or playback grants in search results. Combined search can return available
local results if Invidious has a transport failure or a JSON 5xx extraction
failure without Retry-After; it does not mask upstream auth or rate limits.
Local permissions are rechecked before returning combined results. No private
local rows enter shared caches or upstream requests. Both modes retain the
existing mixed-media Invidious credential requirements. Existing normal video
search is unchanged if the new header is omitted.

Artist/album discovery is extended below; full hybrid pagination and
local-only account policy remain separate follow-ups. Keep the music
connection selected for playback of source-bound local tracks; do not use
external instance backups for private media. No new environment variables.

### Typed local and combined artist/album search (Phase 4b.2)

The same music catalog and source headers now apply to `type=channel`
(artists) and `type=playlist` (albums; ordinary remote playlists are preserved).
Local artist names and album title/artist terms are matched case-insensitively;
exact matches rank first, followed by stable name and ID ordering. Only indexed
entities with at least one supported playable track are published. Album counts
exclude duplicate, dangling and unsupported tracks. Local-only requests return
20 results per page, never contacting Invidious or the catalog sidecar. Combined
search prepends up to 20 local entities on the first page, with a total cap of
50; subsequent pages remain upstream-owned. Same-name local and remote entities
are kept separate: a name alone does not prove artist or release identity.
`type=all` and song queries retain Phase 4b.1 behavior. No configuration changes.

Local IDs remain reserved; search rows from either upstream that claim these
IDs are removed before adding local results. Local permissions and no-store
response policy remain unchanged. Combined search sends the user's query to the
remote provider as before, but never sends local index rows or credentials.

**Client limitation:** Videre's Invidious music catalog currently excludes
`isListed:false` albums in search and artist releases. Directfin deliberately
preserves that flag on private local albums and tracks. Do not mark them public
or enable public backup instances to work around this. API discovery is now
available; client rendering of private albums may require a client-side change
that retains the authenticated originating account and disables public fallback.
Artist and album reconciliation across local and remote sources is future work.

### Combined local artist releases (Phase 4c.1)

On an authenticated local artist's first `/releases` page, the explicit
`X-Directfin-Catalog: music` and `X-Directfin-Music-Source: combined` headers
allow additional remote catalog releases after the existing local albums.
This is a best-effort suggestion, not a persistent artist identity link. A
unique exact normalized artist name among the local index and returned
catalog candidates is required, then the exact catalog artist detail must
agree. At least two distinct recordings on one owned album must match title,
artist, album and duration (within three seconds) before any remote releases
are included. Only albums with the verified catalog artist ID are admitted.
Same-name editions remain distinct; local IDs and `isListed:false` flags are
unchanged. Single-track releases cannot independently establish a match.

Combined browsing sends the local artist's name to the configured catalog as
an artist-search term, but no local track/album details, paths, IDs, or
credentials. No private matching results are persisted or placed in shared
caches. Local-only, remote-only, absent or ambiguous source headers keep the
previous local artist detail behavior; only explicit combined mode enriches.
The enrichment uses one four-second deadline, the existing catalog admission
limits, and at most four remote album detail lookups. Matching owned titles
are prioritized within that budget. The response fits within the existing
100-release page; continuation pages are local-only. If the catalog is
unavailable, ambiguous or insufficiently corroborated, return local releases
only. Local authorization is rechecked before returning enriched releases.
This does not merge remote artist pages or introduce hybrid radio. No new
configuration or sidecar rebuild is needed.

### Local-first remote album playback (Phase 4c.2)

An authenticated combined-mode music request for a genuine remote album's
first, complete playlist page can substitute indexed local audio for matching
recordings. The canonical upstream response must succeed and agree with an
unexpired, previously discovered catalog album on title, artist ID/name,
count, ordered video IDs, and durations. Catalog track numbers must be
complete and consecutive. No new catalog lookup occurs here; discover the
remote album via music search or artist releases before opening it. Cache
misses (including restart/expiry), restricted rows, fallback responses,
filtered projections, later pages, or incomplete metadata leave remote
playback unchanged.

A unique matching indexed album must agree on normalized title/artist and
release year when known on both sides. All its indexed tracks must be
playable and match the remote track at their numbered position by title,
artist, album and duration within three seconds. At least two distinct track
titles must agree. Missing positions, repeated positions, ambiguous owned
editions and multi-disc owned albums are not reconciled in this increment.
This is conservative metadata matching, not proof of identical audio.

The playlist ID, order, count and unmatched remote entries stay unchanged.
Substituted rows use existing private local track IDs and `isListed:false`,
with playlist occurrence indices retained. Local permissions are checked
before reading the index and again before returning substitutions. No private
rows are inserted into the catalog cache or sent upstream. Remote-only
accounts see the unmodified remote album. Local-only mode and absent/remote
source headers do not substitute anything; explicitly opening a remote
playlist remains a remote request (source headers are presentation choices,
not access controls). No new configuration, dependencies or sidecar rebuild.

## Phase 4c.3: source-aware song radio recommendations

Videre's song radio and related-song discovery read `recommendedVideos` on
`/api/v1/videos/{id}` and verify each suggested recording with a separate
metadata lookup. No client modification or new environment variable is
required. With `X-Directfin-Catalog: music` and
`X-Directfin-Music-Source: combined`, a local seed receives up to 20 related
tracks from the local index and, when a unique public recording matches its
normalized title, credited artist, album and duration (within three seconds),
the existing catalog `/v1/radio` response. Catalog ordering comes first and
remaining slots are filled with local recommendations. Matching owned tracks
are substituted only when the local match is unambiguous; other candidates
remain remote. Seed duplicates and repeated recordings are excluded. Local
recommendations prioritize same album and credited artist, then same artist,
then matching nonempty genre. These are metadata heuristics, not personalized
recommendations or acoustic matching.

For a successful canonical remote Music video response, combined mode can
prioritize the catalog's radio candidates, replacing uniquely matched owned
recordings and preserving eligible remaining canonical recommendations.
Explicitly restricted, paid, premium, live or upcoming canonical candidates
are not replaced. Catalog-only suggestions are not asserted to be public or
playable; the client must resolve them through the existing metadata and
playback routes. A remote seed must have matching ID and Music genre and not
be explicitly restricted. Remote rows cannot impersonate local track IDs.
Remote-only users and ordinary video requests retain their canonical behavior.
No DASH manifest, signed media URL, or playback stream is modified.

Local-only mode on a local seed makes no upstream requests. Combined local
seed lookup discloses the credited artist and track title as a search query
to the configured catalog; no raw local IDs, paths, credentials, or local
track lists are sent. Album and duration matching are done in memory. A
missing/ambiguous seed match, busy catalog, or outage falls back to local
recommendations; remote seeds fall back to canonical recommendations. Local
permission is rechecked before returning private IDs. No private substitution
or radio payload enters the shared catalog cache. The optional catalog work
has a shared four-second deadline for each seed, two concurrent radio jobs,
and the existing per-request catalog body cap. Recommendations are computed
on metadata requests (including candidate verification), so repeated calls
may incur bounded additional latency; no new persistent cache is introduced.
Local-only remains a discovery preference rather than a global network block:
opening an explicitly remote track still uses ordinary remote metadata.
The explicit `/api/v1/mixes/RD...` endpoint remains unchanged in this increment.

## Phase 5a.1: optional per-account watch history

`DIRECTFIN_INVIDIOUS_HISTORY=true` enables native Videre cookie sign-in and
private history on a multiuser listener with a configured public HTTPS origin.
For isolated development only, `DIRECTFIN_INVIDIOUS_HISTORY_ALLOW_INSECURE_HTTP=true`
permits a configured HTTP origin. The SID cookie omits Secure only for HTTP;
HTTPS always retains Secure. Credentials and history travel in plaintext over
HTTP, so use a disposable account on loopback or a trusted isolated test network.
Remove the override and sign in again after switching to HTTPS (the SID is
origin-bound); rotate the test API key if it was exposed.
Keep the existing `X-Directfin-API-Key` custom header; in Videre's cookie login
use username `directfin` and the same dedicated `dfiv.` API key as password.
Do not enter the Web/Keycloak password. Browser token/gateway login is not
implemented. The 30-day encrypted SID is bound to the account, credential
revision, key digest and public origin; the API key is still required. Key
rotation/revocation, account disablement or revision changes invalidate the SID.

The listener implements GET/DELETE `/api/v1/auth/history`, POST/DELETE
`/api/v1/auth/history/:id`, and GET `/api/v1/auth/subscriptions` (an empty list
solely for Videre session validation; subscription persistence is not implemented
in this increment). Other account operations return 501 and are never forwarded.
History pages are one-based, up to 200 identifiers per request. Each account
retains the newest 1,800 distinct identifiers; re-adding an identifier moves it
to the front. Clear/delete are idempotent. Local identifiers are hidden without
local music access and cannot be added without permission. Clear removes all
history for the current account, including hidden entries. No paths, media
metadata, playback URLs, credentials, timestamps or progress offsets are stored.
History is shared by named instances with the same Directfin account and remains
intact when the API key is rotated. The client may upload queued local history
when signing in. Use a disposable account when testing clear and synchronization.

Identity schema v9 adds one history bucket/table. Existing v8 credentials and
accounts remain unchanged. Back up the identity database before upgrading;
older binaries reject the new schema. The migration runs even with the history
feature disabled, as part of the normal identity database startup. No new
processes, dependencies, sidecar changes or database connections are required.
