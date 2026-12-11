# Multiuser Directfin on Incus

Use the same OCI image as Compose through your existing Incus/Buildah or incus-compose workflow. For account setup, secrets, PostgreSQL, OIDC and proxy routing see the [multiuser guide](multiuser.md). The image runs `/directfin` as UID/GID 65532, has no shell and contains the public CA bundle. No privileged container, transcoder, extra mandatory service or added capabilities are needed.

## Configuration example

The following is a **native Incus instance configuration fragment**, not a complete `incus-compose` file or a launch command. Merge it into the existing instance configuration via your normal deployment workflow (e.g. `incus config edit`), retaining its root disk, OCI entry point, NIC, resource limits and project settings. Replace all paths, example origin and secrets. Do not commit the resulting secret-bearing configuration. The syntax of incus-compose wrappers and OCI import workflows varies; this is not a guarantee of compatibility with a particular wrapper.

```yaml
config:
  environment.DIRECTFIN_MULTIUSER_ENABLED: "true"
  environment.DIRECTFIN_DATABASE_DRIVER: bbolt
  environment.DIRECTFIN_DATA_DIR: /data
  environment.DIRECTFIN_TOKEN_SECRET: REPLACE_WITH_RANDOM_64_HEX
  environment.DIRECTFIN_WEB_ORIGIN: https://directfin.example.net
  environment.DIRECTFIN_API_JELLYFIN: "true"
  environment.DIRECTFIN_API_EMBY: "true"
  environment.DIRECTFIN_EMBY_LISTEN: "off"
  environment.DIRECTFIN_API_WEB: "true"
  environment.DIRECTFIN_API_SUBSONIC: "true"
  environment.DIRECTFIN_SUBSONIC_ENCRYPTION_KEY: REPLACE_WITH_INDEPENDENT_RANDOM_64_HEX
  environment.DIRECTFIN_API_CAST: "false"
  environment.DIRECTFIN_API_PLEX: "false"
  environment.DIRECTFIN_API_DLNA: "false"
  environment.DIRECTFIN_PUBLIC_ARTWORK: "false"
  environment.DIRECTFIN_EMBY_PUBLIC_USER: "false"
  environment.DIRECTFIN_MOVIES: /media/movies
  environment.DIRECTFIN_TV: /media/tv
  environment.DIRECTFIN_MUSIC: /media/music
  environment.DIRECTFIN_SERVER_ID: directfin-multiuser
  environment.DIRECTFIN_LOCAL_LOGIN_ENABLED: "true"
  environment.DIRECTFIN_OIDC_ENABLED: "false"
  environment.DIRECTFIN_REMOTE_MUSIC_ENABLED: "false"
  environment.DIRECTFIN_WEB_ALLOW_INSECURE_HTTP: "false"
devices:
  movies:
    type: disk
    source: /srv/media/movies
    path: /media/movies
    readonly: "true"
  tv:
    type: disk
    source: /srv/media/tv
    path: /media/tv
    readonly: "true"
  music:
    type: disk
    source: /srv/media/music
    path: /media/music
    readonly: "true"
  identity:
    type: disk
    source: /srv/directfin/identity
    path: /data
```

The identity directory must already exist, be private (0700), writable by the container's mapped UID/GID 65532 and outside all media/cache directories. The file created inside is 0600. With an unprivileged instance the host-side owner may differ from 65532; use your existing Incus idmap or supported shifted storage approach. Do not make the instance privileged or chmod media/identity to world-writable to solve UID mappings. Keep optional `/cache` on a separate private writable disk device and set `environment.DIRECTFIN_CACHE_DIR: /cache` only if needed.

For PostgreSQL, change `environment.DIRECTFIN_DATABASE_DRIVER` to `postgres`, remove the identity device and `DIRECTFIN_DATA_DIR`, and supply `environment.DIRECTFIN_DATABASE_URL` privately using verified TLS. Permit the Directfin project/network to reach only the intended DB service. Do not publish the database or optional catalog port. Reuse your existing Invidious/catalog instance if desired; translate the relevant environment entries in the multiuser guide to `environment.DIRECTFIN_*` config keys. Enable Cast and OIDC only after configuring their origins and the proxy/client policies.

For initial account creation or maintenance, invoke `/directfin user ...` with the same environment and storage under UID/GID 65532. PostgreSQL permits concurrent CLI use; bbolt requires stopping the normal service first and using a one-off instance/process with the same identity volume, never two live writers. A stopped instance cannot be used with `incus exec`; use a dedicated maintenance workflow with its normal service entry point disabled or a trusted host binary with the same configuration and correct file access. Password commands read stdin; do not put passwords in Incus command arguments. The exact one-off launch mechanism is runtime-specific.

On an already running PostgreSQL-backed instance, `incus exec` can invoke the binary directly (no shell). Adjust project, instance and execution UID/GID for your deployment. For example in Bash:

```bash
read -r -s -p 'New Directfin admin password: ' PW; printf '\n'
printf '%s\n' "$PW" | incus exec directfin --user 65532 --group 65532 --cwd / -T -- /directfin user create admin admin
unset PW
```

See the [Incus exec reference](https://linuxcontainers.org/incus/docs/main/reference/manpages/incus/exec/) for flags. Test that the command inherits the instance's configured environment in your Incus workflow before performing account mutations. If not, use a maintenance process with the same private runtime configuration; do not expose secrets in command arguments. Keep the server ID, token secret, music key, database and mount paths stable across image recreation. Check `/healthz`, `/readyz`, profile login and permissions after changing deployments. Back up the identity database independently of Incus snapshots; a live bbolt filesystem copy is not the documented backup method.

If DLNA is needed, deploy a separate single-user instance in an appropriate trusted LAN-connected network, with a distinct server ID, secrets, cache and only intentionally shared media. Do not expose the multiuser instance through DLNA. See [single-user DLNA configuration](configuration.md#dlna).
