# Web + Capacitor login lifecycle verification (task: Đăng nhập trên Web và app WebView)

**Scope:** review the existing opaque-session/RBAC system, add regression tests, reject unsafe native API origins. This task does **not** introduce a second auth provider, JWT, OAuth or credential store.

## Changes / verification

- Native `createApiClient` now fails before any fetch when the packaged app lacks `VITE_API_URL`, or when the origin is HTTP, localhost/WebView, or contains credentials/paths. Web development retains the Vite same-origin proxy. A non-local HTTPS value is required, but unit tests cannot prove the actual backend is reachable from a phone.
- `LoginPage` guards synchronous duplicate submits, including Enter/form events before React's disabled button rerender.
- Playwright `auth-lifecycle.spec.ts` uses empty storageState and real provisioned ADMIN/STAFF accounts, not stubbed auth. It checks login UI, wrong-password generic error, deep-link return, refresh, second tab, logout/re-login, server-side revocation, STAFF UI/API 403, ADMIN action, CSRF negatives, and exact-origin Android/iOS bearer login/restore/revoke **at HTTP contract level**.
- Unit/Go integration coverage already exercises expired/revoked token recognition, secure-storage persistence/error handling, web CSRF, backend roles, cookie flags and AUTH_UNAVAILABLE. New Go test covers both configured WebView origins.
- Existing authenticated Playwright suite and `AuthProvider` are retained.

## Device-specific status (do not infer from viewport tests)

| Verification | State | Reason / required evidence |
| --- | --- | --- |
| Web UI with real Go API | PENDING CI | Run named E2E workflow on the task commit |
| Native origin HTTP contract (Android/iOS) | PENDING CI | API requests with both exact origins, no native app runtime |
| Native HTTPS reachable API URL | BLOCKED | Environment-specific `VITE_API_URL`, TLS domain and real device network path not provided |
| Android APK on emulator/physical phone | BLOCKED | No verified device+APK lifecycle run (install, login, restart, logout, expiry, offline→online) |
| iOS Simulator/iPhone | BLOCKED | Requires macOS + Xcode and device/simulator evidence |
| Transient 503 on real production-equivalent network | PARTIAL | Unit and HTTP middleware tested; real device offline/online not yet verified |

### Required native handoff evidence

1. Set `VITE_API_URL=https://<reachable-go-api-host>` at build time (public origin only, **no** tokens, passwords or API keys).
2. Configure exact `WEB_ORIGINS` for production browser HTTPS origin and `WEBVIEW_ORIGINS=https://localhost,capacitor://localhost` on the Go backend. Do not regard a forged Origin header as native device attestation.
3. Build and sync each platform with that public HTTPS origin; check actual app fetch destinations, certificate trust and any reverse-proxy cookie same-site configuration. Browser cookie authentication requires the production web origin to be truly compatible with SameSite + CSRF + CORS.
4. Record Git SHA, device/emulator name, OS version, APK/app version; verify native login, secure storage, force-close/restart restoration, server revocation/logout, expired token, offline/503 retry and no lost valid token.
5. Scan `dist`, Capacitor bundle and tracked files for accidental credentials without publishing secret values. `npm run check:secrets` is a naming-policy scan, not an exhaustive secret-detection guarantee. Marketplace/AI providers are not integrated, so their future credential protection is not verified.

**Task status:** PARTIAL/BLOCKED until native lifecycle and reachable HTTPS API have real device evidence. Do not set the Plan.xlsx task to `Đã xong` based solely on CI.
