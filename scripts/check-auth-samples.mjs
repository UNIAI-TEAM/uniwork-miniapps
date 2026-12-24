#!/usr/bin/env node
/**
 * Builds each auth-samples/<name> container fresh, starts it on 127.0.0.1,
 * and runs `uniwork-app check --auth` against it (positive + negative cases).
 */
import { spawnSync } from "node:child_process";
import crypto from "node:crypto";
import fs from "node:fs";
import http from "node:http";
import os from "node:os";
import path from "node:path";
import { fileURLToPath } from "node:url";
import zlib from "node:zlib";

const __dirname = path.dirname(fileURLToPath(import.meta.url));
const repoRoot = path.resolve(__dirname, "..");
const samplesRoot = path.join(repoRoot, "auth-samples");
const authStepScript = path.join(__dirname, "auth-step.mjs");

function crc32(buf) {
  let c = 0xffffffff;
  for (let i = 0; i < buf.length; i++) {
    c ^= buf[i];
    for (let k = 0; k < 8; k++) c = (c >>> 1) ^ (0xedb88320 & -(c & 1));
  }
  return (c ^ 0xffffffff) >>> 0;
}

function pngChunk(type, data) {
  const typeBuf = Buffer.from(type, "ascii");
  const lenBuf = Buffer.alloc(4);
  lenBuf.writeUInt32BE(data.length, 0);
  const crcBuf = Buffer.alloc(4);
  crcBuf.writeUInt32BE(crc32(Buffer.concat([typeBuf, data])), 0);
  return Buffer.concat([lenBuf, typeBuf, data, crcBuf]);
}

function createSolidIconPng(size = 64) {
  const ihdr = Buffer.alloc(13);
  ihdr.writeUInt32BE(size, 0);
  ihdr.writeUInt32BE(size, 4);
  ihdr[8] = 8; // bit depth
  ihdr[9] = 2; // RGB
  const rowSize = 1 + size * 3;
  const raw = Buffer.alloc(rowSize * size);
  for (let y = 0; y < size; y++) {
    const off = y * rowSize;
    raw[off] = 0; // filter none
    for (let x = 0; x < size; x++) {
      raw[off + 1 + x * 3] = 0x26;
      raw[off + 2 + x * 3] = 0x66;
      raw[off + 3 + x * 3] = 0xd4;
    }
  }
  const idat = zlib.deflateSync(raw);
  return Buffer.concat([
    Buffer.from([137, 80, 78, 71, 13, 10, 26, 10]),
    pngChunk("IHDR", ihdr),
    pngChunk("IDAT", idat),
    pngChunk("IEND", Buffer.alloc(0)),
  ]);
}

/** The command that starts the CLI, as [program, ...first arguments]. */
function resolveUniworkApp() {
  if (process.env.UNIWORK_APP_BIN) {
    return [process.env.UNIWORK_APP_BIN];
  }
  if (process.platform !== "win32") {
    return ["uniwork-app"];
  }
  // npm installs a .cmd file on Windows, which Node.js does not start without a shell.
  const globalModules = spawnSync("npm root -g", { encoding: "utf8", shell: true }).stdout.trim();
  return [process.execPath, path.join(globalModules, "@uniworkos", "app", "bin", "uniwork-app.mjs")];
}

function discoverSamples(filterArgs) {
  if (!fs.existsSync(samplesRoot)) return [];
  const dirs = fs
    .readdirSync(samplesRoot, { withFileTypes: true })
    .filter((d) => d.isDirectory())
    .map((d) => d.name)
    .filter((name) => fs.existsSync(path.join(samplesRoot, name, "check.json")))
    .sort();
  if (filterArgs.length === 0) return dirs;
  const wanted = new Set(filterArgs);
  const matched = dirs.filter((d) => wanted.has(d));
  const missing = filterArgs.filter((w) => !dirs.includes(w));
  if (missing.length > 0) {
    throw new Error(`Unknown sample(s): ${missing.join(", ")}. Available: ${dirs.join(", ")}`);
  }
  return matched;
}

function runCmd(cmd, args, opts = {}) {
  const res = spawnSync(cmd, args, {
    encoding: "utf8",
    stdio: opts.capture ? "pipe" : "inherit",
    env: opts.env || process.env,
    cwd: opts.cwd || repoRoot,
  });
  return res;
}

function probeHttpOk(urlStr) {
  return new Promise((resolve, reject) => {
    const req = http.get(urlStr, { timeout: 2000 }, (res) => {
      res.resume();
      if (res.statusCode && res.statusCode >= 200 && res.statusCode < 300) {
        resolve();
      } else {
        reject(new Error(`HTTP ${res.statusCode}`));
      }
    });
    req.on("timeout", () => {
      req.destroy(new Error("timeout"));
    });
    req.on("error", reject);
  });
}

async function waitForHealth(url, timeoutSec) {
  const deadline = Date.now() + timeoutSec * 1000;
  let lastErr = "";
  while (Date.now() < deadline) {
    try {
      await probeHttpOk(url);
      return;
    } catch (err) {
      lastErr = err.message;
    }
    await new Promise((r) => setTimeout(r, 500));
  }
  throw new Error(`Container did not become healthy at ${url} within ${timeoutSec}s (${lastErr})`);
}

async function fetchOtherAppToken(baseUrl, otherApp, clientSecret) {
  if (!otherApp || !otherApp.tokenPath || !clientSecret) return "";
  const url = `${baseUrl}${otherApp.tokenPath}`;
  const body = new URLSearchParams({
    grant_type: "client_credentials",
    client_id: otherApp.clientId,
    client_secret: clientSecret,
    scope: otherApp.scope || "other.read",
  });
  const res = await fetch(url, {
    method: "POST",
    headers: {
      "Content-Type": "application/x-www-form-urlencoded",
      Accept: "application/json",
    },
    body: body.toString(),
  });
  if (!res.ok) {
    const text = await res.text();
    throw new Error(`Failed to obtain other-app token from ${url}: HTTP ${res.status} ${text.slice(0, 200)}`);
  }
  const data = await res.json();
  if (!data.access_token) {
    throw new Error(`other-app token response missing access_token`);
  }
  return data.access_token;
}

