# Multiuser music authentication preview (Phase 5b.2)

This development phase connects schema-v6 music credentials to the account
profile and a separate HTTP authentication preview. It adds no schema migration
or third-party dependencies. Existing single-user Subsonic stays unchanged.

## Configuration

Keep your existing multiuser identity settings, database, private token secret,
web origin, local login or OIDC configuration. Enable the development preview:

```yaml
DIRECTFIN_MULTIUSER_ENABLED: "true"
DIRECTFIN_API_WEB: "true"
DIRECTFIN_API_SUBSONIC: "true"
DIRECTFIN_SUBSONIC_ENCRYPTION_KEY: "<independent output of openssl rand -hex 32>"
DIRECTFIN_REMOTE_MUSIC_ENABLED: "false"
DIRECTFIN_API_CAST: "false"
DIRECTFIN_API_PLEX: "false"
DIRECTFIN_API_DLNA: "false"
```

Generate the key separately from `DIRECTFIN_TOKEN_SECRET`, protect it like a
password, and retain it across restarts and alongside (but securely separate
from) database backups. Do not use the example placeholder literally. A wrong
key cannot decrypt existing application passwords; restore the original key.
If the original key is lost, an administrator can revoke affected member
credentials so users can generate replacements. Administrator accounts require
operator recovery; no encryption-key rotation workflow is provided yet. API key
digests do not depend on the encryption key.
No key is required when multiuser Subsonic is disabled. HTTPS remains required
unless the existing explicit HTTP development opt-in is used. HTTP is unsafe
for real credentials. Subsonic authentication parameters can appear in URLs;
redact query strings and credential-bearing form bodies in reverse-proxy logs.

## Profile

Open `/browse/auth/session` and select **Manage music credentials**. You can
also navigate directly to `/browse/auth/music`. Each account has one independent
app password and one API key. Generate each credential, copy it, and choose
Done. No existing plaintext can be retrieved. Rotating a credential replaces
that credential; revoking one does not change the other. Generation and
revocation require an active web session, exact Origin and a CSRF token. The
new value is returned in the POST response only, with no-store headers, not in
a URL. Do not refresh the result page; navigate back using Done. The form nonce
is rotated after generation. Music credential mutations preserve existing web,
Jellyfin and Emby sessions.

The administrator dashboard's member disable, revoke and password-reset actions
now atomically remove both music credentials as well as advancing the account
revision. Re-enabling through the dashboard does not restore deleted credentials.
The existing operator CLI `disable` only suspends authentication; it does not
permanently delete music credentials, and `enable` may restore their usability.
Use the administrator dashboard to revoke both credentials. Keycloak logout or
ordinary browser logout does not revoke persistent music credentials.

## HTTP endpoints

The preview accepts GET, HEAD and URL-encoded POST. Public extension discovery
advertises only `apiKeyAuthentication` version 1 (JSON/XML). Protected endpoints
are `ping`, `getLicense`, `getUser` (self only) and `tokenInfo` (API key only).
Credentials use the root server URL and `/rest/` prefix; `.view` is optional.
Use either `apiKey` alone, or `u` with `p`, `p=enc:...`, or `t` and `s`.
Mixed or duplicate credential parameters fail with code 43, invalid API keys
with 44, incorrect legacy credentials with 40, and cross-user getUser with 50.
Authentication storage failures return HTTP 503 without driver errors. Concurrent
authentication work is bounded; excess requests/failures can return HTTP 429.
No legacy shared-account fallback is possible. Browser cookies and media-client
session tokens are not music credentials. All other commands return an error,
including search, artwork, lyrics, streaming and playlist writes. The existing
music scanner may run when Subsonic is enabled; its index is not exposed yet.
`getUser` advertises no streaming/download role until Phase 5c. Full music client
setup is not an acceptance criterion for this preview.

Example, using a disposable development account and a private shell:

```bash
BASE=https://directfin.example.com
read -rs -p 'API key: ' MUSIC_KEY; printf '\n'
printf '%s' "$MUSIC_KEY" | curl -sS "$BASE/rest/tokenInfo.view" \
  --data-urlencode 'apiKey@-' --data-urlencode 'f=json' \
  --data-urlencode 'v=1.16.1' --data-urlencode 'c=directfin-test'
unset MUSIC_KEY
```

The returned username must be the actual owner. For app passwords, send `u`
and `p` instead of `apiKey`. API errors normally have HTTP 200 with status
`failed`; inspect the response body. Do not log raw credentials.

## Validation

Set `DIRECTFIN_TEST_POSTGRES_URL` to a disposable PostgreSQL database for the
integration tests. Run `go test -race -count=1 -v ./internal/config ./internal/identity ./internal/api/webauth ./internal/api/subsonic ./internal/server`.
New tests cover the config key requirements, browser forms and credential
management, preview protocol/response behavior, real bbolt/PostgreSQL runtime
integration and administrator revocation. Then run the normal Go, race, vet,
govulncheck and Node regression suites. Build and deploy only after validation.
