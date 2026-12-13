# Invidious monitoring and resource validation

The Invidious listener is optional and uses its own counters. When it is
configured, these are appended to Directfin's existing token-protected
Prometheus endpoint on the **shared** listener (`DIRECTFIN_LISTEN`, default
`:8096`). Do not scrape the Invidious listener (default port 8098). Metrics
remain disabled if `DIRECTFIN_METRICS_TOKEN` is not set. Use a distinct
random token (at least 32 characters), never an Invidious API key or grant
secret. Keep the monitoring endpoint on a trusted private network; if
scraped across an untrusted network, use verified HTTPS.

Example Prometheus configuration (replace the target with your private
Directfin address and provision the credential file separately):

```yaml
scrape_configs:
  - job_name: directfin
    scrape_interval: 15s
    metrics_path: /metrics
    authorization:
      type: Bearer
      credentials_file: /etc/prometheus/secrets/directfin-metrics-token
    static_configs:
      - targets: ['directfin:8096']
```

## Grafana dashboard

Import [directfin-invidious-grafana.json](directfin-invidious-grafana.json) as a
separate dashboard (UID `directfin-invidious`). Select the Prometheus data
source, job and instance. It does not overwrite the existing overview.
The dashboard reports mean completed-handler latency, not quantiles or
client startup time. Throughput counts completed responses; long active
streams may not contribute until their handler completes.

## Metrics

All samples are process-local, aggregate counters or gauges. Counters reset
on restart. Labels come only from fixed constants; they contain no account,
video or playlist IDs, request paths, query values, keys, cookies, upstream
origins, titles or filesystem paths. The previous `directfin_http_*` metrics
retain their meaning (shared monitor requests); use the new Invidious series
for the dedicated listener. No public metrics route is added.

| Metric (prefix `directfin_invidious_`) | Meaning |
| --- | --- |
| `requests_total{family,outcome}` | Completed handlers, grouped by fixed route family and outcome. `429` and `503` are separate buckets, excluded from `4xx` and `5xx`. |
| `active_requests{family}` | Handlers currently executing, including media streaming. |
| `response_bytes_total{family}` | Body bytes accepted by the response writer; excludes headers. |
| `request_duration_seconds_sum{family}` / `request_duration_seconds_count{family}` | Total elapsed handler seconds and count (summary without quantiles). Includes entire media handlers. |
| `partial_feeds_total` | Successful feed responses marked partial. |
| `limiter_in_use{pool}` / `limiter_capacity{pool}` | Current occupancy and capacity of enabled limiter pools. |

The route families are account, feed, media, playback_metadata, search,
artwork, metadata and other. Media combines local and remote streams and
includes rejected media requests. Pools are authentication, upstream, media,
account, feed_assembly, feed_fetch, catalog and radio, when enabled. A request
can occupy multiple pools. These are not unique concurrent user counts.
Metrics describe handler activity, not client delivery confirmation: a
truncated stream can still have a 2xx HTTP status. A scrape is not an atomic
snapshot of every counter.

Useful Grafana/Prometheus queries:

```promql
sum by (family) (rate(directfin_invidious_requests_total[5m]))
```

```promql
sum by (family) (rate(directfin_invidious_requests_total{outcome=~"429|503|5xx"}[5m]))
```

```promql
100 * directfin_invidious_limiter_in_use / directfin_invidious_limiter_capacity
```

```promql
rate(directfin_invidious_request_duration_seconds_sum{family!="media"}[5m])
/ rate(directfin_invidious_request_duration_seconds_count{family!="media"}[5m])
```

```promql
sum(rate(directfin_invidious_response_bytes_total{family="media"}[5m])) * 8
```

```promql
increase(directfin_invidious_partial_feeds_total[15m])
```

Use existing `directfin_go_heap_live_bytes`, `directfin_go_memory_sys_bytes`
and `directfin_go_goroutines` for Go runtime observations. The Go heap is not
process RSS; measure container RSS/working set with your existing host or
container monitoring. Handler duration is not time to first audio or video.

## Deadlines and load

The dedicated Invidious listener applies a 30-second write deadline to
non-media requests. This bounds slow response writes, including final HTTP
flush, but does not replace the existing upstream, database, read and context
deadlines or force a computation to finish at exactly 30 seconds. net/http
clears the write deadline after finishing the response. Streaming requests at
`/videoplayback` are exempt so playback and seeking can last longer than 30
seconds. Existing bounded media concurrency and upstream media client
lifetime still apply; there is no new media idle timeout in this increment.
Configure proxy idle and streaming limits separately and allow Range requests.
Do not apply a short total-response timeout to audio/video paths.

For production validation, compare before/after builds with the same library,
permissions, config and upstreams. Warm the index and caches, observe idle for
five minutes, then test local FLAC, remote music and video, search, feeds and
playlists concurrently using ordinary client workloads. Record median/peak
RSS, live heap, goroutines, request rates, non-media latency, active media
requests, partial feeds, and 429/503 rates. After stopping the workload,
check that active request and limiter gauges return to idle. Cache occupancy
and Go RSS need not return immediately to their pre-warm values. Do not stress
public providers; use a controlled development upstream for saturation tests.

An in-process stats microbenchmark isolates instrumentation overhead:

```sh
go test ./internal/api/invidious -run '^$' -bench '^BenchmarkAdapterStats$' -benchmem -count=3
```

It does not measure production memory, upstream latency or playback speed.
No new database migration, background goroutine or collector dependency is
required for monitoring. Keep the HTTP history testing override off in
production and redact complete grant URLs and credentials from proxy logs.
