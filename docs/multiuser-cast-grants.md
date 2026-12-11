# Multiuser Cast grant foundation (Phase 6c.1)

Cast remains disabled in multiuser mode in this phase. No configuration or
schema changes are needed. The existing single-user Cast paths are unchanged.

The identity service can now issue `dfcast1` capabilities bound to an exact
server-classified video file, local/remote audio track, or audio artwork resource.
Only a live web session can issue them. They contain the account ID, session
SHA-256 digest, expiration and domain-separated HMAC, not the raw browser token.
The signing key is derived separately from the existing server signing secret.
Grants expire after two hours or earlier when their originating session expires,
is revoked, or the account changes revision or loses the relevant permission.
They are reusable bearer capabilities for range requests; treat them as secrets.
Already-open responses are not forcibly interrupted by revocation.

The next phase must classify resources using the real permission-filtered
library snapshot and validated remote IDs, never client-provided category labels.
Both issuance and redemption must verify the exact media object/source, global
feature switches and current library policy. Receiver routes must be GET/HEAD
only (with narrowly scoped CORS preflight), separate from cookie-authenticated
browser routes and existing Jellyfin/Emby grants. Do not log capability URLs.
No live HTTP issuance or redemption endpoint is exposed by this phase.

Run `go test -race -count=1 -run TestCastGrant ./internal/identity`.
