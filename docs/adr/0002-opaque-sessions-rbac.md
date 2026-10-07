# ADR 0002 - Opaque sessions, CSRF and ADMIN/STAFF RBAC

Date: 07/10/2026. Status: accepted.

## Decision

The Go API is the authorization boundary. Business routes require an authenticated principal and use a centralized route policy. `ADMIN` and `STAFF` may read inventory, products, orders and reservations and perform normal order/reservation operations. Inventory adjustment and product lifecycle mutation are `ADMIN` only.

Passwords use Argon2id. The server generates 32 random bytes for every session and returns the base64url representation only to the client. PostgreSQL stores only SHA-256 of those random bytes, together with user, client type, expiry and revocation state. No JWT or frontend signing secret is used.

Browser sessions use an HttpOnly, SameSite=Lax, Path=/ cookie; production also requires Secure. Unsafe cookie-authenticated requests require an exact allowed web Origin and a session-bound CSRF token in `X-CSRF-Token`. The CSRF token is derived with domain-separated SHA-256 from the opaque session and is kept only in React memory.

Capacitor uses a separate mobile login operation available only to the exact configured WebView origins. It returns an opaque bearer session. The app stores that token with `@aparajita/capacitor-secure-storage`: Android Keystore-backed AES-GCM storage and iOS Keychain with `whenUnlockedThisDeviceOnly`. The plugin is never called on web because its web fallback is not secure storage.

## Consequences

- Logout revokes the database row before client state is cleared.
- Expired, revoked, inactive-user and malformed sessions are rejected on every request.
- Browser and WebView origins are configured separately. CORS remains exact-origin and never uses wildcard credentials.
- UI role checks improve usability but do not grant permission.
- Administrators are provisioned explicitly with `dbtool create-user`; migrations and seeds contain no password.

## Rejected alternatives

- JWTs: revocation and role/status changes would require additional state and add no benefit to this single API.
- Browser token storage: localStorage, sessionStorage and IndexedDB expose long-lived credentials to JavaScript.
- SameSite-only CSRF defense: it is useful defense in depth but does not replace a request token and Origin validation.
