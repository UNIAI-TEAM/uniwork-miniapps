import crypto from "node:crypto";
import cookieParser from "cookie-parser";
import express from "express";
import Provider from "oidc-provider";
import {
  authenticateUser,
  createSession,
  destroySession,
  findUserById,
  getSessionUser,
  listItemsForUser,
} from "./store.js";
import { renderConsentPage, renderHomePage, renderLoginPage } from "./views.js";

const PORT = Number(process.env.PORT || 8080);
const PUBLIC_URL = (process.env.PUBLIC_URL || `http://127.0.0.1:${PORT}`).replace(/\/+$/, "");

// UNIWORK-HOOK:uniwork-client-config
// Read UniWork's client_id and exact redirect_uri from environment settings.
// Dynamic client registration stays disabled; redirect_uri is matched literally (RFC 9700 §4.4.2.2).
const UNIWORK_CLIENT_ID = process.env.UNIWORK_CLIENT_ID || "uniwork-miniapp";
const UNIWORK_REDIRECT_URI =
  process.env.UNIWORK_REDIRECT_URI ||
  "https://uniworkos.com/api/v1/integrations/oauth/callback/auth-sample.example";

const OTHER_APP_CLIENT_ID = process.env.OTHER_APP_CLIENT_ID || "other-app";
const OTHER_APP_CLIENT_SECRET = (process.env.OTHER_APP_CLIENT_SECRET || "").trim();
const TRUST_PROXY = process.env.TRUST_PROXY === "true";

const COOKIE_SECRET = process.env.COOKIE_SECRET || crypto.randomBytes(32).toString("hex");
const SESSION_COOKIE = "acme_sid";
const CSRF_COOKIE = "acme_csrf";
const publicOrigin = new URL(PUBLIC_URL);
const IS_HTTPS = publicOrigin.protocol === "https:";

function generateSigningJwk() {
  const { privateKey } = crypto.generateKeyPairSync("rsa", { modulusLength: 2048 });
  const jwk = privateKey.export({ format: "jwk" });
  return { ...jwk, kid: "acme-demo-rs256", use: "sig", alg: "RS256" };
}

function isSafeReturnTo(target) {
  if (typeof target !== "string" || !target.startsWith("/") || target.startsWith("//")) {
    return false;
  }
  if (target.includes("\\") || /[\u0000-\u001f\u007f]/.test(target)) {
    return false;
  }
  try {
    return new URL(target, "https://local.invalid").origin === "https://local.invalid";
  } catch {
    return false;
  }
}

function timingSafeEqualStr(a, b) {
  if (typeof a !== "string" || typeof b !== "string") return false;
  const bufA = Buffer.from(a, "utf8");
  const bufB = Buffer.from(b, "utf8");
  if (bufA.length !== bufB.length) return false;
  return crypto.timingSafeEqual(bufA, bufB);
}

function signCsrfToken(token) {
  const sig = crypto.createHmac("sha256", COOKIE_SECRET).update(token).digest("base64url");
  return `${token}.${sig}`;
}

function extractVerifiedCsrfToken(cookieValue) {
  if (typeof cookieValue !== "string") return null;
  const dot = cookieValue.indexOf(".");
  if (dot <= 0) return null;
  const token = cookieValue.slice(0, dot);
  const expected = signCsrfToken(token);
  return timingSafeEqualStr(cookieValue, expected) ? token : null;
}

function ensureCsrfToken(req, res) {
  const existing = extractVerifiedCsrfToken(req.cookies[CSRF_COOKIE]);
  if (existing) return existing;
  const token = crypto.randomBytes(32).toString("base64url");
  res.cookie(CSRF_COOKIE, signCsrfToken(token), {
    httpOnly: true,
    sameSite: "lax",
    secure: IS_HTTPS,
    path: "/",
  });
  return token;
}

function verifyCsrf(req) {
  const cookieToken = extractVerifiedCsrfToken(req.cookies[CSRF_COOKIE]);
  const formToken = typeof req.body?._csrf === "string" ? req.body._csrf : "";
  if (!cookieToken || !formToken) return false;
  return timingSafeEqualStr(cookieToken, formToken);
}

function setHtmlSecurityHeaders(res) {
  res.setHeader("X-Frame-Options", "DENY");
  res.setHeader("Content-Security-Policy", "frame-ancestors 'none'");
  res.setHeader("Cache-Control", "no-store");
}

