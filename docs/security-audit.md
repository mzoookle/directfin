# Source and security review — v0.9.1

Review date: 2026-12-03. Baseline: v0.9.0 branding preview. Scope: first-party Go source, embedded web templates and JavaScript, configuration, container recipe, tests, and deployment documentation. This is a development-stage manual source review with targeted regression tests, **not an independent penetration test or certification**. No real production host, live reverse proxy, TV receiver or external client was accessed during the review.

## Findings and fixes

| ID | Severity / classification | Observation | Disposition |
|---|---|---|---|
| DF-01 | High, release blocker | The image recipe built with Go 1.23, outside the security-support window. A standard-library-only project still inherits toolchain vulnerabilities. | Containerfile targets the Go 1.27 branch. Updated image build and vulnerability scan remain release gates; local toolchain was 1.23.2. |
| DF-02 | High, conditional misconfiguration | Public sample passwords and signing tokens met the old length checks. Deploying an unchanged example could expose the library. | Reject the shipped placeholder values for active authentication secrets; test startup validation. |
| DF-03 | Medium, defense in depth | Some authenticated API responses lacked explicit no-store/referrer/MIME/frame protections. Embedded artwork set a cache lifetime even when served via a signed URL. | Centralize default no-store, nosniff, no-referrer, frame denial and restrictive fallback CSP; embedded artwork uses no-store. Keep document-specific Web/Cast CSP and media CORS. |
| DF-04 | Medium, defense in depth | Subsonic had a separate password-attempt bucket from MediaBrowser/Web. An attacker could spread guesses across interfaces. | Share one bounded bucket across MediaBrowser login, failed Web Basic auth and failed Subsonic authentication. Successful existing authenticated requests remain usable. |
| DF-05 | Low, input hardening | MediaBrowser login accepted the first valid JSON value without checking the remaining body. | Decode exactly one JSON value within the 8 KiB body limit; reject trailing non-whitespace and over-limit bodies. |
| DF-06 | Low, configuration hardening | The configured CORS origin was not validated at startup; origin port ranges were not checked. | Require an absolute HTTP(S) origin without credentials, path, query, fragment or wildcard; enforce valid port range. Normalize a trailing slash. |
| DF-07 | Low, local cache hardening | Cache loading did not explicitly reject an out-of-root record or unsupported suffix; oversized writes were rejected only after encoding to disk. | Validate lexical containment and supported audio suffix, bound text fields, and bound the output writer before publishing the cache. The scan still revalidates live paths, sizes and mtimes. No schema bump necessary. |
| DF-08 | Low, defense in depth | The grant parser accepted arbitrarily long strings before splitting them; an empty password could be treated as valid in manually constructed credentials. | Bound grant input and reject empty configured passwords in password checks. Production configuration already required a password. |

Severity is qualitative and assumes the stated trusted-media deployment model, not a calculated CVSS score. No unauthenticated arbitrary-file read or cross-resource authorization bypass was reproduced in the reviewed routes. That observation is not proof that none exist.

## Reviewed areas

| Area | Review result |
|---|---|
| Jellyfin/Emby | Account token required outside documented public discovery and optional artwork. Signed playback scopes include protocol, item, file and expiry; existing tests cover denial and source compatibility. |
| Plex | Experimental local-token interface; identity is public, protected library routes require the separate token. No Plex cloud interaction implemented. |
| Subsonic | Explicit form authentication, bounded form body, read-only API, no anonymous download or artwork. Legacy protocol replay risk remains. |
| Web/Cast | Authenticated browsing; contextual HTML template escaping; local static assets; signed file/artwork routes; isolated Cast CSP allows Google SDK and specified extension, not unrestricted script execution. No global scheme-upgrade directive on library pages. |
| File serving | Lookups select indexed resources, not arbitrary caller-supplied paths. Linux openat/O_NOFOLLOW traversal, nonblocking open, and regular-file verification. Added tests for file and directory symlinks, FIFO, directory, relative path and regular file. |
| Scanner and metadata | Explicit extension allowlists, bounded NFO/ID3/FLAC metadata handling and picture descriptors; no remote metadata requests. Trusted storage remains required. |
| Persistent cache | Optional private file, version/root checks, 256 MiB limit, atomic replacement, live scan revalidation, no audio/art blobs. Local cache is not cryptographically authenticated. |
| DLNA/SSDP | Dedicated LAN-only listener; actual peer address, not X-Forwarded-For; explicit CIDRs; bounded discovery response rate. No login by design. |
| Observability | Separate metrics secret; route placeholders and sanitized request diagnostics. Filesystem errors can include local paths; reverse proxy logs are outside Directfin. HTTP error counters do not count protocol-level Subsonic errors returned as HTTP 200. |
| Lifecycle | Bounded metadata workers, atomic index publication, prior snapshot retained on errors, independent readiness, graceful drain. Race detector passed. No absolute streaming write timeout by design. |
| Supply chain | No third-party Go modules or packaged frontend dependencies; remote Cast SDK remains an explicit optional runtime trust dependency. Non-root scratch image. |

## Residual risks / deployment boundaries

See [security policy](../SECURITY.md). Key remaining risks: no built-in TLS; single shared account and long-lived account token; replayable Subsonic protocol credentials; shared throttling can be exhausted; trusted local storage/cache; public artwork or public username when intentionally enabled; unauthenticated LAN DLNA; optional third-party Cast SDK; no per-client stream concurrency limit. Large authenticated listings and slow readers can consume resources, so network/proxy quotas matter. Do not claim resistance to hostile multi-tenant use.

## Validation

Executed using Go 1.23.2 on Linux/amd64, Node.js for sender tests:

```sh
go test ./...
go test -race ./...
go vet ./...
CGO_ENABLED=0 go build -trimpath -o /tmp/directfin-check ./cmd/directfin
node --test tests/*.test.cjs
```

All of the above passed, including nine JavaScript tests. A static Linux/ARM64 cross-build also succeeded using the local Go 1.23.2 toolchain; it was not executed. `go list -m all` returned only `directfin`. Added targeted regression tests cover placeholder credentials, invalid origins, response headers, trailing/oversized login JSON, shared authentication throttling, valid existing tokens after throttle exhaustion, grant scope/expiry/rotation, unsafe file opens, cache path validation and bounded cache writes. Existing tests retain adapter compatibility, streaming, scanner, readiness and frontend coverage. Test fixtures are synthetic, not actual client or device sessions.

## Public release gates

- Build and run all tests with a patched Go 1.27 toolchain. This environment's attempt to download Go 1.27.3 failed due to blocked DNS/network access; no updated OCI image was built or tested here.
- Run `govulncheck ./...` with the supported Go toolchain and current Go vulnerability database. `govulncheck` is not installed in the review environment and the database/toolchain cannot be downloaded here. Do not represent this release as vulnerability-scanner cleared.
- Verify the actual base image tag, pin/track a vetted image digest in release CI, and produce/test AMD64 and ARM64 images. Scan the resulting artifacts and record build provenance. Rebuild for toolchain security updates.
- Smoke-test existing clients, web video/audio, Cast over HTTP localhost and HTTPS, persistent cache reuse, Grafana, and public proxy rules on the hardened build. User validation of earlier versions is useful but not a substitute for this final check.
- Finalize license, enable private vulnerability reporting, create release CI and publish a clear support/update policy before public distribution.

References: [Go release history and support policy](https://go.dev/doc/devel/release), [Go security policy](https://go.dev/doc/security/), [Go vulnerability management](https://go.dev/doc/security/vuln/).