function writeTempMiniapp(tmpDir, cfg) {
  const host = cfg.manifestHost || "auth-sample.example";
  const clientId = cfg.clientId || "uniwork-miniapp";
  const scopes = cfg.scopes || ["openid", "profile", "email", "offline_access", "items.read"];
  const apiPath = cfg.apiPath || "/v1/items";

  const manifestYaml = `manifest_version: 1
key: auth-sample-${cfg.name}
name:
  vi: Mẫu cửa đăng nhập ${cfg.name}
  en: Auth Sample ${cfg.name}
description:
  vi: Miniapp kiểm thử cửa đăng nhập OAuth 2.1
  en: Verification miniapp for OAuth 2.1 sign-in door compliance
version: 1.0.0
icon: icon.png
theme:
  color: "#2666D4"
  corners: round
  density: default
  header: tinted
  charts: brand
runtime: declarative
allowed_hosts:
  - ${host}

connections:
  - key: main
    auth: oauth2
    owner: user
    oauth2:
      server_url: https://${host}
      client_id: ${clientId}
      scopes: [${scopes.join(", ")}]

actions:
  - name: list_items
    title: { vi: Danh sách mục, en: Items }
    description: Return demo items for the signed-in user.
    kind: read
    connection: main
    surfaces: [page, ask_uni]
    http:
      method: GET
      url: https://${host}${apiPath}
      response:
        rows: $.data
        total: $.total
        map:
          id: $.id
          title: $.title
          status: $.status

pages:
  - key: overview
    title: { vi: Tổng quan, en: Overview }
    icon: home
    menu: true
    blocks:
      - type: table
        title: { vi: Danh sách mục, en: Items }
        source: { action: list_items }
        row_key: id
        columns:
          - value: id
            label: { vi: Mã, en: ID }
          - value: title
            label: { vi: Tiêu đề, en: Title }
          - value: status
            label: { vi: Trạng thái, en: Status }
`;

  fs.writeFileSync(path.join(tmpDir, "manifest.yaml"), manifestYaml, "utf8");
  fs.writeFileSync(path.join(tmpDir, "icon.png"), createSolidIconPng(64));
}

const REQUIRED_PASS_CASES = [
  "auth_discover",
  "auth_register_or_client",
  "auth_signin",
  "auth_userinfo",
  "auth_refresh",
  "auth_reject_other_app_token",
  "auth_revoke",
  "auth_reject_code_reuse",
  "auth_reject_missing_pkce",
  "auth_reject_bad_redirect",
];

function decodeHtmlEntities(str) {
  return str
    .replace(/&amp;/g, "&")
    .replace(/&quot;/g, '"')
    .replace(/&#39;/g, "'")
    .replace(/&lt;/g, "<")
    .replace(/&gt;/g, ">");
}

function parseAttributes(tag) {
  const attrs = {};
  const re = /([a-zA-Z0-9_:-]+)(?:\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s>]+)))?/g;
  let m;
  while ((m = re.exec(tag)) !== null) {
    attrs[m[1].toLowerCase()] = decodeHtmlEntities(m[2] ?? m[3] ?? m[4] ?? "");
  }
  return attrs;
}

function parseForms(html) {
  const forms = [];
  const formRe = /<form\b([^>]*)>([\s\S]*?)<\/form>/gi;
  let fm;
  while ((fm = formRe.exec(html)) !== null) {
    const attrs = parseAttributes(fm[1]);
    const inputs = [];
    const inputRe = /<(input|button)\b([^>]*)>/gi;
    let im;
    while ((im = inputRe.exec(fm[2])) !== null) {
      inputs.push({ tag: im[1].toLowerCase(), attrs: parseAttributes(im[2]) });
    }
    forms.push({
      action: attrs.action || "",
      method: (attrs.method || "GET").toUpperCase(),
      inputs,
    });
  }
  return forms;
}

function csrfHiddenParams(forms) {
  const params = new URLSearchParams();
  const csrfNames = new Set(["_token", "_csrf", "__requestverificationtoken"]);
  for (const form of forms) {
    for (const input of form.inputs) {
      const name = (input.attrs.name || "").toLowerCase();
      if (input.attrs.type === "hidden" && csrfNames.has(name)) {
        params.append(input.attrs.name, input.attrs.value || "");
      }
    }
  }
  return params;
}

function makeCookieClient(baseUrl, manifestHost) {
  const jar = new Map();
  const localOrigin = new URL(baseUrl);
  const rewrite = (urlStr) => {
    try {
      const u = new URL(urlStr, baseUrl);
      if (u.hostname.toLowerCase() === manifestHost.toLowerCase()) {
        u.protocol = localOrigin.protocol;
        u.hostname = localOrigin.hostname;
        u.port = localOrigin.port;
        return u.toString();
      }
      return u.toString();
    } catch {
      return urlStr;
    }
  };
  const cookieHeader = () =>
    Array.from(jar.entries())
      .map(([k, v]) => `${k}=${v}`)
      .join("; ");
  const req = async function req(urlStr, opts = {}) {
    const headers = { ...(opts.headers || {}) };
    if (jar.size > 0) {
      headers.Cookie = cookieHeader();
    }
    const res = await fetch(rewrite(urlStr), { ...opts, headers, redirect: "manual" });
    const setCookies = typeof res.headers.getSetCookie === "function" ? res.headers.getSetCookie() : [];
    for (const raw of setCookies) {
      const first = raw.split(";")[0];
      const eq = first.indexOf("=");
      if (eq <= 0) continue;
      const k = first.slice(0, eq).trim();
      const v = first.slice(eq + 1).trim();
      if (v === "" || /Max-Age=0/i.test(raw)) jar.delete(k);
      else jar.set(k, v);
    }
    return res;
  };
  req.cookieHeader = cookieHeader;
  return req;
}

function rawHttpRequest(urlStr, { method = "GET", headers = {}, body = "" } = {}) {
  return new Promise((resolve, reject) => {
    const u = new URL(urlStr);
    const reqHeaders = { ...headers };
    if (body) {
      reqHeaders["Content-Length"] = Buffer.byteLength(body);
    }
    const req = http.request(
      {
        hostname: u.hostname,
        port: u.port,
        path: u.pathname + u.search,
        method,
        headers: reqHeaders,
        timeout: 5000,
      },
      (res) => {
        res.resume();
        resolve({
          status: res.statusCode || 0,
          location: String(res.headers.location || ""),
          allow: String(res.headers.allow || ""),
        });
      }
    );
    req.on("timeout", () => req.destroy(new Error("timeout")));
    req.on("error", reject);
    if (body) req.write(body);
    req.end();
  });
}

