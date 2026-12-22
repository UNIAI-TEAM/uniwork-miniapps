export function escapeHtml(value) {
  return String(value ?? "")
    .replace(/&/g, "&amp;")
    .replace(/</g, "&lt;")
    .replace(/>/g, "&gt;")
    .replace(/"/g, "&quot;")
    .replace(/'/g, "&#39;");
}

function layout(title, body) {
  return `<!doctype html>
<html lang="en">
<head>
  <meta charset="utf-8">
  <title>${escapeHtml(title)} — Acme Desk</title>
  <style>
    body { font-family: system-ui, sans-serif; max-width: 440px; margin: 48px auto; padding: 0 16px; color: #1f2937; }
    .card { border: 1px solid #e5e7eb; border-radius: 8px; padding: 24px; }
    label { display: block; margin-top: 12px; font-weight: 600; font-size: 14px; }
    input[type=email], input[type=password] { width: 100%; box-sizing: border-box; padding: 8px; margin-top: 4px; border: 1px solid #d1d5db; border-radius: 4px; }
    button { margin-top: 16px; padding: 10px 16px; border: 0; border-radius: 4px; cursor: pointer; font-weight: 600; }
    .primary { background: #2666d4; color: #fff; }
    .secondary { background: #e5e7eb; color: #111827; margin-left: 8px; }
    .error { color: #b91c1c; background: #fee2e2; padding: 8px 12px; border-radius: 4px; margin-bottom: 12px; }
    ul { padding-left: 20px; }
  </style>
</head>
<body>
  <div class="card">
    ${body}
  </div>
</body>
</html>`;
}

export function renderLoginPage({ returnTo = "/", error = "", csrfToken = "" }) {
  const errHtml = error ? `<div class="error">${escapeHtml(error)}</div>` : "";
  return layout(
    "Sign in",
    `<h1>Acme Desk</h1>
    <p>Sign in with your existing Acme Desk account.</p>
    ${errHtml}
    <form method="post" action="/login">
      <input type="hidden" name="_csrf" value="${escapeHtml(csrfToken)}">
      <input type="hidden" name="returnTo" value="${escapeHtml(returnTo)}">
      <label for="email">Email</label>
      <input id="email" name="email" type="email" required autocomplete="username" placeholder="alice@acme.example">
      <label for="password">Password</label>
      <input id="password" name="password" type="password" required autocomplete="current-password">
      <button type="submit" class="primary">Sign in</button>
    </form>`
  );
}

export function renderConsentPage({ uid, user, clientName, scopes, csrfToken = "" }) {
  const scopeList = scopes.map((s) => `<li><code>${escapeHtml(s)}</code></li>`).join("");
  return layout(
    "Authorize",
    `<h1>Authorize ${escapeHtml(clientName)}</h1>
    <p>Signed in as <strong>${escapeHtml(user.email)}</strong>.</p>
    <p>This application requests the following permissions:</p>
    <ul>${scopeList}</ul>
    <form method="post" action="/interaction/${escapeHtml(uid)}/confirm">
      <input type="hidden" name="_csrf" value="${escapeHtml(csrfToken)}">
      <button type="submit" name="decision" value="approve" class="primary">Allow</button>
      <button type="submit" name="decision" value="deny" class="secondary">Deny</button>
    </form>`
  );
}

export function renderHomePage(user, csrfToken = "") {
  return layout(
    "Home",
    `<h1>Acme Desk</h1>
    <p>Signed in as <strong>${escapeHtml(user.name)}</strong> (${escapeHtml(user.email)}).</p>
    <form method="post" action="/logout">
      <input type="hidden" name="_csrf" value="${escapeHtml(csrfToken)}">
      <button type="submit" class="secondary">Sign out</button>
    </form>`
  );
}
