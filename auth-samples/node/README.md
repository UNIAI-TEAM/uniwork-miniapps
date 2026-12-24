# Node.js Sign-in Door Template (`oidc-provider`)

Reference OAuth 2.1 / OIDC sign-in door built with **Node.js 22**, **Express 4**, and **`oidc-provider` 9.16.3**, joined to an existing session-based application ("Acme Desk").

## Run in one command

```bash
docker compose up --build
```

The server listens on `http://127.0.0.1:18101`.

Demo accounts, for your machine only:
- `alice@acme.example` / `demo-pass-123`
- `bob@acme.example` / `demo-pass-456`

## Configuration

| Env var | Default | Purpose |
| --- | --- | --- |
| `PORT` | `8080` | Internal HTTP port |
| `PUBLIC_URL` | `http://127.0.0.1:8080` | Public issuer URL advertised in `/.well-known/openid-configuration` |
| `UNIWORK_CLIENT_ID` | `uniwork-miniapp` | Single pre-registered public `client_id` for UniWork (dynamic registration is disabled) |
| `UNIWORK_REDIRECT_URI` | `https://uniworkos.com/api/v1/integrations/oauth/callback/auth-sample.example` | Exact redirect URI registered for UniWork (`<callback base>/<host of token endpoint>`, RFC 9700 §4.4.2.2) |
| `TRUST_PROXY` | `false` | Forwarded headers (`X-Forwarded-*`, `Forwarded`) are ignored by default; set to `true` only behind a known reverse proxy that strips untrusted client headers |

## Integration points (`UNIWORK-HOOK`)

Search for `UNIWORK-HOOK` in [src/server.js](./src/server.js) to wire this template into your own application:

1. `UNIWORK-HOOK:uniwork-client-config` — Configures the single pre-registered `UNIWORK_CLIENT_ID` and exact `UNIWORK_REDIRECT_URI`.
2. `UNIWORK-HOOK:session-user` — Reads the currently signed-in user from your existing session cookie/store.
3. `UNIWORK-HOOK:login-redirect` — Redirects unauthenticated `/interaction/:uid` requests to your existing `/login` page with `returnTo`.
4. `UNIWORK-HOOK:userinfo-claims` — Maps your user record to `sub`, `preferred_username`, `email`, and `name` for `/oauth/userinfo`.
5. `UNIWORK-HOOK:api-token-auth` — Validates Bearer tokens on `/v1/items` against the live token store (rejecting revoked tokens and tokens from other clients immediately).

## Before you go live

This template is a starting point, not a finished server.

- **Demo accounts.** Their passwords are public. Connect your own user table and delete them.
- **Storage.** Sessions, codes and tokens are kept in memory. A restart signs everybody out and disconnects every UniWork user. Give `oidc-provider` an [adapter](https://github.com/panva/node-oidc-provider/blob/main/docs/README.md#adapter) for your database.
- **Keys.** `generateSigningJwk()` makes a new key at every start, and so does `COOKIE_SECRET` when it is not set. Load both from your secret store.
- **Addresses.** Serve it over https. Set `PUBLIC_URL` to that address, and `UNIWORK_REDIRECT_URI` to the one `npx @uniworkos/app check --auth` prints.
- **Login page.** The demo login does not limit wrong passwords. Yours has to.

## Verify compliance

From the repository root:

```bash
node scripts/check-auth-samples.mjs node
```
