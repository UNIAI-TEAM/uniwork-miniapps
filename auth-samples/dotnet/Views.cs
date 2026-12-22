using System.Net;
using System.Text;

namespace AuthSampleDotnet;

public static class Views
{
    private static string E(string? value) => WebUtility.HtmlEncode(value ?? string.Empty);

    private static string Layout(string title, string body) => $$"""
        <!doctype html>
        <html lang="en">
        <head>
          <meta charset="utf-8">
          <title>{{E(title)}} — Acme Desk</title>
          <style>
            body { font-family: system-ui, sans-serif; max-width: 440px; margin: 48px auto; padding: 0 16px; color: #1f2937; }
            .card { border: 1px solid #e5e7eb; border-radius: 8px; padding: 24px; }
            label { display: block; margin-top: 12px; font-weight: 600; font-size: 14px; }
            input[type=email], input[type=password] { width: 100%; box-sizing: border-box; padding: 8px; margin-top: 4px; border: 1px solid #d1d5db; border-radius: 4px; }
            button { margin-top: 16px; padding: 10px 16px; border: 0; border-radius: 4px; cursor: pointer; font-weight: 600; }
            .primary { background: #2666d4; color: #fff; }
            .secondary { background: #e5e7eb; color: #111827; margin-left: 8px; }
            .error { color: #b91c1c; background: #fee2e2; padding: 8px 12px; border-radius: 4px; margin-bottom: 12px; }
          </style>
        </head>
        <body><div class="card">{{body}}</div></body>
        </html>
        """;

    public static string LoginPage(string returnTo, string csrfFieldName, string csrfToken, string? error = null)
    {
        var errHtml = string.IsNullOrEmpty(error) ? "" : $"""<div class="error">{E(error)}</div>""";
        return Layout("Sign in", $"""
            <h1>Acme Desk</h1>
            <p>Sign in with your existing Acme Desk account.</p>
            {errHtml}
            <form method="post" action="/login">
              <input type="hidden" name="{E(csrfFieldName)}" value="{E(csrfToken)}">
              <input type="hidden" name="returnTo" value="{E(returnTo)}">
              <label for="email">Email</label>
              <input id="email" name="email" type="email" required placeholder="alice@acme.example">
              <label for="password">Password</label>
              <input id="password" name="password" type="password" required>
              <button type="submit" class="primary">Sign in</button>
            </form>
            """);
    }

    public static string ConsentPage(string actionUrl, DemoUser user, string clientName, IEnumerable<string> scopes, IEnumerable<KeyValuePair<string, string>> hiddenFields)
    {
        var scopeItems = new StringBuilder();
        foreach (var s in scopes)
            scopeItems.Append($"<li><code>{E(s)}</code></li>");

        var hidden = new StringBuilder();
        foreach (var kv in hiddenFields)
            hidden.Append($"""<input type="hidden" name="{E(kv.Key)}" value="{E(kv.Value)}">""");

        return Layout("Authorize", $"""
            <h1>Authorize {E(clientName)}</h1>
            <p>Signed in as <strong>{E(user.Email)}</strong>.</p>
            <p>This application requests the following permissions:</p>
            <ul>{scopeItems}</ul>
            <form method="post" action="{E(actionUrl)}">
              {hidden}
              <button type="submit" name="decision" value="approve" class="primary">Allow</button>
              <button type="submit" name="decision" value="deny" class="secondary">Deny</button>
            </form>
            """);
    }

    public static string HomePage(DemoUser user, string csrfFieldName, string csrfToken) => Layout("Home", $"""
        <h1>Acme Desk</h1>
        <p>Signed in as <strong>{E(user.Name)}</strong> ({E(user.Email)}).</p>
        <form method="post" action="/logout">
          <input type="hidden" name="{E(csrfFieldName)}" value="{E(csrfToken)}">
          <button type="submit" class="secondary">Sign out</button>
        </form>
        """);
}
