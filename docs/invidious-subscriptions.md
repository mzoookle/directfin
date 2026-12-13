# Invidious compatibility: persistent subscriptions (Phase 5a.2a)

Subscriptions are enabled with the existing multiuser history feature. No new
configuration or login is needed. The HTTP testing override remains testing-only.
The identity schema advances from 9 to 10 on database initialization, including
when history is disabled. Back up the identity database before upgrade; older
binaries reject the newer schema.

GET /api/v1/auth/subscriptions returns an array of author/authorId objects.
POST /api/v1/auth/subscriptions/{UC...} resolves the channel name and adds or
updates the subscription (204). DELETE on the same path removes it (204), even
if already absent. The optional local=true query is accepted. Both the account
API key and existing history session cookie are required. Account operations
never forward credentials or call upstream account routes. For remote additions
only, the selected channel ID is sent to the fixed upstream public channel
metadata endpoint, with a four-second deadline and 64 KiB response bound. No
upstream requests are required for listing/removing saved subscriptions. Names
are snapshots updated on re-subscribe; channels unavailable upstream cannot be
newly added. Local artist IDs resolve against the local music index, require
local music permission, and never go upstream. The storage transaction checks
current credential revision, digest and permissions; local entries are filtered
when local permission is absent. The subscription list remains stored across
credential rotation. Each account is capped at 512 subscriptions and 1 MiB of
serialized data. At the cap a new subscription is rejected (409), not evicted.

## On-demand subscription feed (Phase 5a.2b)

GET /api/v1/auth/feed returns an object with `videos` and `notifications`
arrays. Both the existing API key and SID cookie are required. `page` (1-based)
and `max_results` (1–200, default 100) select a slice of the current feed.
Videre adds `local=true`, which is accepted. Notifications are always empty;
no server-side unread cursor or push notification service is introduced.

The default feed combines followed remote channels and local artists. With
`X-Directfin-Catalog: music`, `X-Directfin-Music-Source: local` excludes remote
channels without making upstream requests, `remote` excludes local artists,
and `combined` includes both. The feed is not a genre-filtered music feed.
An invalid source preference is rejected. Private local rows use existing
synthetic IDs and isListed=false; local tracks are ordered by indexed file
modification time, not original album release or library import time. Remote
rows use upstream publication times. Results are sorted newest first and
video IDs are deduplicated. Only supported local audio and admitted public
remote uploads are included; private/unlisted, paid, members-only, live and
upcoming remote entries are omitted. No remote media downloads take place.

There is no migration, additional configuration or background polling. A
feed request reads account subscriptions, fetches public channel uploads from
the fixed upstream `/api/v1/channels/{id}/videos?sort_by=newest` endpoint,
and assembles local rows from the existing immutable index. Upstream requests
never include account credentials, the complete subscription collection, or
local identifiers. The account and subscription membership are rechecked
transactionally before returning the response. Public channel rows alone are
cached per adapter for 90 seconds, up to 128 channels and 12 uploads each;
ordinary failures have a 15-second cooldown. Rate-limit responses pause new
feed fetches for the upstream Retry-After (bounded to one hour, with a
15-second default). Cache entries are not an account feed and local rows
are never cached there.

Two concurrent feed requests and four concurrent remote channel fetches are
allowed globally per adapter; each feed can fetch at most 16 cache misses,
with a 3.5-second upstream deadline and five-second assembly deadline after
authentication. A channel response is bounded to 1 MiB. The newest 500 unique
rows are eligible for pagination. With many subscriptions, refreshes can
progress to other channels while earlier results are cached; the cache and
request limits mean coverage is not guaranteed for large subscription lists.
Pagination is over the currently assembled feed rather than a frozen snapshot;
results can shift as cached rows expire or subscriptions/library data change.
Partial responses set `X-Directfin-Feed-Partial: true`. When no eligible source
can be read and a source failed, the response is 503 (or 429 for rate limits),
not an apparently successful empty feed. Cached public uploads and local
tracks can remain available during upstream outages. Individual failed
channels are omitted until refreshed. Client display of partial status is
not guaranteed. Playlist and other account operations remain unsupported.

If the reverse proxy filters paths, route `/api/v1/auth/feed` to Directfin's
Invidious listener, retaining its API-key and session-cookie checks. No other
routes are needed for this increment. The HTTP override remains for isolated
testing only.
