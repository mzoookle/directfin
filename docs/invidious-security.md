# Invidious security review: deployment and playback boundary

This listener is an authenticated compatibility gateway, not an unrestricted
Invidious reverse proxy. This review increment hardens playback and reserved
route boundaries. It does not certify the complete application, identity
backends, reverse proxy, or upstream software.

## Playback hardening

* Preview mode uses a randomly generated, process-local AES key for grants.
  The shared preview API key is no longer signing material. Preview grants
  expire on restart; use multiuser mode for production.
* Remote and local playback grants use separate v2 authenticated-encryption
  domains, including the configured public and upstream origins. Changing
  either origin invalidates those grants. Identical multiuser configurations
  with the same grant secret and identity state can validate the same grants.
  Use a unique randomly generated grant secret per independent deployment.
* Remote video metadata must contain the exact requested video ID before
  formats are rewritten. Missing or mismatched IDs fail with 502.
* Media query parsing is bounded before dispatch. Malformed and oversized
  grant queries fail without contacting upstream. Reserved local album and
  private playlist IDs with a VL prefix, and catalog artwork references when
  the catalog is disabled, do not fall through to the upstream proxy.

Upgrade impact: existing v1 playback URLs are invalidated. Reopen the track
or video to obtain new metadata and URLs. The multiuser AEAD key and SID
cookie domain are unchanged; existing valid account cookies are not invalidated
by this patch. Already-open media responses are not forcibly terminated.

## Production checklist

- Use `DIRECTFIN_INVIDIOUS_AUTH_MODE=multiuser` with a distinct random 32-byte
  hex `DIRECTFIN_INVIDIOUS_GRANT_SECRET`, and no preview test key. Keep the
  identity database, backups and grant secret private.
- Use HTTPS for the external Directfin origin. Remove
  `DIRECTFIN_INVIDIOUS_HISTORY_ALLOW_INSECURE_HTTP` in production. HTTP testing
  exposes both API keys and cookies in plaintext; rotate exposed keys and
  sign in again after changing origins.
- Route the compatibility listener independently of the upstream Invidious
  UI and Directfin admin interface. The server constructs requests to a fixed
  configured upstream and does not forward client auth headers or cookies.
  Restrict upstream/sidecar access to trusted network paths; use verified TLS
  where applicable. The configured upstream and catalog are trusted services.
- Redact API-key headers, cookies, request bodies on login, and the `df`/`dfl`
  query values in proxy/access logs, traces and monitoring. Signed playback
  URLs are short-lived bearer capabilities, not public links. Do not log or
  publish them. Do not enable shared response caching on the listener.
- Current account revision, key digest and library permissions are checked
  when a grant is redeemed; account storage operations repeat authorization
  in their transactions. Revocation is not retroactive to open responses.
- Existing account cookies require the corresponding API key; they expire in
  30 days and are origin-bound. This is not an independent second factor;
  possession of the API key can authenticate a fresh cookie login.
- Back up schema v11 before release. Exercise actual PostgreSQL and bbolt
  integration tests, migration tests, full race tests, CodeQL, dependency and
  container vulnerability scans on the complete source tree.

## Remaining review scope

The isolated tests cover grant audience separation, preview signing key
isolation, exact metadata identity, and reserved route rejection in addition
to existing adapter tests. Further release work must verify real proxy
redaction, TLS, permissions under concurrent account changes, large-library
resource use, private account mutation bounds, and full identity/backend
integration. No security scanner or penetration test result is implied here.

## Account boundary hardening (Phase 6a.2)

* Four concurrent admitted account operations per listener, including login,
  history, subscriptions, feeds and playlists. Authentication and upstream
  media retain their existing independent limits. Excess account requests
  receive 429 with Retry-After: 2; clients should retry rather than poll.
  This bounds concurrency, not requests per second or response duration.
* Login revalidates the credential after reading the bounded form and before
  issuing a SID. Existing encrypted SID format, lifetime and origin binding
  are unchanged. Expired or tampered cookies are rejected.
* Account GET requests reject bodies. Playlist JSON mutations reject duplicate
  fields (including case and escaped-key aliases), invalid UTF-8, non-object
  payloads, unknown fields and trailing values. Body limits remain unchanged.
* History, subscriptions and playlist storage use the account identity from
  authorization and recheck revision, digest, status and permission mask
  within each transaction. PostgreSQL locks the user row before account
  state access; bbolt serializes writes. The database integration contract now
  races two reorder requests with the same observed order; exactly one must
  commit and the other must return a conflict.

No schema or credential format changes. Existing sessions and playback grants
remain compatible. The HTTP override remains development-only. Real database
concurrency tests, proxy timeout/redaction checks and full repository CI remain
necessary; this is not an independent audit or a guarantee against abuse.
