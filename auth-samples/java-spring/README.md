# Java Spring Sign-in Door Template (`Spring Authorization Server`)

Reference OAuth 2.1 / OIDC sign-in door built with **Java 21**, **Spring Boot 3.4.3**, and **Spring Authorization Server** (from the Spring Boot 3.4.3 BOM), joined to an existing Spring Security form-login application ("Acme Desk").

## Run in one command

```bash
docker compose up --build
```

The server listens on `http://127.0.0.1:18103`.

Demo accounts:
- `alice@acme.example` / `demo-pass-123`
- `bob@acme.example` / `demo-pass-456`

## Configuration

| Env var | Default | Purpose |
| --- | --- | --- |
| `PORT` | `8080` | Internal HTTP port |
| `PUBLIC_URL` | `http://127.0.0.1:8080` | Public issuer URL advertised in `/.well-known/oauth-authorization-server` |
| `UNIWORK_CLIENT_ID` | `uniwork-miniapp` | Single pre-registered public `client_id` for UniWork (dynamic registration is disabled) |
| `UNIWORK_REDIRECT_URI` | `https://uniworkos.com/api/v1/integrations/oauth/callback/auth-sample.example` | Exact redirect URI registered for UniWork (`<callback base>/<host of token endpoint>`, RFC 9700 §4.4.2.2) |
| `TRUST_PROXY` | `false` | Forwarded headers (`X-Forwarded-*`, `Forwarded`) are ignored by default; set to `true` only behind a known reverse proxy that strips untrusted client headers |

## Integration points (`UNIWORK-HOOK`)

Search for `UNIWORK-HOOK` in [SecurityConfig.java](./src/main/java/com/uniworkos/samples/SecurityConfig.java) and [WebControllers.java](./src/main/java/com/uniworkos/samples/WebControllers.java):

1. `UNIWORK-HOOK:uniwork-client-config` — Configures the single pre-registered `UNIWORK_CLIENT_ID` and exact `UNIWORK_REDIRECT_URI`.
2. `UNIWORK-HOOK:session-user` — Connects Spring Security `UserDetailsService` to your existing user store.
3. `UNIWORK-HOOK:login-redirect` — Sends unauthenticated `/oauth/authorize` requests to your existing `/login` page.
4. `UNIWORK-HOOK:userinfo-claims` — Maps your user record to `sub`, `preferred_username`, `email`, and `name` in `/oauth/userinfo`.
5. `UNIWORK-HOOK:api-token-auth` — Validates Bearer reference tokens against `OAuth2AuthorizationService` (rejecting revoked tokens immediately) and checks `client_id` and `items.read` scope on `/v1/items`.

## Verify compliance

From the repository root:

```bash
node scripts/check-auth-samples.mjs java-spring
```