function checkClickjackingHeaders(res, label, failures) {
  const xfo = (res.headers.get("x-frame-options") || "").trim().toUpperCase();
  const csp = (res.headers.get("content-security-policy") || "").toLowerCase();
  if (xfo !== "DENY") {
    failures.push(`${label} missing X-Frame-Options: DENY (got ${xfo || "none"})`);
  }
  if (!csp.includes("frame-ancestors 'none'")) {
    failures.push(`${label} missing CSP frame-ancestors 'none' (got ${csp || "none"})`);
  }
}

async function discoverMetadata(baseUrl) {
  for (const p of ["/.well-known/oauth-authorization-server", "/.well-known/openid-configuration"]) {
    const res = await fetch(`${baseUrl}${p}`);
    if (res.ok) return await res.json();
  }
  throw new Error("Could not fetch OAuth discovery metadata");
}

function toLocalEndpoint(endpointUrl, baseUrl) {
  const u = new URL(endpointUrl);
  const local = new URL(baseUrl);
  u.protocol = local.protocol;
  u.hostname = local.hostname;
  u.port = local.port;
  return u.toString();
}

async function checkLoginAndConsentHeaders({ baseUrl, cfg, host, clientId, redirectUri }) {
  const failures = [];
  const meta = await discoverMetadata(baseUrl);
  const authzEndpoint = toLocalEndpoint(meta.authorization_endpoint, baseUrl);
  const scopes = (cfg.scopes || ["openid", "profile", "email", "offline_access", "items.read"]).join(" ");
  const steps = cfg.authSteps || {};
  const loginPath = steps.loginPath || "/login";
  const emailField = steps.emailField || "email";
  const passwordField = steps.passwordField || "password";

  const req = makeCookieClient(baseUrl, host);
  const loginGet = await req(`${baseUrl}${loginPath}`);
  checkClickjackingHeaders(loginGet, "GET /login", failures);
  const loginHtml = await loginGet.text();
  const loginForms = parseForms(loginHtml);
  if (loginForms.length === 0) {
    failures.push("GET /login rendered no form");
    return failures;
  }
  const loginParams = new URLSearchParams();
  for (const i of loginForms[0].inputs) {
    if (i.attrs.type === "hidden" && i.attrs.name) {
      loginParams.append(i.attrs.name, i.attrs.value || "");
    }
  }
  loginParams.set(emailField, cfg.testUser?.email || "");
  loginParams.set(passwordField, cfg.testUser?.password || "");
  const loginPost = await req(new URL(loginForms[0].action || loginPath, `${baseUrl}${loginPath}`).toString(), {
    method: "POST",
    headers: { "Content-Type": "application/x-www-form-urlencoded" },
    body: loginParams.toString(),
  });
  if (loginPost.status < 300 || loginPost.status >= 400) {
    failures.push(`pre-check login failed with HTTP ${loginPost.status}`);
    return failures;
  }

  const verifier = crypto.randomBytes(32).toString("base64url");
  const challenge = crypto.createHash("sha256").update(verifier).digest("base64url");
  const authStart = new URL(authzEndpoint);
  authStart.searchParams.set("response_type", "code");
  authStart.searchParams.set("client_id", clientId);
  authStart.searchParams.set("redirect_uri", redirectUri);
  authStart.searchParams.set("scope", scopes);
  authStart.searchParams.set("state", "probe-consent-headers");
  authStart.searchParams.set("code_challenge", challenge);
  authStart.searchParams.set("code_challenge_method", "S256");

  let curUrl = authStart.toString();
  let observedConsent = false;
  for (let hop = 0; hop < 8; hop++) {
    const res = await req(curUrl);
    if (res.status >= 300 && res.status < 400) {
      const loc = res.headers.get("location") || "";
      const nextUrl = new URL(loc, curUrl).toString();
      if (nextUrl.startsWith(redirectUri)) break;
      curUrl = nextUrl;
      continue;
    }
    const html = await res.text();
    const forms = parseForms(html);
    const isLogin = forms.some((f) => f.inputs.some((i) => i.attrs.type === "password"));
    if (!isLogin && forms.length > 0) {
      checkClickjackingHeaders(res, "consent page", failures);
      observedConsent = true;
    }
    break;
  }
  if (!observedConsent) {
    failures.push("consent page was not observed to verify clickjacking headers");
  }
  return failures;
}

