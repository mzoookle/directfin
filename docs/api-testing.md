# API preview smoke tests

Enable the adapters in the container environment and restart. Use a trusted network or TLS proxy. Set BASE to your Directfin address, e.g. https://media.example.net (no trailing slash). Never paste actual tokens into issue reports. Read them from your local secret store.

```sh
curl -fsS "$BASE/jellyfin/System/Info/Public"
curl -fsS "$BASE/emby/System/Info/Public"
curl -fsS -H 'Accept: application/json' "$BASE/plex/identity"
# DF_PLEX_TOKEN is your separate Directfin-local secret, not a plex.tv token.
curl -fsS -H 'Accept: application/json' -H "X-Plex-Token: $DF_PLEX_TOKEN" "$BASE/plex/library/sections"
curl -fsS -H 'Accept: application/json' -H "X-Plex-Token: $DF_PLEX_TOKEN" "$BASE/plex/library/all?type=1&title=Matrix"
```

Copy a `Media[].Part[].key` value from the JSON into `PART_KEY`, then test a tiny range (does not download a full film):

```sh
curl -fsS -D - -o /dev/null -H "X-Plex-Token: $DF_PLEX_TOKEN" -H 'Range: bytes=0-1023' "$BASE/plex$PART_KEY"
```

Expected 206 (if file >=1024 bytes), Content-Range and original media MIME type. For Emby, use your existing Directfin account in a manually configured Emby client with the `/emby` base URL. Test local movie and TV lookup, alternate versions and seeking. Check independent client compatibility, not merely server HTTP responses. For Plex, start with a client with **local-only** manually configured token authentication. Do not enter the Directfin token into clients that send it to plex.tv (including the inspected ARVIO Android flow). No official Plex app compatibility claim. With flags off, explicit API prefixes should respond 404. Root paths for Emby can remain available when Jellyfin disabled. Verify RSS and scan duration via existing metrics.
