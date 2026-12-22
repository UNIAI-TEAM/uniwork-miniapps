# PHP Laravel Sign-in Door Template (`Laravel Passport`)

Reference OAuth 2.1 / OIDC sign-in door built with **PHP 8.3**, **Laravel 11.44.2**, and **Laravel Passport 12.4.1**, joined to an existing session-authenticated application ("Acme Desk").

## Run in one command

```bash
docker compose up --build
```

The server listens on `http://127.0.0.1:18104`.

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

Search for `UNIWORK-HOOK` in [routes/web.php](./routes/web.php), [app/Console/Commands/SeedDemo.php](./app/Console/Commands/SeedDemo.php), [app/Models/User.php](./app/Models/User.php), and [bootstrap/app.php](./bootstrap/app.php):

1. `UNIWORK-HOOK:uniwork-client-config` — Seeds the single pre-registered `UNIWORK_CLIENT_ID` and exact `UNIWORK_REDIRECT_URI` (with dynamic registration disabled).
2. `UNIWORK-HOOK:session-user` — Uses Laravel's existing `web` session guard and `users` table for authentication.
3. `UNIWORK-HOOK:login-redirect` — Sends unauthenticated `/oauth/authorize` requests to the existing `/login` page.
4. `UNIWORK-HOOK:userinfo-claims` — Maps the authenticated `User` model to `sub`, `preferred_username`, `email`, and `name` in `/oauth/userinfo`.
5. `UNIWORK-HOOK:api-token-auth` — Validates Bearer tokens via Laravel Passport (`auth:api` guard, rejecting revoked tokens immediately) and checks `client_id` and `items.read` scope on `/v1/items`.

## Verify compliance

From the repository root:

```bash
node scripts/check-auth-samples.mjs php-laravel
```
