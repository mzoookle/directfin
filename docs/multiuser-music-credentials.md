# Multiuser music credentials — Phase 5a

This is the storage and credential-management foundation only. The music API,
remote music, web music and Cast remain disabled in multiuser mode. No HTTP
credential routes are mounted and no new environment variables are consumed yet.

Legacy Subsonic clients may authenticate with `t=md5(password+salt)` rather
than presenting the password itself. The server therefore needs a recoverable
app password (or a plaintext-equivalent secret) to validate arbitrary salts.
Never reuse or decrypt the primary Directfin/Keycloak password for this purpose.

`NewSubsonicCredentials` accepts a separate 64-hex-character (32-byte) encryption
key. Use a cryptographically random key, generated with `openssl rand -hex 32`,
and protect it separately from the database and `DIRECTFIN_TOKEN_SECRET`. Runtime
configuration and the profile UI will be wired in a later phase. The key is
never stored in the identity database. Do not log it, store it in source control,
or expose it to the browser. Retain it securely across restarts and backups.

Each rotation generates a random 32-byte secret, represented to the user as 64
lowercase hexadecimal characters. The persistence layer receives only a 61-byte
record: format version (1), nonce (12), ciphertext (32), GCM authentication tag
(16). AES-256-GCM binds the encrypted secret to the account ID and a fixed
protocol/version domain. A different key, modified record or substitution
between accounts is rejected. This protects a stolen database without the key,
not a compromised running server or a backup containing both the key and DB.

`Configured`, `Rotate` and `Revoke` require a live web session and recheck account
status, revision, protocol, session digest and expiration in the database
transaction. No user ID is accepted from the caller. Only successful `Rotate`
returns plaintext, once; it is not recoverable via the public service methods.
A later rotation replaces the existing credential (last committed rotation wins),
and revocation removes it. Neither action changes the primary media password or
revokes existing web/Jellyfin/Emby sessions. If the key is lost, affected app
passwords must be explicitly replaced; a wrong key fails the status check.
Database backups can retain historical ciphertext. Future music playback grants
must be bound to both current account revision and credential generation, and
legacy music authentication must recheck account status on every new request.

## Schema and rollout

Back up the dedicated identity database before opening with the new build.
Schema 5 adds `subsonic_credentials_v5` (bbolt) or `directfin_identity_subsonic`
(PostgreSQL). Existing accounts, primary passwords, OIDC links and sessions are
unchanged. The migration runs in the existing schema transaction. Older binaries
reject version 5; restore the pre-upgrade backup if rolling back. Single-user
operation still does not open the identity database.

Keep the existing multiuser API configuration. No `go get` or new runtime key
configuration is required for this phase. Run the following with a disposable
PostgreSQL database configured by `DIRECTFIN_TEST_POSTGRES_URL`:

```
go test -race -count=1 -v ./internal/identity
```

`TestSubsonicCredentialsBolt`, `TestSubsonicCredentialsPostgres` and
`TestBoltV4SubsonicMigration` exercise storage, encryption, account isolation,
rotation, revocation, existing session preservation and transactional rejection.
To validate a PostgreSQL v4-to-v5 migration, reuse a backed-up disposable v4
installation with existing accounts/sessions. Confirm schema version 5 and
that existing users and sessions still work. No manual SQL migration is needed.
