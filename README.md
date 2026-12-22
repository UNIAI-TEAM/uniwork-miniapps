# UniWork Miniapps

A miniapp puts the screens and actions of your own system into [UniWork](https://uniworkos.com) as a menu item: you describe them in a manifest, UniWork draws them and calls your API, and your server and data stay with you.

## Quick start

```bash
npx @uniworkos/app init sample-miniapp
cd sample-miniapp
npx @uniworkos/app dev --sample
npx @uniworkos/app check --sample
npx @uniworkos/app pack
```

You need Node.js 20 or newer. The CLI is in beta, and the full documentation at <https://uniworkos.com/docs/miniapps> opens with the next UniWork release.

## Sign-in templates (`auth-samples/`)

Each directory under `auth-samples/` is a runnable reference project showing how to add an OAuth 2.1 + PKCE S256 sign-in door on top of an existing application (with its own user table, login page, and protected API) so UniWork users can sign in with their own accounts.

| Directory | Stack | Library | Port |
| --- | --- | --- | --- |
| `auth-samples/node` | Node.js 22 | `oidc-provider` | `18101` |
| `auth-samples/dotnet` | .NET 8 / ASP.NET Core | `OpenIddict` | `18102` |
| `auth-samples/java-spring` | Java 21 / Spring Boot | Spring Authorization Server | `18103` |
| `auth-samples/php-laravel` | PHP 8.3 / Laravel 11 | Laravel Passport | `18104` |

Every template follows the same structure:

- An existing demo product ("Acme Desk") with its own `/login` form and user store.
- An OAuth 2.1 / OIDC layer joined to the existing session, with every integration point marked `UNIWORK-HOOK`.
- One pre-registered public `client_id` for UniWork (`UNIWORK_CLIENT_ID`, dynamic client registration disabled).
- Exact `redirect_uri` matching against one setting (`UNIWORK_REDIRECT_URI`), RFC 9207 `iss` in the authorization callback, PKCE S256 required, refresh tokens, and immediate access-token revocation.
- A `check.json` file so the shared compliance runner verifies every template against `uniwork-app check --auth`.

### Running the compliance suite

```bash
node scripts/check-auth-samples.mjs
# Or run a single template:
node scripts/check-auth-samples.mjs node
```

Set `UNIWORK_APP_BIN=/path/to/uniwork-app` if `uniwork-app` is not on your `PATH`.

## Release binaries

The CLI release binaries are not code-signed, so Windows and macOS may warn when you download one directly. The SHA-256 of each binary is listed on its release.

## License

MIT, see [LICENSE](./LICENSE).