async function runExtraSecurityProbes({ baseUrl, cfg, host, clientId, redirectUri, callbackPort }) {
  const failures = [];
  const meta = await discoverMetadata(baseUrl);
  const authzEndpoint = toLocalEndpoint(meta.authorization_endpoint, baseUrl);
  const tokenEndpoint = toLocalEndpoint(meta.token_endpoint, baseUrl);
  const revokeEndpoint = toLocalEndpoint(meta.revocation_endpoint, baseUrl);
  const scopes = (cfg.scopes || ["openid", "profile", "email", "offline_access", "items.read"]).join(" ");
  const steps = cfg.authSteps || {};
  const loginPath = steps.loginPath || "/login";
  const emailField = steps.emailField || "email";
  const passwordField = steps.passwordField || "password";
  const consentSubmitField = steps.consentSubmitField || "decision";
  const consentApproveValue = steps.consentApproveValue || "approve";

  // 1. Discovery metadata must not advertise PKCE plain.
  const methods = meta.code_challenge_methods_supported || [];
  if (!methods.includes("S256") || methods.includes("plain")) {
    failures.push(`code_challenge_methods_supported must be ["S256"] only (got ${JSON.stringify(methods)})`);
  }

  // 2. A valid POST authorization request must reach the normal login or consent boundary.
  {
    const postReq = makeCookieClient(baseUrl, host);
    const loginForPost = await postReq(`${baseUrl}${loginPath}`);
    const csrfParams = csrfHiddenParams(parseForms(await loginForPost.text()));
    const verifier = crypto.randomBytes(32).toString("base64url");
    const challenge = crypto.createHash("sha256").update(verifier).digest("base64url");
    const validPostParams = new URLSearchParams({
      response_type: "code",
      client_id: clientId,
      redirect_uri: redirectUri,
      scope: scopes,
      state: "positive-post",
      code_challenge: challenge,
      code_challenge_method: "S256",
    });
    for (const [k, v] of csrfParams) validPostParams.append(k, v);

    let currentUrl = authzEndpoint;
    let positiveRes = await postReq(authzEndpoint, {
      method: "POST",
      headers: { "Content-Type": "application/x-www-form-urlencoded" },
      body: validPostParams.toString(),
    });
    let hops = 0;
    while (positiveRes.status >= 300 && positiveRes.status < 400 && hops < 6) {
      const location = positiveRes.headers.get("location") || "";
      if (!location) {
        break;
      }
      const nextUrl = new URL(location, currentUrl).toString();
      if (nextUrl.startsWith(redirectUri)) {
        break;
      }
      currentUrl = nextUrl;
      positiveRes = await postReq(currentUrl);
      hops++;
    }

    if (positiveRes.status === 405) {
      failures.push("valid POST /oauth/authorize was rejected as an unsupported method (HTTP 405)");
    } else {
      const finalUrl = currentUrl;
      const html = positiveRes.status >= 200 && positiveRes.status < 300 ? await positiveRes.text() : "";
      const forms = parseForms(html);
      const reachedLogin = forms.some((f) => f.inputs.some((i) => i.attrs.type === "password" || i.attrs.name === passwordField));
      const reachedConsent = !reachedLogin && forms.length > 0;
      const location = positiveRes.headers.get("location") || "";
      const bypassedToCallback = location.startsWith(redirectUri) || finalUrl.startsWith(redirectUri);
      if (positiveRes.status < 200 || positiveRes.status >= 300 || bypassedToCallback || (!reachedLogin && !reachedConsent)) {
        failures.push(`valid POST /oauth/authorize did not reach the login or consent step (HTTP ${positiveRes.status}, final=${finalUrl}, location=${location})`);
      } else {
        console.log(`  [PASS] valid_post_authorize: valid form POST reached the ${reachedLogin ? "login" : "consent"} step`);
      }
    }
  }

  // 3. Authenticate session for OAuth probes.
  const req = makeCookieClient(baseUrl, host);
  const loginGet = await req(`${baseUrl}${loginPath}`);
  const loginHtml = await loginGet.text();
  const loginForms = parseForms(loginHtml);
  if (loginForms.length === 0) {
    failures.push("GET /login rendered no form");
    return failures;
  }
  const loginParams = new URLSearchParams();
  for (const i of loginForms[0].inputs) {
    if (i.attrs.type === "hidden" && i.attrs.name) {
      loginParams.append(i.attrs.name, i.attrs.value || "");
    }
  }
  loginParams.set(emailField, cfg.testUser?.email || "");
  loginParams.set(passwordField, cfg.testUser?.password || "");
  const loginPost = await req(new URL(loginForms[0].action || loginPath, `${baseUrl}${loginPath}`).toString(), {
    method: "POST",
    headers: { "Content-Type": "application/x-www-form-urlencoded" },
    body: loginParams.toString(),
  });
  if (loginPost.status < 300 || loginPost.status >= 400) {
    failures.push(`probe login failed with HTTP ${loginPost.status}`);
    return failures;
  }

  // 4. PKCE plain and omitted code_challenge_method must be rejected on GET and POST.
  const pkceQueryUrls = {};
  for (const variant of ["plain", "omitted"]) {
    const params = {
      response_type: "code",
      client_id: clientId,
      redirect_uri: redirectUri,
      scope: scopes,
      state: `pkce-${variant}`,
      code_challenge: "plain-verifier-value-that-must-be-rejected-1234567890",
    };
    if (variant === "plain") {
      params.code_challenge_method = "plain";
    }
    const u = new URL(authzEndpoint);
    for (const [k, v] of Object.entries(params)) u.searchParams.set(k, v);
    pkceQueryUrls[variant] = u.toString();

    const rGet = await req(u.toString());
    const locGet = rGet.headers.get("location") || "";
    const isErrorRedirect = rGet.status >= 300 && rGet.status < 400 && locGet.includes("error=");
    const isClientError = rGet.status >= 400 && rGet.status < 500;
    if (!isClientError && !isErrorRedirect) {
      failures.push(`GET PKCE ${variant} was not rejected (HTTP ${rGet.status}, location=${locGet})`);
    }

    const rPost = await req(authzEndpoint, {
      method: "POST",
      headers: { "Content-Type": "application/x-www-form-urlencoded" },
      body: new URLSearchParams(params).toString(),
    });
    const locPost = rPost.headers.get("location") || "";
    const isPostErrorRedirect = rPost.status >= 300 && rPost.status < 400 && locPost.includes("error=");
    const isPostClientError = rPost.status >= 400 && rPost.status < 500;
    if (!isPostClientError && !isPostErrorRedirect) {
      failures.push(`POST PKCE ${variant} was not rejected (HTTP ${rPost.status}, location=${locPost})`);
    }
  }

  // 5. Loopback redirect_uri with a different port must be rejected on GET and POST,
  //    and non-GET/POST methods (HEAD, OPTIONS, PUT, unknown) must be refused before any redirect.
  {
    const badRedirect = `http://127.0.0.1:${callbackPort + 55}/callback/${host}`;
    const portChallenge = crypto.createHash("sha256").update("verifier-port-check").digest("base64url");
    const badParams = {
      response_type: "code",
      client_id: clientId,
      redirect_uri: badRedirect,
      scope: scopes,
      state: "bad-port",
      code_challenge: portChallenge,
      code_challenge_method: "S256",
    };

    const uGet = new URL(authzEndpoint);
    for (const [k, v] of Object.entries(badParams)) uGet.searchParams.set(k, v);
    const rGet = await req(uGet.toString());
    const locGet = rGet.headers.get("location") || "";
    if (rGet.status !== 400 || locGet.startsWith(badRedirect)) {
      failures.push(`GET loopback port mismatch was not rejected with 400 (HTTP ${rGet.status}, location=${locGet})`);
    }

    const rPostForm = await req(authzEndpoint, {
      method: "POST",
      headers: { "Content-Type": "application/x-www-form-urlencoded" },
      body: new URLSearchParams(badParams).toString(),
    });
    const locPostForm = rPostForm.headers.get("location") || "";
    const allowedPostReject = [400, 403, 419];
    if (!allowedPostReject.includes(rPostForm.status) || locPostForm.startsWith(badRedirect) || locPostForm.includes("consent")) {
      failures.push(`POST (form) loopback port mismatch was not rejected (HTTP ${rPostForm.status}, location=${locPostForm})`);
    }

    const rPostQuery = await req(uGet.toString(), {
      method: "POST",
      headers: { "Content-Type": "application/x-www-form-urlencoded" },
      body: "",
    });
    const locPostQuery = rPostQuery.headers.get("location") || "";
    if (!allowedPostReject.includes(rPostQuery.status) || locPostQuery.startsWith(badRedirect) || locPostQuery.includes("consent")) {
      failures.push(`POST (query) loopback port mismatch was not rejected (HTTP ${rPostQuery.status}, location=${locPostQuery})`);
    }

    const uGood = new URL(authzEndpoint);
    uGood.searchParams.set("response_type", "code");
    uGood.searchParams.set("client_id", clientId);
    uGood.searchParams.set("redirect_uri", redirectUri);
    uGood.searchParams.set("scope", scopes);
    uGood.searchParams.set("state", "method-check");
    uGood.searchParams.set("code_challenge", portChallenge);
    uGood.searchParams.set("code_challenge_method", "S256");

    const allowedMethodReject = [400, 403, 404, 405, 501];
    const authCookie = req.cookieHeader();
    const methodCases = [
      ["unauth-good", uGood.toString(), {}],
      ["unauth-badport", uGet.toString(), {}],
      ["auth-badport", uGet.toString(), { Cookie: authCookie }],
      ["auth-pkce-plain", pkceQueryUrls.plain, { Cookie: authCookie }],
      ["auth-pkce-omitted", pkceQueryUrls.omitted, { Cookie: authCookie }],
    ];
    for (const method of ["HEAD", "OPTIONS", "PUT", "FOOBAR"]) {
      for (const [label, targetUrl, headers] of methodCases) {
        const res = await rawHttpRequest(targetUrl, { method, headers });
        if (!allowedMethodReject.includes(res.status) || res.location !== "") {
          failures.push(`${method} /oauth/authorize (${label}) was not refused before redirect (HTTP ${res.status}, location=${res.location})`);
        } else if (res.status === 405) {
          const allowed = res.allow.split(",").map((v) => v.trim().toUpperCase());
          if (!allowed.includes("GET") || !allowed.includes("POST")) {
            failures.push(`${method} /oauth/authorize (${label}) returned 405 without Allow: GET, POST (Allow=${res.allow || "none"})`);
          }
        }
      }
    }
  }

  // Helper: complete an S256 authorization code sign-in and return { access_token, refresh_token }.
  async function obtainTokenPair(state, client = req, user = cfg.testUser) {
    const verifier = crypto.randomBytes(32).toString("base64url");
    const challenge = crypto.createHash("sha256").update(verifier).digest("base64url");
    const authStart = new URL(authzEndpoint);
    authStart.searchParams.set("response_type", "code");
    authStart.searchParams.set("client_id", clientId);
    authStart.searchParams.set("redirect_uri", redirectUri);
    authStart.searchParams.set("scope", scopes);
    authStart.searchParams.set("state", state);
    authStart.searchParams.set("code_challenge", challenge);
    authStart.searchParams.set("code_challenge_method", "S256");

    let curUrl = authStart.toString();
    let method = "GET";
    let body = undefined;
    let headers = {};
    let authCode = "";

    for (let hop = 0; hop < 12; hop++) {
      const res = await client(curUrl, { method, body, headers });
      if (res.status >= 300 && res.status < 400) {
        const loc = res.headers.get("location") || "";
        const nextUrl = new URL(loc, curUrl).toString();
        if (nextUrl.startsWith(redirectUri)) {
          const cb = new URL(nextUrl);
          authCode = cb.searchParams.get("code") || "";
          break;
        }
        curUrl = nextUrl;
        method = "GET";
        body = undefined;
        headers = {};
        continue;
      }
      const html = await res.text();
      const forms = parseForms(html);
      if (forms.length === 0) {
        failures.push(`unexpected non-form page during consent probe (HTTP ${res.status} at ${curUrl})`);
        return null;
      }
      const isLogin = forms.some((f) => f.inputs.some((i) => i.attrs.type === "password"));
      const chosen = isLogin
        ? forms.find((f) => f.inputs.some((i) => i.attrs.type === "password"))
        : forms.find((f) =>
            f.inputs.some(
              (i) => i.attrs.name === consentSubmitField && (i.attrs.value === consentApproveValue || !i.attrs.value)
            )
          ) || forms[0];
      const params = new URLSearchParams();
      for (const i of chosen.inputs) {
        if (!i.attrs.name) continue;
        if (i.attrs.type === "hidden") params.append(i.attrs.name, i.attrs.value || "");
        else if (i.attrs.type === "checkbox" && "checked" in i.attrs) params.append(i.attrs.name, i.attrs.value || "on");
      }
      if (isLogin) {
        params.set(emailField, user?.email || "");
        params.set(passwordField, user?.password || "");
      } else {
        params.set(consentSubmitField, consentApproveValue);
      }
      curUrl = new URL(chosen.action || curUrl, curUrl).toString();
      method = chosen.method;
      body = params.toString();
      headers = { "Content-Type": "application/x-www-form-urlencoded" };
    }

    if (!authCode) {
      failures.push(`could not obtain authorization code for ${state}`);
      return null;
    }

    const tokRes = await fetch(tokenEndpoint, {
      method: "POST",
      headers: { "Content-Type": "application/x-www-form-urlencoded", Accept: "application/json" },
      body: new URLSearchParams({
        grant_type: "authorization_code",
        code: authCode,
        redirect_uri: redirectUri,
        client_id: clientId,
        code_verifier: verifier,
      }).toString(),
      redirect: "manual",
    });
    const tokData = await tokRes.json();
    if (!tokRes.ok || !tokData.access_token || !tokData.refresh_token) {
      failures.push(`token exchange failed in ${state} (HTTP ${tokRes.status})`);
      return null;
    }
    return tokData;
  }

  const apiUrl = `${baseUrl}${cfg.apiPath || "/v1/items"}`;

  // 5a. Unauthenticated /oauth/revoke must not redirect and must not revoke a valid access token.
  const tokUnauth = await obtainTokenPair("probe-revoke-unauth");
  if (tokUnauth) {
    const jwtParts = String(tokUnauth.access_token).split(".");
    const unauthToken =
      jwtParts.length === 3
        ? `${jwtParts[0]}.${jwtParts[1]}.${(jwtParts[2][0] === "A" ? "B" : "A") + jwtParts[2].slice(1)}`
        : tokUnauth.access_token;
    const revUnauthRes = await fetch(revokeEndpoint, {
      method: "POST",
      headers: { "Content-Type": "application/x-www-form-urlencoded" },
      body: new URLSearchParams({ token: unauthToken }).toString(),
      redirect: "manual",
    });
    if (revUnauthRes.status >= 300 && revUnauthRes.status < 400) {
      failures.push(`unauthenticated /oauth/revoke redirected instead of returning 4xx (HTTP ${revUnauthRes.status}, location=${revUnauthRes.headers.get("location") || ""})`);
    }
    const afterUnauth = await fetch(apiUrl, {
      headers: { Authorization: `Bearer ${tokUnauth.access_token}` },
      redirect: "manual",
    });
    if (afterUnauth.status !== 200) {
      failures.push(`unauthenticated revocation killed valid token (API returned HTTP ${afterUnauth.status})`);
    }

    // 5b. Forged JWT revocation with public client_id (each on its own isolated token pair).
    if (jwtParts.length === 3) {
      const tokTampered = await obtainTokenPair("probe-revoke-tampered-jwt");
      if (tokTampered) {
        const parts = String(tokTampered.access_token).split(".");
        const badSig = (parts[2][0] === "A" ? "B" : "A") + parts[2].slice(1);
        const tamperedJwt = `${parts[0]}.${parts[1]}.${badSig}`;
        await fetch(revokeEndpoint, {
          method: "POST",
          headers: { "Content-Type": "application/x-www-form-urlencoded" },
          body: new URLSearchParams({ token: tamperedJwt, client_id: clientId }).toString(),
          redirect: "manual",
        });
        const afterTampered = await fetch(apiUrl, {
          headers: { Authorization: `Bearer ${tokTampered.access_token}` },
          redirect: "manual",
        });
        if (afterTampered.status !== 200) {
          failures.push(`tampered-signature JWT revocation with public client_id killed valid token (API returned HTTP ${afterTampered.status})`);
        }
      }

      const tokAlgNone = await obtainTokenPair("probe-revoke-algnone-jwt");
      if (tokAlgNone) {
        const parts = String(tokAlgNone.access_token).split(".");
        const validB64Sig = Buffer.from("forged-signature-bytes").toString("base64url");
        const algNoneJwt = `eyJhbGciOiJub25lIn0.${parts[1]}.${validB64Sig}`;
        await fetch(revokeEndpoint, {
          method: "POST",
          headers: { "Content-Type": "application/x-www-form-urlencoded" },
          body: new URLSearchParams({ token: algNoneJwt, client_id: clientId }).toString(),
          redirect: "manual",
        });
        const afterAlgNone = await fetch(apiUrl, {
          headers: { Authorization: `Bearer ${tokAlgNone.access_token}` },
          redirect: "manual",
        });
        if (afterAlgNone.status !== 200) {
          failures.push(`alg=none forged JWT revocation with public client_id killed valid token (API returned HTTP ${afterAlgNone.status})`);
        }
      }
    }
  }

  // 5c. Standalone refresh_token revocation on an isolated token pair must invalidate refresh_token immediately.
  const tokB = await obtainTokenPair("probe-revoke-rt");
  if (tokB) {
    const revRt = await fetch(revokeEndpoint, {
      method: "POST",
      headers: { "Content-Type": "application/x-www-form-urlencoded" },
      body: new URLSearchParams({
        token: tokB.refresh_token,
        token_type_hint: "refresh_token",
        client_id: clientId,
      }).toString(),
      redirect: "manual",
    });
    if (!revRt.ok) {
      failures.push(`standalone refresh_token revocation returned HTTP ${revRt.status}`);
    }
    const refreshAfterRevoke = await fetch(tokenEndpoint, {
      method: "POST",
      headers: { "Content-Type": "application/x-www-form-urlencoded", Accept: "application/json" },
      body: new URLSearchParams({
        grant_type: "refresh_token",
        refresh_token: tokB.refresh_token,
        client_id: clientId,
      }).toString(),
      redirect: "manual",
    });
    if (refreshAfterRevoke.status < 400 || refreshAfterRevoke.status >= 500) {
      failures.push(`revoked refresh_token still minted a token (HTTP ${refreshAfterRevoke.status})`);
    }
    // UniWork revokes the refresh token only when a person disconnects, so that alone must end access.
    const accessAfterRevoke = await fetch(apiUrl, {
      headers: { Authorization: `Bearer ${tokB.access_token}` },
      redirect: "manual",
    });
    if (accessAfterRevoke.status !== 401) {
      failures.push(`the access token still worked after its refresh_token was revoked (API returned HTTP ${accessAfterRevoke.status})`);
    }
  }

  // 5d. After another person signs in to the product in the same browser, the sign-in door must
  //     issue a token for that person, not for the one who used the door before.
  if (cfg.otherUser) {
    const browser = makeCookieClient(baseUrl, host);
    const submitForm = async (pagePath, values) => {
      const page = await browser(`${baseUrl}${pagePath}`);
      const form = parseForms(await page.text())[0];
      if (!form) return page;
      const params = new URLSearchParams();
      for (const i of form.inputs) {
        if (i.attrs.type === "hidden" && i.attrs.name) params.append(i.attrs.name, i.attrs.value || "");
      }
      for (const [k, v] of Object.entries(values)) params.set(k, v);
      return browser(new URL(form.action || pagePath, `${baseUrl}${pagePath}`).toString(), {
        method: "POST",
        headers: { "Content-Type": "application/x-www-form-urlencoded" },
        body: params.toString(),
      });
    };
    const first = await obtainTokenPair("probe-first-person", browser);
    const signedOut = await submitForm("/", {});
    const signedIn = await submitForm(loginPath, {
      [emailField]: cfg.otherUser.email,
      [passwordField]: cfg.otherUser.password,
    });
    if (signedOut.status !== 302 && signedOut.status !== 303) {
      failures.push(`signing out of the product failed (HTTP ${signedOut.status})`);
    }
    if (signedIn.status < 300 || signedIn.status >= 400) {
      failures.push(`signing in as the second person failed (HTTP ${signedIn.status})`);
    }
    const second = first && (await obtainTokenPair("probe-second-person", browser, cfg.otherUser));
    if (second) {
      const who = await fetch(toLocalEndpoint(meta.userinfo_endpoint, baseUrl), {
        headers: { Authorization: `Bearer ${second.access_token}` },
        redirect: "manual",
      });
      const claims = who.ok ? await who.json() : {};
      if (claims.email !== cfg.otherUser.email) {
        failures.push(`the second person in the same browser got the token of ${claims.email || `nobody (HTTP ${who.status})`}`);
      }
    }

    // The first person's connection must outlive the second one's sign-in.
    if (first) {
      const renewed = await fetch(tokenEndpoint, {
        method: "POST",
        headers: { "Content-Type": "application/x-www-form-urlencoded", Accept: "application/json" },
        body: new URLSearchParams({
          grant_type: "refresh_token",
          refresh_token: first.refresh_token,
          client_id: clientId,
        }).toString(),
        redirect: "manual",
      });
      if (!renewed.ok) {
        failures.push(`the first person lost the connection when the second one signed in (HTTP ${renewed.status})`);
      }
    }

    // 5e. UniWork sends prompt=login when a person changes accounts: the password form must come back,
    //     although this person is signed in and has agreed before.
    {
      const url = new URL(authzEndpoint);
      const params = {
        response_type: "code",
        client_id: clientId,
        redirect_uri: redirectUri,
        scope: scopes,
        state: "probe-prompt-login",
        code_challenge: crypto.createHash("sha256").update("verifier-prompt-login").digest("base64url"),
        code_challenge_method: "S256",
        prompt: "login",
      };
      for (const [k, v] of Object.entries(params)) url.searchParams.set(k, v);
      let current = url.toString();
      let res = await browser(current);
      for (let hop = 0; hop < 8 && res.status >= 300 && res.status < 400; hop++) {
        current = new URL(res.headers.get("location") || "", current).toString();
        if (current.startsWith(redirectUri)) break;
        res = await browser(current);
      }
      const forms = parseForms(await res.text());
      if (!forms.some((f) => f.inputs.some((i) => i.attrs.type === "password"))) {
        failures.push(`prompt=login did not ask for the password again (HTTP ${res.status} at ${new URL(current).pathname})`);
      }
      const changed = await obtainTokenPair("probe-after-prompt-login", browser, cfg.testUser);
      if (!changed) failures.push("no sign-in was possible after prompt=login");
      await submitForm(loginPath, { [emailField]: cfg.otherUser.email, [passwordField]: cfg.otherUser.password });
    }

    // 5f. A person who is signed in to the product must not be able to register an OAuth client.
    const home = parseForms(await (await browser(`${baseUrl}/`)).text());
    const csrf = csrfHiddenParams(home);
    for (const registerPath of ["/oauth/clients", "/oauth/register", "/connect/register"]) {
      const body = new URLSearchParams(csrf);
      body.set("name", "Self-made client");
      body.set("redirect", "https://attacker.example/callback");
      const res = await browser(`${baseUrl}${registerPath}`, {
        method: "POST",
        headers: { "Content-Type": "application/x-www-form-urlencoded", Accept: "application/json" },
        body: body.toString(),
      });
      if (res.status < 400) {
        failures.push(`a signed-in person registered an OAuth client at ${registerPath} (HTTP ${res.status})`);
      }
    }
  }

  // 6. Untrusted X-Forwarded-* / Forwarded headers must not poison discovery or redirects.
  {
    const spoofHeaders = {
      "X-Forwarded-Host": "evil.example",
      "X-Forwarded-Proto": "http",
      Forwarded: "host=evil.example;proto=http",
    };
    for (const p of ["/.well-known/oauth-authorization-server", "/.well-known/openid-configuration"]) {
      const r = await fetch(`${baseUrl}${p}`, { headers: spoofHeaders, redirect: "manual" });
      if (r.ok) {
        const bodyText = await r.text();
        if (bodyText.includes("evil.example")) {
          failures.push(`spoofed forwarded headers poisoned ${p}`);
        }
      }
    }
    const uAuthz = new URL(authzEndpoint);
    uAuthz.searchParams.set("response_type", "code");
    uAuthz.searchParams.set("client_id", clientId);
    uAuthz.searchParams.set("redirect_uri", redirectUri);
    uAuthz.searchParams.set("scope", scopes);
    uAuthz.searchParams.set("state", "spoof-fwd");
    uAuthz.searchParams.set("code_challenge", crypto.createHash("sha256").update("verifier-fwd-check").digest("base64url"));
    uAuthz.searchParams.set("code_challenge_method", "S256");
    const rAuthz = await fetch(uAuthz.toString(), {
      headers: { ...spoofHeaders, Accept: "text/html" },
      redirect: "manual",
    });
    const locAuthz = rAuthz.headers.get("location") || "";
    if (locAuthz.includes("evil.example")) {
      failures.push(`spoofed forwarded headers hijacked unauthenticated /oauth/authorize redirect (location=${locAuthz})`);
    }
  }

  return failures;
}

