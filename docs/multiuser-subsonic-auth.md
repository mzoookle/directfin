# Multiuser music authentication foundation (Phase 5b.1)

This phase introduces schema v6 and the authentication core, **not** a live
Subsonic HTTP endpoint or credential UI. Keep `DIRECTFIN_API_SUBSONIC=false`,
`DIRECTFIN_REMOTE_MUSIC_ENABLED=false`, and `DIRECTFIN_API_CAST=false` in
multiuser mode. No new configuration or dependencies are required yet.

Back up the identity database before upgrading. bbolt adds `subsonic_keys_v6`;
PostgreSQL adds `directfin_identity_subsonic_keys` (user ID and 32-byte SHA-256
digest). Existing users, OIDC links, sessions and v5 app passwords are retained.
Older binaries cannot open v6; restore a pre-upgrade backup for rollback.

`SubsonicCredentials` manages one active API key and one independent app
password per account. A key is generated with 256 random bits; the opaque
`dfsk.` key includes the public account ID for indexed lookup. Only its digest
is stored; raw keys are returned once on rotation. The key is not an account
password, media session, or browser token. A second rotation replaces the
previous key. Revoking the key does not revoke the app password, and vice versa.
Both operations require a currently valid browser session and check it again
transactionally. The app password encryption key is unchanged.

`AuthenticateMusic` accepts exactly one of these parameter sets:

* `apiKey` (without `u`, `p`, `t`, or `s`)
* `u`, `p` (generated app password, optionally `enc:` + hex)
* `u`, `t`, `s` (MD5 token computed using the generated app password)

Authentication returns a principal only, never an app password or session.
The account and credential are read from a consistent database snapshot on
each call. Unknown/disabled users and invalid credentials are denied.
Malformed URL encoding and form bodies must be rejected by the future HTTP
adapter before calling this method. Do not log raw query strings or credentials.
The future adapter must map `ErrSubsonicConflict` to protocol error 43,
`ErrSubsonicKey` to 44, `ErrUnauthorized` to 40, and backend failures to a
redacted failure. It must implement public extension discovery and authenticated
`tokenInfo` before advertising `apiKeyAuthentication`, and avoid passing the
credentials to upstream services. HTTP requests will still require a separate
route allowlist and request limits. No music authorization is exposed by this
phase.

Application credentials are long-lived and independent of Directfin session
revisions. Session revocation or changing a media password does not delete
these records. Disabling an account blocks music authentication; re-enabling
it can restore access via still-existing app credentials. Rotate/revoke the
credentials themselves after suspected compromise. Administrator-wide music
credential revocation and profile controls are planned before enabling the API.
Already authorized requests are not interrupted by subsequent revocation.
Use verified TLS for production, especially for legacy password and token
authentication. Preserve the dedicated encryption key separately from backups.

## Validation

Set `DIRECTFIN_TEST_POSTGRES_URL` to a disposable PostgreSQL database. Run
`go test -race -count=1 -v ./internal/identity` and confirm both
`TestSubsonicAuthBolt` and `TestSubsonicAuthPostgres` actually run, along with
`TestBoltV5SubsonicKeysMigration`. Confirm the schema version is 6 after
startup and the previous v5 application passwords and existing sessions work.