const clients = [
  {
    client_id: UNIWORK_CLIENT_ID,
    client_name: "UniWork Miniapp",
    // RFC 8252: native allows loopback http://127.0.0.1 redirects during local checks;
    // web enforces https:// in production. Exact string match is enforced below.
    application_type: UNIWORK_REDIRECT_URI.startsWith("http://") ? "native" : "web",
    grant_types: ["authorization_code", "refresh_token"],
    response_types: ["code"],
    redirect_uris: [UNIWORK_REDIRECT_URI],
    token_endpoint_auth_method: "none",
    scope: "openid profile email offline_access items.read",
  },
];
if (OTHER_APP_CLIENT_SECRET) {
  clients.push({
    client_id: OTHER_APP_CLIENT_ID,
    client_secret: OTHER_APP_CLIENT_SECRET,
    client_name: "Other App (Negative Test)",
    grant_types: ["client_credentials"],
    response_types: [],
    redirect_uris: [],
    token_endpoint_auth_method: "client_secret_post",
    scope: "other.read",
  });
}

const configuration = {
  clients,
  jwks: { keys: [generateSigningJwk()] },
  cookies: {
    keys: [COOKIE_SECRET],
    // oidc-provider requires SameSite=None before it enables POST authorization requests.
    long: { sameSite: "none" },
  },
  enableHttpPostMethods: true,
  scopes: OTHER_APP_CLIENT_SECRET
    ? ["openid", "profile", "email", "offline_access", "items.read", "other.read"]
    : ["openid", "profile", "email", "offline_access", "items.read"],
  claims: {
    openid: ["sub"],
    profile: ["name", "preferred_username"],
    email: ["email"],
  },
  pkce: {
    required: () => true,
    methods: ["S256"],
  },
  routes: {
    authorization: "/oauth/authorize",
    token: "/oauth/token",
    userinfo: "/oauth/userinfo",
    revocation: "/oauth/revoke",
    jwks: "/oauth/jwks",
  },
  ttl: {
    AccessToken: 60 * 60,
    // Every refresh hands out a new refresh token with this lifetime.
    RefreshToken: 30 * 24 * 60 * 60,
    // The consent itself. A person connects again after this time, however active they are.
    Grant: 365 * 24 * 60 * 60,
    ClientCredentials: 300,
  },
  features: {
    devInteractions: { enabled: false },
    registration: { enabled: false },
    revocation: { enabled: true },
    clientCredentials: { enabled: Boolean(OTHER_APP_CLIENT_SECRET) },
  },
  interactions: {
    url(ctx, interaction) {
      return `/interaction/${interaction.uid}`;
    },
  },
  // Issue refresh tokens for clients allowed refresh_token without requiring prompt=consent
  // (oidc-provider strips offline_access from code.scopes when prompt=consent is omitted).
  async issueRefreshToken(_ctx, client) {
    return client.grantTypeAllowed("refresh_token");
  },
  rotateRefreshToken: true,
  // UniWork calls your API long after the person closed the browser, so tokens do not end
  // with the browser session.
  async expiresWithSession() {
    return false;
  },
  // UNIWORK-HOOK:userinfo-claims
  // Map your existing user record to standard OIDC claims returned by /oauth/userinfo.
  async findAccount(ctx, id) {
    const user = findUserById(id);
    if (!user) return undefined;
    return {
      accountId: user.id,
      async claims() {
        return {
          sub: user.id,
          preferred_username: user.username,
          email: user.email,
          name: user.name,
        };
      },
    };
  },
};

const provider = new Provider(PUBLIC_URL, configuration);
provider.proxy = true;

const app = express();
app.set("trust proxy", TRUST_PROXY);
app.use(cookieParser());
const parseForm = express.urlencoded({ extended: false });

// Ignore untrusted forwarded headers by default by pinning them to PUBLIC_URL.
// Set TRUST_PROXY=true only behind a known reverse proxy that strips client-supplied headers.
app.use((req, _res, next) => {
  if (!TRUST_PROXY) {
    delete req.headers.forwarded;
    delete req.headers["x-forwarded-for"];
    req.headers["x-forwarded-proto"] = publicOrigin.protocol.replace(/:$/, "");
    req.headers["x-forwarded-host"] = publicOrigin.host;
  } else {
    req.headers["x-forwarded-proto"] = req.headers["x-forwarded-proto"] || publicOrigin.protocol.replace(/:$/, "");
    req.headers["x-forwarded-host"] = req.headers["x-forwarded-host"] || publicOrigin.host;
  }
  next();
});

