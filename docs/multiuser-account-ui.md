# Account interface refinements

The account and administration pages use a responsive two-column layout on
larger screens and a single column on smaller screens. Account navigation,
password controls, enabled API details, and account status labels use the same
Directfin branding. Disabled APIs remain unavailable.

Administrator member actions are grouped in expandable sections. The browser
asks for confirmation before changing account access, revoking sessions, or
resetting a password. These prompts are a usability guard, not a security
boundary: server-side authorization, CSRF validation, and revision checks are
unchanged. Without JavaScript the ordinary forms still work. Password reset
fields support explicit reveal and copy; the stored password is never shown.
The same script supports manual selection when clipboard access is unavailable.

No configuration, database migration, or new dependency is required.
Run `go test -race -count=1 -v ./internal/api/webauth ./internal/identity ./internal/server`
and `node --test tests/*.test.cjs`. Verify desktop/mobile layout, keyboard
navigation, cancelling confirmation prompts, and account isolation. Use a
disposable member account to test destructive actions.
