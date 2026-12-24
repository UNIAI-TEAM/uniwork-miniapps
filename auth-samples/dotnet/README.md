# .NET Sign-in Door Template (`OpenIddict`)

Reference OAuth 2.1 / OIDC sign-in door built with **.NET 10**, **ASP.NET Core**, and **`OpenIddict` 7.10.1**, joined to an existing cookie-authenticated application ("Acme Desk").

## Run in one command

```bash
docker compose up --build
```

The server listens on `http://127.0.0.1:18102`.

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
| `TRUST_PROXY` | `false` | Forwarded headers (`X-Forwarded-*`) are ignored by default; set to `true` only behind a known reverse proxy that strips untrusted client headers |

## Integration points (`UNIWORK-HOOK`)

Search for `UNIWORK-HOOK` in [Program.cs](./Program.cs) to wire this template into your own application:

1. `UNIWORK-HOOK:uniwork-client-config` — Configures the single pre-registered `UNIWORK_CLIENT_ID` and exact `UNIWORK_REDIRECT_URI`.
2. `UNIWORK-HOOK:session-user` — Reads the currently signed-in user from your existing ASP.NET Core cookie authentication scheme.
3. `UNIWORK-HOOK:login-redirect` — Redirects unauthenticated `/oauth/authorize` requests to your existing `/login` page with `returnTo`.
4. `UNIWORK-HOOK:userinfo-claims` — Maps your user record to `sub`, `preferred_username`, `email`, and `name` claims.
5. `UNIWORK-HOOK:api-token-auth` — Validates Bearer reference tokens via OpenIddict (immediately rejecting revoked tokens) and verifies `azp` and `items.read` scope on `/v1/items`.

## Before you go live

This template is a starting point, not a finished server.

- **Demo accounts.** Their passwords are public. Connect your own user table and delete them.
- **Storage.** `UseInMemoryDatabase` loses all tokens on a restart, which disconnects every UniWork user. Use the EF Core provider of your database.
- **Keys.** `AddEphemeralEncryptionKey` and `AddEphemeralSigningKey` make new keys at every start. Use `AddEncryptionCertificate` and `AddSigningCertificate`, and keep the ASP.NET Core Data Protection keys, which protect the login cookie.
- **https.** `DisableTransportSecurityRequirement` lets the container speak http behind your https proxy. Remove it when the server speaks https itself.
- **Addresses.** Serve it over https. Set `PUBLIC_URL` to that address, and `UNIWORK_REDIRECT_URI` to the one `npx @uniworkos/app check --auth` prints.
- **Login page.** The demo login does not limit wrong passwords. Yours has to.

## Verify compliance

From the repository root:

```bash
node scripts/check-auth-samples.mjs dotnet
```
