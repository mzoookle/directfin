# Opt-in browser metadata CORS

For ARVIO Web Phase 5a, set `DIRECTFIN_INVIDIOUS_CORS_ALLOWED_ORIGINS` to the exact HTTPS browser origin (comma-separated for multiple origins, no trailing slash, path, wildcard or default `:443` port). Empty/unset preserves the previous behavior. Restart Directfin after changing the setting.

Only `GET` and `OPTIONS` for `/api/v1/stats`, `/api/v1/search`, `/api/v1/videos/{videoId}` and `/vi/{videoId}/mqdefault.jpg` are covered. Approved preflight requests return 204 without authentication or upstream access. Actual GET requests still require the existing personal API key and permission checks. No credentialed CORS, cookie changes, account endpoints, or media playback routes are enabled. Later browser playback and account integration require separate review.

Allow OPTIONS to reach the dedicated Invidious-compatible listener through the reverse proxy. Remove proxy-injected Access-Control-Allow-* and Access-Control-Max-Age headers on this route so Directfin is the sole CORS policy owner; preserve its Vary headers. Do not change the protection on the normal Directfin Web/admin listener.

Validate OPTIONS with the trusted Origin, Access-Control-Request-Method: GET and Access-Control-Request-Headers: x-directfin-api-key. Expect 204 and the exact allowed origin. An untrusted origin must not receive approval. A GET without the key must still return 401, even from a trusted origin. Verify native clients and browser connection, search, metadata and thumbnail retrieval.

Run `go test ./internal/api/invidious -run MetadataCORS -v`, `go test ./...`, `go test -race ./...`, and `go vet ./...`. No database migration is introduced.

## v1.5.2: adaptive DASH

The same allowlist also covers `GET /api/manifest/dash/id/{videoId}?local=true` (API key required) and remote `/videoplayback?df=<signed-grant>` GET/HEAD. The latter permits Range preflight and exposes Content-Range, Accept-Ranges and Content-Length. No API key is allowed by media preflight; the existing signed grant, expiry, permission and range checks remain authoritative. Preflight never validates or opens a grant and never contacts upstream. No CORS for account endpoints, local-music grants, or unsigned media URLs. The earlier four-route limitation above describes v1.5.1 only. Existing reverse proxy must pass OPTIONS and Range and must not inject conflicting CORS headers or redirect media. No new setting or database migration.

## v1.5.3: captions and SponsorBlock

The same opt-in origin allowlist now includes GET and OPTIONS for `/api/v1/captions/{videoId}` (track listing and `label` selection) and `/api/v1/sponsorblock/{videoId}`. Actual requests still require the existing personal API key and permissions. Preflight does not contact upstream. No account, cookie, or write endpoints are added. SponsorBlock requires the existing server-side configuration; unavailable captions or SponsorBlock must not interrupt video playback.
