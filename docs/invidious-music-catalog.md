# Invidious compatibility: optional song discovery (Phase 3a.1)

The adapter can enrich the first page of an explicitly music-oriented search using the same optional ytmusicapi sidecar already used by Directfin's remote music provider. This is a compatibility preview; keep the listener private. Set `DIRECTFIN_YTMUSIC_API_URL` to the private HTTP(S) origin of the existing sidecar (no path, credentials, query or fragment). The existing sidecar `/v1/search` contract is unchanged. No new service, database schema or credential is required.

Videre's music and video searches share the same `/api/v1/search` parameters. Directfin cannot infer the activity from these parameters. Ordinary requests remain untouched. To opt in, set `X-Directfin-Catalog: music` as an additional custom request header on a saved music connection, along with the existing `X-Directfin-API-Key`. Current Videre source permits multiple saved accounts for the same URL and distinct per-activity primary connections. Keep the original account as the video primary, add a music account pointing at the same origin with the extra header, and select it as the music primary. Disable Authentik mode. No second hostname is required by this implementation. Verify that the installed client version supports these account controls.

Only unfiltered first-page `video`, `all`, or unspecified-type search requests are enriched. The upstream search must succeed with a JSON array first; no sidecar request occurs on an upstream refusal. The catalog supplies up to 20 validated real YouTube video IDs, with matching canonical rows preserved (including visibility and uploader information) and deduplicated by exact ID. Additional catalog rows precede the ordinary results, preserving non-duplicate upstream rows. The sidecar is not region-aware; region-specific availability is checked by the existing playback path, not asserted by catalog search. Later pages, explicit sort/date/duration filters, channels, playlists, suggestions, trending, and playback routes remain unchanged. Results may overlap between the enriched first page and later upstream pages. This preview does not offer independent catalog pagination.

Song rows include catalog title, artist and optional album metadata in the `musicMetadata` object, and a normal Invidious video thumbnail path. Videre versions may not display every catalog field in search. No sidecar artwork URL is forwarded, and no synthetic artist/album or playlist IDs are invented. Artist and album browsing, album cover proxying, local tracks, and shared provider refactoring are subsequent increments. Actual playback still uses Invidious and the account-bound encrypted grant flow, not the catalog sidecar.

Security: the same Invidious authentication and permission gate runs before any lookup. The catalog header cannot authorize a request. Requests use a fixed operator-configured origin and path; do not forward client keys, cookies, authorization, or other headers. Catalog fetches are capped at 4 seconds, four concurrent operations and 1 MiB per response. Invalid or unavailable sidecar responses fall back to the ordinary Invidious results. No redirect is followed. No new API is exposed to the sidecar.

Example (use your existing private key and URL):

```bash
curl -fsS -G -H "X-Directfin-API-Key: $KEY" \
  -H 'X-Directfin-Catalog: music' \
  --data-urlencode 'q=Daft Punk' --data 'type=video' --data 'page=1' \
  "$BASE/api/v1/search" | jq '.[0:5] | map({videoId,title,author,musicMetadata})'
```

Compare without the catalog header, verify a catalog result plays in Videre, then stop the sidecar in a development deployment and verify ordinary search still works. Existing Subsonic and Web catalog behavior should remain unchanged.
