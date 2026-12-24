using System.Security.Claims;
using Microsoft.AspNetCore;
using Microsoft.AspNetCore.Antiforgery;
using Microsoft.AspNetCore.Authentication;
using Microsoft.AspNetCore.Authentication.Cookies;
using Microsoft.AspNetCore.HttpOverrides;
using Microsoft.EntityFrameworkCore;
using OpenIddict.Abstractions;
using OpenIddict.Server;
using OpenIddict.Server.AspNetCore;
using OpenIddict.Validation.AspNetCore;
using static OpenIddict.Abstractions.OpenIddictConstants;

namespace AuthSampleDotnet;

public sealed class AppDbContext(DbContextOptions<AppDbContext> options) : DbContext(options);

public sealed class RevokeWholeSignIn(IOpenIddictTokenManager tokens)
    : IOpenIddictServerHandler<OpenIddictServerEvents.HandleRevocationRequestContext>
{
    public async ValueTask HandleAsync(OpenIddictServerEvents.HandleRevocationRequestContext context)
    {
        // The token was already checked: it is genuine and belongs to the client that sent it.
        if (context.GenericTokenPrincipal?.GetAuthorizationId() is not { Length: > 0 } signIn)
            return;

        var all = new List<object>();
        await foreach (var token in tokens.FindByAuthorizationIdAsync(signIn))
            all.Add(token);
        foreach (var token in all)
            await tokens.TryRevokeAsync(token);
    }
}

