# UniWork Miniapps

A miniapp puts the screens and actions of your own system into [UniWork](https://uniworkos.com) as a menu item: you describe them in a manifest, UniWork draws them and calls your API, and your server and data stay with you.

> This is a beta. You can build, preview, check and pack a miniapp on your machine today. UniWork at uniworkos.com does not take miniapps yet.

## Quick start

```bash
npx @uniworkos/app init sample-miniapp
cd sample-miniapp
npx @uniworkos/app dev --sample
npx @uniworkos/app check --sample
npx @uniworkos/app pack
```

You need Node.js 20 or newer. `dev` opens a preview in your browser, and `--sample` answers with a built-in sample system, so you need no API of your own to start. `npx @uniworkos/app --help` lists the commands.

## An app with its own server

In the quick start UniWork calls an API you already have. If you want to write the code that answers instead, start an app with a server of its own. This needs version 0.1.0-beta.2 of the CLI or newer; `npx @uniworkos/app version` prints yours.

```bash
npx @uniworkos/app init my-app --runtime remote            # a server in Node.js
npx @uniworkos/app init my-app --runtime remote --lang go  # a server in Go
```

The README in the new folder has the commands to start the server and to open the app in the preview.

UniWork signs every call to such a server. Two libraries check the signature, hand your code a typed request, run a write that arrives twice only once, and call UniWork back:

| Language | Package | README |
| --- | --- | --- |
| Node.js 20 or newer | `@uniworkos/app-sdk` | [on npm](https://www.npmjs.com/package/@uniworkos/app-sdk) |
| Go 1.22 or newer | `github.com/UNIAI-TEAM/uniwork-miniapps/sdk/go/uniworkapp` | [on pkg.go.dev](https://pkg.go.dev/github.com/UNIAI-TEAM/uniwork-miniapps/sdk/go/uniworkapp) |

## Sign-in templates (`auth-samples/`)

People use a miniapp with their own account in your system, so your system needs an OAuth 2.1 sign-in. Each directory under `auth-samples/` is a small project that adds one, with PKCE S256, to an application that already has a user table and a login page.

| Directory | Stack | Library | Port |
| --- | --- | --- | --- |
| `auth-samples/node` | Node.js 22 | `oidc-provider` | `18101` |
| `auth-samples/dotnet` | .NET 10 / ASP.NET Core | `OpenIddict` | `18102` |
| `auth-samples/java-spring` | Java 21 / Spring Boot 4 | Spring Authorization Server | `18103` |
| `auth-samples/php-laravel` | PHP 8.4 / Laravel 13 | Laravel Passport | `18104` |

They run on your machine with `docker compose up --build`. They are starting points: the accounts, the storage and the keys are for a demo. The README of each lists what to change before you go live.

Every template follows the same structure:

- An existing demo product ("Acme Desk") with its own `/login` form and user store.
- An OAuth 2.1 / OIDC layer joined to the existing session, with every integration point marked `UNIWORK-HOOK`.
- One pre-registered public `client_id` for UniWork (`UNIWORK_CLIENT_ID`). Nobody can register another client, signed in or not.
- Exact `redirect_uri` matching against one setting (`UNIWORK_REDIRECT_URI`), RFC 9207 `iss` in the authorization callback, PKCE S256 required, and refresh tokens.
- Revoking either token ends the whole sign-in at once. UniWork revokes the refresh token when a person disconnects.
- A token always belongs to the person who is signed in to the product now, and `prompt=login` asks for the password again. UniWork sends that when a person changes accounts.
- A `check.json` file so the shared compliance runner verifies every template against `uniwork-app check --auth`.

### Running the compliance suite

You need Docker and Node.js 22.

```bash
npm install -g @uniworkos/app
node scripts/check-auth-samples.mjs
# Or run a single template:
node scripts/check-auth-samples.mjs node
```

Set `UNIWORK_APP_BIN=/path/to/uniwork-app` to use another build of the CLI.

## Release binaries

The CLI release binaries are not code-signed, so Windows and macOS may warn when you download one directly. The SHA-256 of each binary is listed on its release.

## License

MIT, see [LICENSE](./LICENSE).
