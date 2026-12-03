# Grafana setup

The dashboard uses the metrics exposed by Directfin v0.7.2 and newer. It does not require a plugin or changes to Grafana's database. The dashboard includes a Prometheus data source selector and job/instance filters.

1. In Prometheus, open Status → Targets and locate the existing Directfin scrape target. It should be UP. Scrape the shared listener only once. Directfin uses a separate bearer token for /metrics. Do not expose this token in the dashboard JSON.
2. In Grafana, open Explore, choose your Prometheus data source, and execute `directfin_library_items`. The seven type labels should appear, including Audio, MusicAlbum and MusicArtist. If no data, confirm the selected data source and Prometheus target.
3. Open Dashboards → New → Import (menu labels vary by Grafana version). Upload `directfin-grafana.json`. Choose a folder, then Import. The dashboard's Prometheus drop-down selects the data source. Select your Directfin job and instance, or leave All to see per-instance series. Save the dashboard if you change its settings.
4. Choose Last 6 hours and a 30-second refresh. Time-series panels need at least two samples for rates; older data may be absent for newly introduced metrics. For startup comparisons, use the logs too: a short-lived startup scan may not be captured by periodic Prometheus scrapes.

The memory panel estimates Go physical memory (`runtime total - released heap`), not container RAM. Active streaming requests are HTTP requests, not people. Scan/cache hit values are gauges for the last scan, and operation counters use rates/increases. Readiness zero also means a disabled library. HTTP errors do not include Subsonic errors returned with HTTP 200. All charts are instance-filtered. If multiple scrape jobs monitor the same endpoint, select just one job to avoid duplicate series.

Example scrape configuration (adapt the existing job rather than duplicate it):

```yaml
scrape_configs:
  - job_name: directfin
    metrics_path: /metrics
    scrape_interval: 15s
    authorization:
      type: Bearer
      credentials_file: /etc/prometheus/secrets/directfin-token
    static_configs:
      - targets: ['directfin:8096']
```

The token file should contain the same value as DIRECTFIN_METRICS_TOKEN and be readable by Prometheus only. Use private networking or HTTPS. Do not use this sample hostname unless it resolves from the Prometheus instance.