public static class Program
{
    public static async Task Main(string[] args)
    {
        var port = Environment.GetEnvironmentVariable("PORT") ?? "8080";
        var publicUrl = (Environment.GetEnvironmentVariable("PUBLIC_URL") ?? $"http://127.0.0.1:{port}").TrimEnd('/');
        var publicUri = new Uri(publicUrl);
        var isHttps = string.Equals(publicUri.Scheme, Uri.UriSchemeHttps, StringComparison.OrdinalIgnoreCase);

        // UNIWORK-HOOK:uniwork-client-config
        // Read UniWork's client_id and exact redirect_uri from environment settings.
        // Dynamic registration stays disabled; redirect_uri is compared literally (RFC 9700 §4.4.2.2).
        var uniworkClientId = Environment.GetEnvironmentVariable("UNIWORK_CLIENT_ID") ?? "uniwork-miniapp";
        var uniworkRedirectUri = Environment.GetEnvironmentVariable("UNIWORK_REDIRECT_URI")
            ?? "https://uniworkos.com/api/v1/integrations/oauth/callback/auth-sample.example";
        var otherAppClientId = Environment.GetEnvironmentVariable("OTHER_APP_CLIENT_ID") ?? "other-app";
        var otherAppClientSecret = (Environment.GetEnvironmentVariable("OTHER_APP_CLIENT_SECRET") ?? string.Empty).Trim();
        var hasOtherApp = !string.IsNullOrEmpty(otherAppClientSecret);
        var trustProxy = string.Equals(Environment.GetEnvironmentVariable("TRUST_PROXY"), "true", StringComparison.OrdinalIgnoreCase);

        var builder = WebApplication.CreateBuilder(args);
        builder.Logging.AddFilter("OpenIddict", LogLevel.Warning);
        builder.WebHost.UseUrls($"http://0.0.0.0:{port}");

        builder.Services.AddDbContext<AppDbContext>(options =>
        {
            options.UseInMemoryDatabase("acme-openiddict");
            options.UseOpenIddict();
        });

        builder.Services
            .AddAuthentication(CookieAuthenticationDefaults.AuthenticationScheme)
            .AddCookie(options =>
            {
                options.LoginPath = "/login";
                options.Cookie.Name = "acme_sid";
                options.Cookie.HttpOnly = true;
                options.Cookie.SameSite = SameSiteMode.Lax;
                options.Cookie.SecurePolicy = isHttps ? CookieSecurePolicy.Always : CookieSecurePolicy.SameAsRequest;
            });

        builder.Services.AddAntiforgery(options =>
        {
            options.Cookie.HttpOnly = true;
            options.Cookie.SameSite = SameSiteMode.Lax;
            options.Cookie.SecurePolicy = isHttps ? CookieSecurePolicy.Always : CookieSecurePolicy.SameAsRequest;
        });

        builder.Services.AddAuthorization();

        builder.Services.AddOpenIddict()
            .AddCore(options =>
            {
                options.UseEntityFrameworkCore()
                    .UseDbContext<AppDbContext>();
            })
            .AddServer(options =>
            {
                options.SetIssuer(new Uri(publicUrl + "/"));
                options.SetAuthorizationEndpointUris("oauth/authorize")
                    .SetTokenEndpointUris("oauth/token")
                    .SetUserInfoEndpointUris("oauth/userinfo")
                    .SetRevocationEndpointUris("oauth/revoke");

                options.AllowAuthorizationCodeFlow()
                    .RequireProofKeyForCodeExchange()
                    .AllowRefreshTokenFlow();

                if (hasOtherApp)
                {
                    options.AllowClientCredentialsFlow();
                }

                // Enforce PKCE S256 only (RFC 7636 / OAuth 2.1): remove plain from discovery
                // and reject omitted or non-S256 code_challenge_method before issuing a code.
                options.Configure(serverOptions =>
                {
                    serverOptions.CodeChallengeMethods.Remove(CodeChallengeMethods.Plain);
                });
                options.AddEventHandler<OpenIddictServerEvents.ValidateAuthorizationRequestContext>(handler =>
                    handler.UseInlineHandler(context =>
                    {
                        if (!string.Equals(context.Request.CodeChallengeMethod, CodeChallengeMethods.Sha256, StringComparison.Ordinal))
                        {
                            context.Reject(
                                error: Errors.InvalidRequest,
                                description: "The 'code_challenge_method' parameter must be 'S256'.");
                        }
                        return default;
                    }));

                // UniWork revokes the refresh token when a person disconnects. End the access tokens
                // of the same sign-in with it; OpenIddict revokes only the token it was sent.
                options.AddEventHandler<OpenIddictServerEvents.HandleRevocationRequestContext>(handler =>
                    handler.UseScopedHandler<RevokeWholeSignIn>());

                var scopes = new List<string>
                {
                    Scopes.OpenId,
                    Scopes.Profile,
                    Scopes.Email,
                    Scopes.OfflineAccess,
                    "items.read",
                };
                if (hasOtherApp)
                {
                    scopes.Add("other.read");
                }
                options.RegisterScopes(scopes.ToArray());

                // Use opaque reference access tokens backed by the token store so
                // POST /oauth/revoke invalidates access tokens immediately on /v1/items.
                options.UseReferenceAccessTokens()
                    .UseReferenceRefreshTokens();

                options.AddEphemeralEncryptionKey()
                    .AddEphemeralSigningKey();

                options.UseAspNetCore()
                    .EnableAuthorizationEndpointPassthrough()
                    .EnableTokenEndpointPassthrough()
                    .EnableUserInfoEndpointPassthrough()
                    .DisableTransportSecurityRequirement();
            })
            .AddValidation(options =>
            {
                options.UseLocalServer();
                options.UseAspNetCore();
            });

        var app = builder.Build();

        if (trustProxy)
        {
            var fwdOptions = new ForwardedHeadersOptions
            {
                ForwardedHeaders = ForwardedHeaders.XForwardedFor | ForwardedHeaders.XForwardedProto | ForwardedHeaders.XForwardedHost,
            };
            fwdOptions.KnownIPNetworks.Clear();
            fwdOptions.KnownProxies.Clear();
            app.UseForwardedHeaders(fwdOptions);
        }
        else
        {
            // Align request scheme/host with PUBLIC_URL and ignore untrusted forwarded headers by default.
            app.Use(async (ctx, next) =>
            {
                ctx.Request.Scheme = publicUri.Scheme;
                ctx.Request.Host = new HostString(publicUri.Authority);
                await next();
            });
        }

        app.UseAuthentication();
        app.UseAuthorization();

        // Seed pre-registered OAuth clients (dynamic registration is disabled).
        await using (var scope = app.Services.CreateAsyncScope())
        {
            var manager = scope.ServiceProvider.GetRequiredService<IOpenIddictApplicationManager>();
            if (await manager.FindByClientIdAsync(uniworkClientId) is null)
            {
                await manager.CreateAsync(new OpenIddictApplicationDescriptor
                {
                    ClientId = uniworkClientId,
                    ClientType = ClientTypes.Public,
                    ConsentType = ConsentTypes.Explicit,
                    DisplayName = "UniWork Miniapp",
                    RedirectUris = { new Uri(uniworkRedirectUri) },
                    Permissions =
                    {
                        Permissions.Endpoints.Authorization,
                        Permissions.Endpoints.Token,
                        Permissions.Endpoints.Revocation,
                        Permissions.GrantTypes.AuthorizationCode,
                        Permissions.GrantTypes.RefreshToken,
                        Permissions.ResponseTypes.Code,
                        Permissions.Scopes.Profile,
                        Permissions.Scopes.Email,
                        Permissions.Prefixes.Scope + Scopes.OfflineAccess,
                        Permissions.Prefixes.Scope + "items.read",
                    },
                    Requirements =
                    {
                        Requirements.Features.ProofKeyForCodeExchange,
                    },
                });
            }

            if (hasOtherApp && await manager.FindByClientIdAsync(otherAppClientId) is null)
            {
                await manager.CreateAsync(new OpenIddictApplicationDescriptor
                {
                    ClientId = otherAppClientId,
                    ClientSecret = otherAppClientSecret,
                    ClientType = ClientTypes.Confidential,
                    DisplayName = "Other App (Negative Test)",
                    Permissions =
                    {
                        Permissions.Endpoints.Token,
                        Permissions.GrantTypes.ClientCredentials,
                        Permissions.Prefixes.Scope + "other.read",
                    },
                });
            }
        }

        app.MapGet("/health", () => Results.Json(new { status = "ok", service = "auth-sample-dotnet" }));

        // --- Existing fake product ("Acme Desk") routes ---

        app.MapGet("/", async (HttpContext ctx, IAntiforgery antiforgery) =>
        {
            // UNIWORK-HOOK:session-user
            var auth = await ctx.AuthenticateAsync(CookieAuthenticationDefaults.AuthenticationScheme);
            var user = DemoStore.FindById(auth.Principal?.FindFirstValue(ClaimTypes.NameIdentifier));
            if (user is null)
                return Results.Redirect("/login");
            SetHtmlSecurityHeaders(ctx);
            var tokens = antiforgery.GetAndStoreTokens(ctx);
            return Results.Content(Views.HomePage(user, tokens.FormFieldName, tokens.RequestToken!), "text/html; charset=utf-8");
        });

        app.MapGet("/login", (HttpContext ctx, IAntiforgery antiforgery) =>
        {
            SetHtmlSecurityHeaders(ctx);
            var tokens = antiforgery.GetAndStoreTokens(ctx);
            var returnTo = SafeReturnTo(ctx.Request.Query["returnTo"].ToString());
            return Results.Content(Views.LoginPage(returnTo, tokens.FormFieldName, tokens.RequestToken!), "text/html; charset=utf-8");
        });

        app.MapPost("/login", async (HttpContext ctx, IAntiforgery antiforgery) =>
        {
            try
            {
                await antiforgery.ValidateRequestAsync(ctx);
            }
            catch (AntiforgeryValidationException)
            {
                return Results.StatusCode(StatusCodes.Status403Forbidden);
            }

            var form = await ctx.Request.ReadFormAsync();
            var email = form["email"].ToString();
            var password = form["password"].ToString();
            var returnTo = SafeReturnTo(form["returnTo"].ToString());

            var user = DemoStore.Authenticate(email, password);
            if (user is null)
            {
                SetHtmlSecurityHeaders(ctx);
                var tokens = antiforgery.GetAndStoreTokens(ctx);
                return Results.Content(Views.LoginPage(returnTo, tokens.FormFieldName, tokens.RequestToken!, "Invalid email or password."), "text/html; charset=utf-8", statusCode: 401);
            }

            var claims = new List<Claim>
            {
                new(ClaimTypes.NameIdentifier, user.Id),
                new(ClaimTypes.Email, user.Email),
                new(ClaimTypes.Name, user.Name),
            };
            var identity = new ClaimsIdentity(claims, CookieAuthenticationDefaults.AuthenticationScheme);
            await ctx.SignInAsync(CookieAuthenticationDefaults.AuthenticationScheme, new ClaimsPrincipal(identity));
            return Results.Redirect(returnTo);
        });

        app.MapPost("/logout", async (HttpContext ctx, IAntiforgery antiforgery) =>
        {
            try
            {
                await antiforgery.ValidateRequestAsync(ctx);
            }
            catch (AntiforgeryValidationException)
            {
                return Results.StatusCode(StatusCodes.Status403Forbidden);
            }

            await ctx.SignOutAsync(CookieAuthenticationDefaults.AuthenticationScheme);
            return Results.Redirect("/login");
        });

        // --- OAuth/OIDC passthrough endpoints ---

        app.MapMethods("/oauth/authorize", ["GET", "POST"], async (HttpContext ctx, IAntiforgery antiforgery) =>
        {
            var oidcReq = ctx.GetOpenIddictServerRequest()
                ?? throw new InvalidOperationException("OpenIddict request missing.");

            // UniWork sends prompt=login when a person wants to change accounts: sign the current one
            // out and come back without the parameter, so that your login page is shown.
            if (HttpMethods.IsGet(ctx.Request.Method) && oidcReq.HasPromptValue(PromptValues.Login))
            {
                await ctx.SignOutAsync(CookieAuthenticationDefaults.AuthenticationScheme);
                var withoutPrompt = QueryString.Create(ctx.Request.Query.Where(kv => kv.Key != Parameters.Prompt));
                return Results.Redirect($"/login?returnTo={Uri.EscapeDataString(ctx.Request.Path + withoutPrompt)}");
            }

            // UNIWORK-HOOK:session-user
            var auth = await ctx.AuthenticateAsync(CookieAuthenticationDefaults.AuthenticationScheme);
            var user = DemoStore.FindById(auth.Principal?.FindFirstValue(ClaimTypes.NameIdentifier));
            if (user is null)
            {
                // UNIWORK-HOOK:login-redirect
                var returnTo = ctx.Request.Path + ctx.Request.QueryString;
                return Results.Redirect($"/login?returnTo={Uri.EscapeDataString(returnTo)}");
            }

            if (HttpMethods.IsGet(ctx.Request.Method))
            {
                SetHtmlSecurityHeaders(ctx);
                var tokens = antiforgery.GetAndStoreTokens(ctx);
                var hidden = ctx.Request.Query
                    .Select(kv => new KeyValuePair<string, string>(kv.Key, kv.Value.ToString()))
                    .Append(new KeyValuePair<string, string>(tokens.FormFieldName, tokens.RequestToken!));
                var html = Views.ConsentPage(
                    "/oauth/authorize",
                    user,
                    oidcReq.ClientId ?? "UniWork",
                    oidcReq.GetScopes(),
                    hidden);
                return Results.Content(html, "text/html; charset=utf-8");
            }

            try
            {
                await antiforgery.ValidateRequestAsync(ctx);
            }
            catch (AntiforgeryValidationException)
            {
                return Results.StatusCode(StatusCodes.Status403Forbidden);
            }

            var form = await ctx.Request.ReadFormAsync();
            if (!string.Equals(form["decision"].ToString(), "approve", StringComparison.Ordinal))
            {
                return Results.Forbid(
                    properties: new AuthenticationProperties(new Dictionary<string, string?>
                    {
                        [OpenIddictServerAspNetCoreConstants.Properties.Error] = Errors.AccessDenied,
                        [OpenIddictServerAspNetCoreConstants.Properties.ErrorDescription] = "User denied the authorization request.",
                    }),
                    authenticationSchemes: [OpenIddictServerAspNetCoreDefaults.AuthenticationScheme]);
            }

            // UNIWORK-HOOK:userinfo-claims
            var identity = new ClaimsIdentity(
                authenticationType: OpenIddictServerAspNetCoreDefaults.AuthenticationScheme,
                nameType: Claims.Name,
                roleType: Claims.Role);

            identity.SetClaim(Claims.Subject, user.Id)
                .SetClaim(Claims.PreferredUsername, user.Username)
                .SetClaim(Claims.Email, user.Email)
                .SetClaim(Claims.Name, user.Name)
                .SetClaim(Claims.AuthorizedParty, oidcReq.ClientId);

            identity.SetScopes(oidcReq.GetScopes());
            identity.SetDestinations(claim => claim.Type switch
            {
                Claims.Name or Claims.PreferredUsername or Claims.Email or Claims.AuthorizedParty =>
                    [Destinations.AccessToken, Destinations.IdentityToken],
                _ => [Destinations.AccessToken],
            });

            return Results.SignIn(new ClaimsPrincipal(identity), properties: null, OpenIddictServerAspNetCoreDefaults.AuthenticationScheme);
        });

        app.MapPost("/oauth/token", async (HttpContext ctx) =>
        {
            var oidcReq = ctx.GetOpenIddictServerRequest()
                ?? throw new InvalidOperationException("OpenIddict request missing.");

            if (oidcReq.IsAuthorizationCodeGrantType() || oidcReq.IsRefreshTokenGrantType())
            {
                var result = await ctx.AuthenticateAsync(OpenIddictServerAspNetCoreDefaults.AuthenticationScheme);
                var sub = result.Principal?.GetClaim(Claims.Subject);
                var user = DemoStore.FindById(sub);
                if (user is null)
                {
                    return Results.Forbid(
                        properties: new AuthenticationProperties(new Dictionary<string, string?>
                        {
                            [OpenIddictServerAspNetCoreConstants.Properties.Error] = Errors.InvalidGrant,
                            [OpenIddictServerAspNetCoreConstants.Properties.ErrorDescription] = "The token is no longer valid.",
                        }),
                        authenticationSchemes: [OpenIddictServerAspNetCoreDefaults.AuthenticationScheme]);
                }

                var identity = new ClaimsIdentity(
                    result.Principal!.Claims,
                    authenticationType: OpenIddictServerAspNetCoreDefaults.AuthenticationScheme,
                    nameType: Claims.Name,
                    roleType: Claims.Role);

                identity.SetDestinations(claim => claim.Type switch
                {
                    Claims.Name or Claims.PreferredUsername or Claims.Email or Claims.AuthorizedParty =>
                        [Destinations.AccessToken, Destinations.IdentityToken],
                    _ => [Destinations.AccessToken],
                });

                return Results.SignIn(new ClaimsPrincipal(identity), properties: null, OpenIddictServerAspNetCoreDefaults.AuthenticationScheme);
            }

            if (hasOtherApp && oidcReq.IsClientCredentialsGrantType())
            {
                var identity = new ClaimsIdentity(OpenIddictServerAspNetCoreDefaults.AuthenticationScheme);
                identity.SetClaim(Claims.Subject, oidcReq.ClientId);
                identity.SetClaim(Claims.AuthorizedParty, oidcReq.ClientId);
                identity.SetScopes(oidcReq.GetScopes());
                identity.SetDestinations(_ => [Destinations.AccessToken]);
                return Results.SignIn(new ClaimsPrincipal(identity), properties: null, OpenIddictServerAspNetCoreDefaults.AuthenticationScheme);
            }

            return Results.BadRequest(new { error = Errors.UnsupportedGrantType });
        });

        app.MapGet("/oauth/userinfo", async (HttpContext ctx) =>
        {
            var auth = await ctx.AuthenticateAsync(OpenIddictValidationAspNetCoreDefaults.AuthenticationScheme);
            if (!auth.Succeeded || auth.Principal is null)
                return Results.Unauthorized();

            var user = DemoStore.FindById(auth.Principal.GetClaim(Claims.Subject));
            if (user is null)
                return Results.Unauthorized();

            return Results.Json(new
            {
                sub = user.Id,
                preferred_username = user.Username,
                email = user.Email,
                name = user.Name,
            });
        });

        // --- Protected API endpoint ---

        app.MapGet("/v1/items", async (HttpContext ctx) =>
        {
            // UNIWORK-HOOK:api-token-auth
            // Validate Bearer reference token via OpenIddict (checks live revocation status),
            // then enforce client_id == UNIWORK_CLIENT_ID and items.read scope.
            var auth = await ctx.AuthenticateAsync(OpenIddictValidationAspNetCoreDefaults.AuthenticationScheme);
            if (!auth.Succeeded || auth.Principal is null)
                return Results.Unauthorized();

            var azp = auth.Principal.GetClaim(Claims.AuthorizedParty);
            if (!string.Equals(azp, uniworkClientId, StringComparison.Ordinal) || !auth.Principal.HasScope("items.read"))
                return Results.Json(new { error = "insufficient_scope" }, statusCode: 403);

            var sub = auth.Principal.GetClaim(Claims.Subject);
            if (string.IsNullOrEmpty(sub))
                return Results.Unauthorized();

            var items = DemoStore.ListItemsForUser(sub);
            return Results.Json(new { data = items, total = items.Count });
        });

        await app.RunAsync();
    }

    private static void SetHtmlSecurityHeaders(HttpContext ctx)
    {
        ctx.Response.Headers["X-Frame-Options"] = "DENY";
        ctx.Response.Headers["Content-Security-Policy"] = "frame-ancestors 'none'";
        ctx.Response.Headers["Cache-Control"] = "no-store";
    }

    private static string SafeReturnTo(string? value)
    {
        if (string.IsNullOrEmpty(value) || !value.StartsWith('/') || value.StartsWith("//") || value.StartsWith("/\\"))
            return "/";
        if (value.Contains('\\') || value.Any(char.IsControl))
            return "/";
        return Uri.TryCreate(value, UriKind.Relative, out _) ? value : "/";
    }
}