async function checkSample(name, uniworkApp) {
  const sampleDir = path.join(samplesRoot, name);
  const checkJsonPath = path.join(sampleDir, "check.json");
  const cfg = JSON.parse(fs.readFileSync(checkJsonPath, "utf8"));
  const host = cfg.manifestHost || "auth-sample.example";
  const port = cfg.port;
  const containerPort = cfg.containerPort || 8080;
  const callbackPort = cfg.callbackPort;
  const healthPath = cfg.healthPath || "/health";
  const startupTimeoutSec = cfg.startupTimeoutSec || 90;
  const clientId = cfg.clientId || "uniwork-miniapp";
  const redirectUri = `http://127.0.0.1:${callbackPort}/callback/${host}`;

  const imageTag = `uniwork-auth-sample-${name}:check`;
  const containerName = `uniwork-auth-sample-${name}-${process.pid}`;
  const tmpDir = fs.mkdtempSync(path.join(os.tmpdir(), `uniwork-check-${name}-`));

  console.log(`\n=== [${name}] Building image ${imageTag} ===`);
  const buildRes = runCmd("docker", ["build", "-t", imageTag, sampleDir]);
  if (buildRes.status !== 0) {
    fs.rmSync(tmpDir, { recursive: true, force: true });
    return { name, ok: false, reason: `docker build exited with ${buildRes.status}` };
  }

  try {
    const otherAppSecret = cfg.otherApp ? crypto.randomBytes(24).toString("hex") : "";
    const dockerRunArgs = [
      "run",
      "-d",
      "--rm",
      "--name",
      containerName,
      "-p",
      `127.0.0.1:${port}:${containerPort}`,
      "-e",
      `PORT=${containerPort}`,
      "-e",
      `PUBLIC_URL=https://${host}`,
      "-e",
      `UNIWORK_CLIENT_ID=${clientId}`,
      "-e",
      `UNIWORK_REDIRECT_URI=${redirectUri}`,
    ];
    if (otherAppSecret) {
      dockerRunArgs.push("-e", `OTHER_APP_CLIENT_ID=${cfg.otherApp.clientId || "other-app"}`);
      dockerRunArgs.push("-e", `OTHER_APP_CLIENT_SECRET=${otherAppSecret}`);
    }
    for (const [k, v] of Object.entries(cfg.env || {})) {
      dockerRunArgs.push("-e", `${k}=${v}`);
    }
    dockerRunArgs.push(imageTag);

    console.log(`=== [${name}] Starting container on 127.0.0.1:${port} ===`);
    const startRes = runCmd("docker", dockerRunArgs, { capture: true });
    if (startRes.status !== 0) {
      return { name, ok: false, reason: `docker run failed: ${startRes.stderr || startRes.stdout}` };
    }

    const baseUrl = `http://127.0.0.1:${port}`;
    await waitForHealth(`${baseUrl}${healthPath}`, startupTimeoutSec);
    console.log(`=== [${name}] Healthy at ${baseUrl}${healthPath} ===`);

    // Check login & consent clickjacking headers before uniwork-app grants consent.
    const headerFailures = await checkLoginAndConsentHeaders({
      baseUrl,
      cfg,
      host,
      clientId,
      redirectUri,
    });

    const otherToken = await fetchOtherAppToken(baseUrl, cfg.otherApp, otherAppSecret);
    writeTempMiniapp(tmpDir, cfg);

    const tokenFile = path.join(tmpDir, "token.json");
    const stepCmd = `"${process.execPath}" "${authStepScript}" "${checkJsonPath}"`;

    const checkArgs = [
      "check",
      "--auth",
      "--offline-rules",
      "--json",
      "--dev-host",
      `${host}=${baseUrl}`,
      "--local-port",
      String(callbackPort),
      "--token-file",
      tokenFile,
      "--auth-step",
      stepCmd,
    ];
    if (otherToken) {
      checkArgs.push("--other-token", otherToken);
    }
    checkArgs.push(tmpDir);

    console.log(`=== [${name}] Running uniwork-app check --auth ===`);
    const checkRes = runCmd(uniworkApp[0], [...uniworkApp.slice(1), ...checkArgs], { capture: true });
    const rawOut = (checkRes.stdout || "").trim();
    const rawErr = (checkRes.stderr || "").trim();

    let report = null;
    try {
      report = JSON.parse(rawOut);
    } catch {
      console.error(`[${name}] Could not parse JSON report from uniwork-app:`);
      if (rawOut) console.error(rawOut);
      if (rawErr) console.error(rawErr);
      return { name, ok: false, reason: `invalid JSON output (exit ${checkRes.status})` };
    }

    const cases = report.auth || [];
    for (const c of cases) {
      const detail = c.message ? ` (${c.message})` : "";
      console.log(`  [${c.status.toUpperCase()}] ${c.code}: ${c.name}${detail}`);
    }

    const byCode = new Map(cases.map((c) => [c.code, c]));
    const failures = [...headerFailures];
    if (checkRes.status !== 0) {
      failures.push(`uniwork-app exited with ${checkRes.status}`);
    }
    if ((report.issues || []).some((i) => i.severity === "error")) {
      failures.push(`manifest errors: ${JSON.stringify(report.issues)}`);
    }
    for (const code of REQUIRED_PASS_CASES) {
      const c = byCode.get(code);
      if (!c) {
        failures.push(`missing required case ${code}`);
      } else if (c.status !== "pass") {
        failures.push(`${code} was ${c.status}: ${c.message || ""}`);
      }
    }
    if (report.door?.door?.can_register) {
      failures.push("dynamic client registration must be disabled");
    }
    if (report.door?.door?.issuer_in_answer !== true) {
      failures.push("authorization_response_iss_parameter_supported (RFC 9207) must be true");
    }

    if (failures.length === 0) {
      console.log(`=== [${name}] Running extra security probes ===`);
      const probeFailures = await runExtraSecurityProbes({
        baseUrl,
        cfg,
        host,
        clientId,
        redirectUri,
        callbackPort,
      });
      failures.push(...probeFailures);
    }

    if (failures.length > 0) {
      const logsRes = runCmd("docker", ["logs", "--tail", "60", containerName], { capture: true });
      if (logsRes.stdout || logsRes.stderr) {
        console.error(`--- [${name}] container logs ---`);
        console.error(logsRes.stdout + logsRes.stderr);
      }
      return { name, ok: false, reason: failures.join("; ") };
    }

    console.log(`=== [${name}] PASS (all ${REQUIRED_PASS_CASES.length} checks + security probes passed, dynamic registration off) ===`);
    return { name, ok: true };
  } finally {
    runCmd("docker", ["rm", "-f", containerName], { capture: true });
    fs.rmSync(tmpDir, { recursive: true, force: true });
  }
}

async function main() {
  const filterArgs = process.argv.slice(2).filter((a) => !a.startsWith("-"));
  const uniworkApp = resolveUniworkApp();
  const samples = discoverSamples(filterArgs);
  if (samples.length === 0) {
    console.error("No samples with check.json found under auth-samples/");
    process.exit(1);
  }
  console.log(`Using checker: ${uniworkApp.join(" ")}`);
  console.log(`Samples to check: ${samples.join(", ")}`);

  const results = [];
  for (const name of samples) {
    results.push(await checkSample(name, uniworkApp));
  }

  console.log("\n=== Summary ===");
  let allOk = true;
  for (const r of results) {
    console.log(`  ${r.ok ? "PASS" : "FAIL"}  ${r.name}${r.reason ? ` — ${r.reason}` : ""}`);
    if (!r.ok) allOk = false;
  }
  process.exitCode = allOk ? 0 : 1;
}

main().catch((err) => {
  console.error(err);
  process.exitCode = 1;
});
