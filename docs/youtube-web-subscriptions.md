# YouTube Web — subscriptions and latest uploads

Phase 3b uses the existing Invidious subscription records for both Videre and
Directfin Web. No schema migration, new configuration or API key is required.
When account history/subscriptions are enabled, YouTube opens Latest uploads by
default; Search, History and Subscriptions remain available. Subscribe from the
watch page, or unsubscribe there or in the subscription list. A successful
mutation redirects to the subscription list. The Web UI excludes local artists.

The feed uses the existing public-channel cache, rate-limit backoff and worker
limits. It is a bounded snapshot (up to 12 recent uploads per channel, 500 total,
16 new channel fetches per refresh). Large lists and failures may return a partial
feed; refresh to retry. It is not a complete channel archive. No background jobs
or upstream account credentials are required. The current Web session and
subscription list are checked transactionally before private data is returned.

Test both database backends, no-key browser accounts, API/Web synchronization,
CSRF rejection, disabled/restricted accounts, local artist isolation, partial
feeds, and existing playback. Run go test ./..., go test -race ./..., go vet ./....
