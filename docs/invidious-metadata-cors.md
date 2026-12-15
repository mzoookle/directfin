# Opt-in browser metadata CORS

For ARVIO Web Phase 5a, set `DIRECTFIN_INVIDIOUS_CORS_ALLOWED_ORIGINS` to the exact HTTPS browser origin (comma-separated for multiple origins, no trailing slash, path, wildcard or default `:443` port). Empty/unset preserves the previous behavior. Restart Directfin after changing the setting.

Only `GET` and `OPTIONS` for `/api/v1/stats`, `/api/v1/search`, `/api/v1/videos/{videoId}` and `/vi/{videoId}/mqdefault.jpg` are covered. Approved preflight requests return 204 without authentication or upstream access. Actual GET requests still require the existing personal API key and permission checks. No credentialed CORS, cookie changes, account endpoints, or media playback routes are enabled. Later browser playback and account integration require separate review.

Allow OPTIONS to reach the dedicated Invidious-compatible listener through the reverse proxy. Remove proxy-injected Access-Control-Allow-* and Access-Control-Max-Age headers on this route so Directfin is the sole CORS policy owner; preserve its Vary headers. Do not change the protection on the normal Directfin Web/admin listener.

Validate OPTIONS with the trusted Origin, Access-Control-Request-Method: GET and Access-Control-Request-Headers: x-directfin-api-key. Expect 204 and the exact allowed origin. An untrusted origin must not receive approval. A GET without the key must still return 401, even from a trusted origin. Verify native clients and browser connection, search, metadata and thumbnail retrieval.

Run `go test ./internal/api/invidious -run MetadataCORS -v`, `go test ./...`, `go test -race ./...`, and `go vet ./...`. No database migration is introduced.
