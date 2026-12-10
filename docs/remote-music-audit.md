# Directfin v1.2.0 — Phase 7c audit

## Scope and result

Reviewed the remote-music provider, catalog/artwork cache, radio, lyrics and reference Python sidecar reconstructed by applying the supplied phase patches through Phase 7b.1. Reviewed the Web Cast and Subsonic handshake changes in their patches. The original audit used reconstructed sources. During Phase 7d reconciliation, the published Feature--Remote-Music-Streaming branch was inspected through GitHub, including the hardening commit, regression tests and tracked CA bundle fix. The full repository was not built or tested during that reconciliation; production proxy configuration and final built images were not inspected. This is not a complete repository security certification.

## Changes in the accompanying incremental patch

| Finding | Fix |
|---|---|
| Long-lived audio streams consumed the same eight permits and HTTP transport connection pool as metadata | Separate eight-stream and eight-metadata pools, with a metadata permit held only during playback URL resolution. Eight simultaneous audio responses remain the limit. |
| Optional artwork and catalog entity identifiers could occupy large persistent cache entries even if the enclosing upstream response was capped | Reject invalid song records and discard invalid optional artist IDs, album IDs and artwork URLs before caching. Retain valid metadata and existing artwork fallback. |
| Unsupported Range syntax was rejected only after resolving upstream metadata | Reject unsupported ranges before acquiring permits or contacting upstream. |
| Already canceled requests could win the select against a free permit | Check cancellation before acquiring a permit. |

No change to the Web API, sidecar API, signed grant format, client compatibility or local library indexing. No additional environment variables or dependencies. The patch changes only Go provider code and regression tests. Separate pools can permit more concurrent total outbound work (up to eight media responses plus eight metadata operations); check the actual upstream capacity before deployment.

## Existing safeguards reviewed

- Stable `yt:` identifiers and validated catalog artist/album identifiers; no arbitrary playback URL accepted from a client.
- Invidious media URL must resolve to the configured origin and an approved playback path; upstream redirects are not followed. TLS verification remains enabled. Configured Invidious/catalog origins and host DNS must be trusted.
- Catalog artwork HTTPS host allowlist and image signature/type validation; no forwarded account credentials or cookies. Redirects rejected.
- Metadata and individual image response limit: 2 MiB. Metadata cache: 256 song entries, 15-minute TTL. Artwork reference cache: 1,024 entries, 15-minute TTL. Image cache: 64 entries and 8 MiB of image payloads, five-minute TTL. These are cache limits, not total process-memory limits.
- Sidecar server has eight request slots, eight bounded radio enrichment workers, eight extra lookups per mix and request socket timeouts. It is not an authenticated public API; keep it private. Python upstream response parsing and network behavior are not equivalent to a hard total process memory/time limit.
- Existing lyrics text and embedded-tag read limits. Local sidecar names derive from the indexed file. The local media tree must remain trusted/read-only; the Lstat/open sequence is not an atomic defense against a hostile concurrent writer.
- Existing signed Cast audio and artwork grants use separate scopes; only expose receiver routes that verify grants. Grants are bearer secrets; keep query strings out of external access logs. Twelve-hour grant duration unchanged.
- Catalog search and local song matching send metadata to the configured remote provider; no local audio is uploaded. Disable remote features for local-only operation.

## Tests executed

- Reconstructed all provider files with the prior patches; compiled them with Go 1.23.2 and the library music data types plus a minimal Adapter shell. The real server/Web/HTTP adapter integration was not compiled in this fixture.
- 28 top-level Go provider tests, including four new hardening tests, passed under `go test -race -count=3`; `go vet` passed on that fixture. Earlier standalone new-test repetition also passed.
- All nine existing Python sidecar mock tests passed.
- New saturation test holds eight remote HTTP responses open, verifies metadata search works, rejects a ninth stream, and verifies all permits return on completion.
- New tests cover malformed range rejection before network access, bounded cached fields and canceled context handling.
- Patch forward/reverse application and whitespace checks passed against the reconstructed provider baseline.

## Deployment release gates

1. Apply the patch; run `git diff --check`, `go test ./...`, `go test -race ./...`, and `go vet ./...` on the real branch.
2. Confirm the manual scratch CA-bundle fix is tracked in the Containerfile and is present in the final image; do not disable TLS verification.
3. Rebuild Directfin and exercise local and remote playback, range seeking, catalog browsing, lyrics, radio, artwork, and remote Cast. Test simultaneous remote playback while browsing; confirm normal behavior after stopping streams.
4. Disable the catalog / stop the sidecar and verify Invidious fallback, local playback and local lyrics. Disable remote music and verify local-only behavior and no remote requests.
5. Check that unsigned, tampered, expired and cross-resource signed URLs fail in the real integration tests. Check Pomerium access policies, CORS, redacted access logs and unexposed sidecar ports. Host-network deployments can use the loopback-only published port; bridge deployments need no published sidecar port.
6. Compare idle and active `docker stats --no-stream` against the existing release on comparable libraries and activity. Exercise repeated searches, radio and artwork and inspect memory trend after cache expiry. No real workload memory benchmark was performed here; a cache byte bound is not a process RSS claim.
7. Review container vulnerability scans for the actual Directfin and Python sidecar images, including transitive Python packages and base image. A passing Go race test is not a dependency vulnerability scan. Check production deployment resource limits and existing CI release checks.

## Deferred / next phase

Full queue Cast, end-to-end load benchmarking, broader third-party client limitations and existing Substreamer LAN behavior remain outside this patch. Document configuration, privacy, compatibility, resource limits and operational tradeoffs in Phase 7d before tagging v1.2.0.

## Maintainer acceptance update (v1.2.0 preparation)

The maintainer reported all 19 Phase 7c checks passing on the actual development deployment, including full Go tests/race/vet, concurrent streams, fallback/outages, idle and active resource acceptance, and tracked CA bundle. The preceding remote Cast suite passed 16/16 and the local Cast regression suite 11/11. These are maintainer-reported results, not independently reproduced benchmarks or container vulnerability scans. The final release still requires CI, both image architectures, external access policy review and actual image vulnerability review.