app.get("/health", (_req, res) => {
  res.json({ status: "ok", service: "auth-sample-node" });
});

// --- Existing fake product ("Acme Desk") routes ---

app.get("/", (req, res) => {
  // UNIWORK-HOOK:session-user
  // Read the currently logged-in user from your existing session mechanism.
  const user = getSessionUser(req.cookies[SESSION_COOKIE]);
  if (!user) {
    return res.redirect("/login");
  }
  setHtmlSecurityHeaders(res);
  const csrfToken = ensureCsrfToken(req, res);
  return res.type("html").send(renderHomePage(user, csrfToken));
});

app.get("/login", (req, res) => {
  setHtmlSecurityHeaders(res);
  const csrfToken = ensureCsrfToken(req, res);
  const returnTo = isSafeReturnTo(req.query.returnTo) ? req.query.returnTo : "/";
  res.type("html").send(renderLoginPage({ returnTo, csrfToken }));
});

app.post("/login", parseForm, (req, res) => {
  if (!verifyCsrf(req)) {
    return res.status(403).type("text/plain").send("Invalid CSRF token");
  }
  const { email, password } = req.body || {};
  const returnTo = isSafeReturnTo(req.body?.returnTo) ? req.body.returnTo : "/";
  const user = authenticateUser(email, password);
  if (!user) {
    setHtmlSecurityHeaders(res);
    const csrfToken = ensureCsrfToken(req, res);
    return res.status(401).type("html").send(renderLoginPage({ returnTo, error: "Invalid email or password.", csrfToken }));
  }
  destroySession(req.cookies[SESSION_COOKIE]);
  const sid = createSession(user.id);
  res.cookie(SESSION_COOKIE, sid, { httpOnly: true, sameSite: "lax", secure: IS_HTTPS, path: "/" });
  return res.redirect(returnTo);
});

app.post("/logout", parseForm, (req, res) => {
  if (!verifyCsrf(req)) {
    return res.status(403).type("text/plain").send("Invalid CSRF token");
  }
  destroySession(req.cookies[SESSION_COOKIE]);
  res.clearCookie(SESSION_COOKIE, { path: "/", httpOnly: true, sameSite: "lax", secure: IS_HTTPS });
  res.redirect("/login");
});

// --- OAuth/OIDC interaction routes bridging the existing login page ---

app.get("/interaction/:uid", async (req, res, next) => {
  try {
    const details = await provider.interactionDetails(req, res);
    // UNIWORK-HOOK:session-user
    const user = getSessionUser(req.cookies[SESSION_COOKIE]);
    if (!user) {
      // UNIWORK-HOOK:login-redirect
      // Send unauthenticated users to the existing /login page, returning here after sign-in.
      return res.redirect(`/login?returnTo=${encodeURIComponent(`/interaction/${details.uid}`)}`);
    }

    if (details.prompt.name === "login") {
      await provider.interactionFinished(
        req,
        res,
        { login: { accountId: user.id } },
        { mergeWithLastSubmission: false }
      );
      return;
    }

    const requestedScopes = String(details.params.scope || "")
      .split(/\s+/)
      .filter(Boolean);
    const client = await provider.Client.find(details.params.client_id);
    setHtmlSecurityHeaders(res);
    const csrfToken = ensureCsrfToken(req, res);
    return res.type("html").send(
      renderConsentPage({
        uid: details.uid,
        user,
        clientName: client?.clientName || details.params.client_id,
        scopes: requestedScopes,
        csrfToken,
      })
    );
  } catch (err) {
    return next(err);
  }
});

app.post("/interaction/:uid/confirm", parseForm, async (req, res, next) => {
  try {
    if (!verifyCsrf(req)) {
      return res.status(403).type("text/plain").send("Invalid CSRF token");
    }
    const details = await provider.interactionDetails(req, res);
    const user = getSessionUser(req.cookies[SESSION_COOKIE]);
    if (!user) {
      return res.redirect(`/login?returnTo=${encodeURIComponent(`/interaction/${details.uid}`)}`);
    }

    if (req.body?.decision !== "approve") {
      await provider.interactionFinished(
        req,
        res,
        { error: "access_denied", error_description: "User denied the authorization request" },
        { mergeWithLastSubmission: false }
      );
      return;
    }

    const grant = details.grantId
      ? await provider.Grant.find(details.grantId)
      : new provider.Grant({ accountId: user.id, clientId: details.params.client_id });

    const scopes = String(details.params.scope || "").trim();
    if (scopes) {
      grant.addOIDCScope(scopes);
    }
    const grantId = await grant.save();
    await provider.interactionFinished(
      req,
      res,
      { consent: { grantId } },
      { mergeWithLastSubmission: true }
    );
  } catch (err) {
    return next(err);
  }
});

