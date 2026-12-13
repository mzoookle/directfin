# Installation and upgrades

Directfin serves original local media files on Linux (AMD64 or ARM64). It does not transcode, remux or include the official Jellyfin/Emby/Plex web interfaces. Optional hybrid music adds on-demand remote metadata and audio, without changing local playback. See the [client compatibility table](../README.md#client-compatibility--read-before-connecting) before choosing an adapter.

For individual accounts, choose the [multiuser guide](multiuser.md) and its separate Compose/Incus examples. For the optional Videre/Invidious API, follow the [Invidious deployment guide](invidious-deployment.md). The commands below are for the default single-user mode unless explicitly noted.

## Docker Compose (recommended)

Download `compose.example.yaml` and `.env.example` from the matching [release source archive](https://github.com/mzoookle/directfin/releases), or clone the repository and check out the desired release tag. These instructions assume the official repository and container package have been made public and a stable release has been published. Before that, use an existing exact RC tag and authenticate to GHCR if necessary.

In a dedicated deployment directory containing the two example files:

```sh
umask 077
cp .env.example .env
cp compose.example.yaml compose.yaml
chmod 600 .env
openssl rand -hex 32
```

Edit `.env`: set `DIRECTFIN_USER`, a unique password of at least 12 characters and `DIRECTFIN_TOKEN_SECRET` to the generated value. Do not leave the example credentials unchanged. Keep them and the server ID stable across restarts. Run the random generator separately for any metrics or Plex token. Use Compose-compatible quoting if your password contains special characters; never commit `.env`.

The Compose example uses `ghcr.io/mzoookle/directfin:latest` by default. For reproducibility set `DIRECTFIN_IMAGE=ghcr.io/mzoookle/directfin:1.0.0` in `.env` (replace with an actually published version); alternatively select the validated manifest digest. Edit the movie/TV bind mounts in `compose.yaml` to point to existing directories, even if one library is empty. The container runs as UID/GID `65532:65532`; ensure it can traverse directories and read files. Do not make media writable or grant broad permissions just to fix a mapping problem.

```sh
docker compose pull
docker compose up -d
docker compose logs --tail=100 directfin
curl -f http://127.0.0.1:8096/healthz
curl -f http://127.0.0.1:8096/readyz
```

Readiness returns success after the enabled libraries complete their initial scan. Large libraries may take time. Connect a supported Jellyfin client to `http://SERVER_LAN_IP:8096` using the configured account. To enable the native browser, set `DIRECTFIN_API_WEB=true` in `.env`, recreate the service, and open `/browse/`.

The example publishes port 8096 on all host interfaces. Restrict access with a firewall or use `127.0.0.1:8096:8096` when the reverse proxy is on the same host. Do not forward raw HTTP to the internet. Directfin does not terminate TLS; use a trusted HTTPS reverse proxy for remote clients. See [security policy](../SECURITY.md) and [configuration](configuration.md).

### Optional music and cache

Set `DIRECTFIN_API_SUBSONIC=true` in `.env` and uncomment/change the music bind mount in Compose. For an optional persistent metadata cache, create a dedicated directory outside all media roots, writable by the mapped container UID/GID 65532, set `DIRECTFIN_CACHE_DIR=/cache` and uncomment/change its bind mount. Media remains read-only. The cache can contain private paths and tags. With Web or video adapters enabled, retain the video mounts; for Subsonic-only use, disable Jellyfin and other video adapters. See [music configuration](configuration.md#music) for the details.

### Optional hybrid music

Use the [remote music guide](remote-music.md) to configure an existing Invidious instance and optionally the separate catalog image. Match exact image releases, enable the catalog profile only when desired, and choose the catalog URL appropriate for bridge or host networking. For rollback, restore both previous image references/configuration and stop the optional service if unused.

### Additional interfaces

Enable only the adapters you need. Emby and experimental Plex have dedicated ports 8097 and 32400 respectively; uncomment the relevant Compose port if using it. The current example fixes these listener values. Google Cast requires Web and a receiver-reachable origin. DLNA is intentionally unauthenticated and requires a trusted LAN/multicast configuration (Linux host networking may be necessary); never expose it publicly. See [Cast](configuration.md#cast) and [DLNA](configuration.md#dlna).

For Prometheus, set a separate random `DIRECTFIN_METRICS_TOKEN` in `.env` and uncomment its environment mapping in Compose. See [Grafana setup](grafana.md).

## Docker CLI or Podman

Create a private runtime env file with these settings (replace the password and secret with actual values):

```dotenv
DIRECTFIN_USER=media
DIRECTFIN_PASSWORD=replace-with-a-long-unique-password
DIRECTFIN_TOKEN_SECRET=replace-with-output-of-openssl-rand-hex-32
DIRECTFIN_API_WEB=true
```

These placeholders are rejected at startup. Use `chmod 600 directfin.env`. The CLI env-file parser differs from Compose; use simple literal values without Compose interpolation. The following assumes absolute existing directories and a Linux host; adjust mount permissions for rootless runtimes and SELinux where applicable.

```sh
docker run -d --name directfin --restart unless-stopped \
  --env-file directfin.env \
  --read-only --cap-drop ALL --security-opt no-new-privileges \
  --stop-timeout 40 -p 8096:8096 \
  -v /path/to/movies:/media/movies:ro \
  -v /path/to/tv:/media/tv:ro \
  ghcr.io/mzoookle/directfin:latest
```

Podman can use equivalent `podman run` arguments; rootless UID/GID mappings and restart behavior across host reboots depend on your setup. Configure a service supervisor or Quadlet if needed. The scratch image has no shell. Use `docker exec directfin /directfin --version` or the Podman equivalent; inspect logs from the host. If using a writable cache, mount it separately. Restrict the network as above.

## Incus and Buildah

Use the published OCI image with your existing Incus OCI or incus-compose workflow. The Compose example is a starting point, not a guarantee of Docker option parity. Configure environment, read-only library devices, a private optional writable cache and networking in the Incus project; account for unprivileged UID/GID mappings. No privileged container is required. For DLNA use a trusted LAN-connected NIC as described in the configuration guide.

```sh
buildah pull ghcr.io/mzoookle/directfin:latest
# Or, from the source checkout:
buildah bud -f Containerfile -t localhost/directfin:local .
```

Set `DIRECTFIN_IMAGE=localhost/directfin:local` for a local build and make the image available to the deployment runtime (Buildah and Incus do not necessarily share image storage). Use your established OCI import or registry workflow. The exact Incus network and storage configuration is installation-specific.

## Standalone Linux binary

Download the matching `directfin-VERSION-linux-amd64.tar.gz` or `directfin-VERSION-linux-arm64.tar.gz` and `SHA256SUMS` from [Releases](https://github.com/mzoookle/directfin/releases). For example, for the initial stable AMD64 release, from a directory containing the downloaded files:

```sh
sha256sum --ignore-missing -c SHA256SUMS
tar -xzf directfin-1.0.0-linux-amd64.tar.gz
cd directfin-1.0.0-linux-amd64
./directfin --version
```

Verify the selected archive reports `OK`; if downloading every archive, use `sha256sum -c SHA256SUMS` without `--ignore-missing`. Retain license notices and `SOURCE.txt`. Run under a dedicated unprivileged account with read-only access to media. For a local test in Bash:

```bash
export DIRECTFIN_MOVIES=/path/to/movies DIRECTFIN_TV=/path/to/tv
export DIRECTFIN_USER=media DIRECTFIN_LISTEN=127.0.0.1:8096
read -rs -p 'Media password (12+ characters): ' DIRECTFIN_PASSWORD; echo
export DIRECTFIN_PASSWORD
export DIRECTFIN_TOKEN_SECRET=$(openssl rand -hex 32)
./directfin
```

For ongoing operation, configure a service supervisor (e.g. systemd) with a private environment file and a persistent password/secret; allow at least the configured graceful shutdown timeout before force-killing the process. Keep the binary and media unmodifiable by the service account where practical.

To build from source, use a currently supported, patched Go toolchain and the corresponding release source:

```sh
go test ./...
CGO_ENABLED=0 go build -trimpath -o directfin ./cmd/directfin
./directfin --version
```

A plain local build reports its development version. Official release builds embed the exact release version via linker flags.

## Upgrading and rollback

Preserve `.env`, mount paths, server ID and optional cache across upgrades. Review the [changelog](../CHANGELOG.md) and select a published exact image version using `DIRECTFIN_IMAGE` in `.env`, or use `latest` if you intentionally track the stable channel. Pull before recreating:

```sh
docker compose pull
docker compose up -d --force-recreate
docker compose exec directfin /directfin --version
curl -f http://127.0.0.1:8096/readyz
```

Check playback and metrics; in-progress streams may be interrupted during upgrades. To roll back, restore the previous exact image reference and recreate the service. Cache is optional and can be rebuilt (stop Directfin before deleting cache files). No database migration is needed in single-user mode. Multiuser schema v7 requires a separate identity backup and a compatible binary; see [upgrade and rollback](multiuser.md#upgrade-and-rollback). Do not remove or change media directories during an upgrade. See [configuration](configuration.md#operations) for health endpoints, logs and scan behavior.

The official source archives are available with each release; see [AGPL source availability](source-availability.md) for distributing or hosting modified versions.
