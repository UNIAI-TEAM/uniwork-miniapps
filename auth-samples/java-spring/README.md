# Java Spring Sign-in Door Template (`Spring Authorization Server`)

Reference OAuth 2.1 / OIDC sign-in door built with **Java 21**, **Spring Boot 4.2.1**, and **Spring Authorization Server** (part of Spring Security 7), joined to an existing Spring Security form-login application ("Acme Desk").

## Run in one command

```bash
docker compose up --build
```

The server listens on `http://127.0.0.1:18103`.

Demo accounts, for your machine only:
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

## Before you go live

This template is a starting point, not a finished server.

- **Demo accounts.** Their passwords are public. Connect your own user table and delete them.
- **Storage.** The `InMemory…` services lose all tokens on a restart, which disconnects every UniWork user. Use `JdbcOAuth2AuthorizationService` and `JdbcOAuth2AuthorizationConsentService` with your database.
- **Keys.** `jwkSource()` makes a new key at every start. Load it from your secret store.
- **Addresses.** Serve it over https. Set `PUBLIC_URL` to that address, and `UNIWORK_REDIRECT_URI` to the one `npx @uniworkos/app check --auth` prints.
- **Login page.** The demo login does not limit wrong passwords. Yours has to.

## Verify compliance

From the repository root:

```bash
node scripts/check-auth-samples.mjs java-spring
```