function validateAuthorizationParams(req, res, next) {
  const params = req.method === "POST" ? req.body || {} : req.query;
  if (params.client_id === UNIWORK_CLIENT_ID) {
    if (params.redirect_uri !== UNIWORK_REDIRECT_URI) {
      return res.status(400).json({
        error: "invalid_request",
        error_description: "redirect_uri does not match the registered URI",
      });
    }
    if (
      typeof params.code_challenge !== "string" ||
      !params.code_challenge ||
      params.code_challenge_method !== "S256"
    ) {
      return res.status(400).json({
        error: "invalid_request",
        error_description: "PKCE S256 code_challenge is required",
      });
    }
  }
  return next();
}

// oidc-provider keeps a browser session of its own, which knows nothing of a sign-out from your
// product. Drop it when it belongs to someone else than the person signed in now, or UniWork
// would receive a token of the previous person.
async function alignProviderSession(req, _res, next) {
  try {
    const params = req.method === "POST" ? req.body || {} : req.query;
    // UniWork sends prompt=login when a person wants to change accounts: sign the current one out,
    // so that your login page comes back.
    if (String(params.prompt || "").split(/\s+/).includes("login")) {
      destroySession(req.cookies[SESSION_COOKIE]);
    }
    const cookieName = provider.cookieName("session");
    const sessionId = req.cookies[cookieName];
    if (!sessionId) return next();
    const session = await provider.Session.find(sessionId);
    // UNIWORK-HOOK:session-user
    const user = getSessionUser(req.cookies[SESSION_COOKIE]);
    if (session?.accountId && session.accountId !== user?.id) {
      req.headers.cookie = req.headers.cookie
        .split(";")
        .filter((pair) => !pair.trim().startsWith(cookieName))
        .join(";");
    }
    return next();
  } catch (err) {
    return next(err);
  }
}

// Refuse methods outside GET/POST and enforce exact redirect_uri + PKCE S256 before oidc-provider runs.
app.use((req, res, next) => {
  if (req.path !== "/oauth/authorize") {
    return next();
  }
  if (req.method !== "GET" && req.method !== "POST") {
    res.setHeader("Allow", "GET, POST");
    return res.status(405).json({ error: "method_not_allowed" });
  }
  if (req.method === "POST") {
    return parseForm(req, res, (err) => {
      if (err) return next(err);
      return validateAuthorizationParams(req, res, () => alignProviderSession(req, res, next));
    });
  }
  return validateAuthorizationParams(req, res, () => alignProviderSession(req, res, next));
});

// --- Protected API endpoint ---

app.get("/v1/items", async (req, res) => {
  // UNIWORK-HOOK:api-token-auth
  // Validate the Bearer access token against oidc-provider's token store.
  // Revoked tokens and tokens belonging to another client are rejected immediately.
  const authHeader = req.headers.authorization || "";
  if (!authHeader.startsWith("Bearer ")) {
    return res.status(401).json({ error: "missing_token" });
  }
  const rawToken = authHeader.slice("Bearer ".length).trim();
  const token = await provider.AccessToken.find(rawToken);
  if (!token || token.isExpired) {
    return res.status(401).json({ error: "invalid_token" });
  }
  if (token.clientId !== UNIWORK_CLIENT_ID) {
    return res.status(403).json({ error: "invalid_client" });
  }
  if (!token.scopes.has("items.read")) {
    return res.status(403).json({ error: "insufficient_scope" });
  }
  const items = listItemsForUser(token.accountId);
  return res.json({ data: items, total: items.length });
});

// Mount oidc-provider (serves /.well-known/openid-configuration, /oauth/authorize, /oauth/token, /oauth/userinfo, /oauth/revoke).
app.use(provider.callback());

app.listen(PORT, "0.0.0.0", () => {
  console.log(`Acme Desk (Node.js oidc-provider) listening on port ${PORT}, issuer ${PUBLIC_URL}`);
});
