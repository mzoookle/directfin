# Multiuser library permissions — Phase 6a

Library permissions are enforced on authenticated Jellyfin, Emby, Subsonic/OpenSubsonic and browser requests. Plex, Chromecast and DLNA remain disabled in multiuser mode.

## Policy

Each member has an independent allow mask for Movies (1), TV Shows (2), Local Music (4), and Remote Music (8). A missing record defaults to all four (15), including existing and newly provisioned accounts. A stored zero explicitly grants no categories. Administrators always have full library access and cannot be changed from the member dashboard. If an account is promoted through OIDC, its stored member policy is retained but not applied while it is an administrator. Demotion restores the member policy.

Administrators can set a member's flags through the Administration page under **Library permissions**. Saving advances the account revision and invalidates existing browser and Jellyfin/Emby sessions and associated grants. App passwords and OpenSubsonic API keys are preserved; they authenticate with the current policy. The change is transactional and uses the existing CSRF, role, session, and stale-revision checks. No change to other members' sessions or credentials occurs.

The policy is independent of protocol and credentials, not a filesystem ACL. This phase does not add folder-level permissions, track-level permissions, new metadata types or protocol-specific settings. Future protocol handlers must resolve the authenticated principal, call `Service.LibraryAccess`, and fail closed on lookup errors. The policy is read with the current account revision and disabled status in one consistent database snapshot. Do not accept a principal assembled from client parameters. Phase 6a.2 enforces filtering in metadata, searches, direct ID access, artwork, lyrics, remote discovery and stream requests; already-open streams will not be forcibly interrupted.

## Migration

Back up the identity database before starting the new binary. Schema 7 adds `library_permissions_v7` (bbolt) or `directfin_identity_library_permissions` (PostgreSQL). Existing records need no backfill. Old binaries reject schema 7. Restore a consistent backup with the matching earlier binary to roll back; do not edit the schema version manually. A missing v7 bbolt policy bucket is rejected rather than recreated. Invalid stored mask values cause errors, not full access.

There are no new environment variables, dependencies, or required services. Single-user mode still has no identity database requirement.

## Validation

Run `go test -race -count=1 -v ./internal/identity ./internal/api/webauth ./internal/server` with `DIRECTFIN_TEST_POSTGRES_URL` set to a disposable database. Verify `TestLibraryPermissionsBolt`, `TestLibraryPermissionsPostgres`, `TestBoltV6LibraryPermissionsMigration`, `TestLibraryPermissionActions` and `TestLibraryPermissionForm`. Verify saved checkboxes, member-only editing, explicit zero, session invalidation, and direct media route enforcement. See `multiuser-music-permissions.md` for the remaining protocol tests. Run the full regression suite before deploying.
