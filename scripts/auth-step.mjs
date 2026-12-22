#!/usr/bin/env node
/**
 * Generic HTTP form driver for `uniwork-app check --auth --auth-step`.
 *
 * Follows UNIWORK_AUTH_URL through the sample app's existing login page and
 * OAuth consent page using credentials and field names from check.json, then
 * delivers the final callback redirect to UNIWORK_REDIRECT_URI.
 */
import fs from "node:fs";
import path from "node:path";

const authUrl = process.env.UNIWORK_AUTH_URL;
const expectedRedirect = process.env.UNIWORK_REDIRECT_URI;
const checkJsonPath = process.argv[2];

if (!authUrl || !expectedRedirect || !checkJsonPath) {
  console.error("Usage: auth-step.mjs <path-to-check.json> (with UNIWORK_AUTH_URL and UNIWORK_REDIRECT_URI)");
  process.exit(2);
}

const config = JSON.parse(fs.readFileSync(path.resolve(checkJsonPath), "utf8"));
const testUser = config.testUser || {};
const steps = config.authSteps || {};
const emailField = steps.emailField || "email";
const passwordField = steps.passwordField || "password";
const consentSubmitField = steps.consentSubmitField || "decision";
const consentApproveValue = steps.consentApproveValue || "approve";
const manifestHost = (config.manifestHost || "").toLowerCase();
const localOrigin = `http://127.0.0.1:${config.port}`;

function rewriteLocal(urlStr) {
  try {
    const u = new URL(urlStr);
    if (
      (manifestHost && u.hostname.toLowerCase() === manifestHost) ||
      (u.protocol === "https:" && (u.hostname === "127.0.0.1" || u.hostname === "localhost") && Number(u.port) === Number(config.port))
    ) {
      const target = new URL(localOrigin);
      u.protocol = target.protocol;
      u.hostname = target.hostname;
      u.port = target.port;
      return u.toString();
    }
  } catch {
    // leave unchanged
  }
  return urlStr;
}

const cookieJar = new Map();

function storeCookies(res) {
  const setCookies = typeof res.headers.getSetCookie === "function"
    ? res.headers.getSetCookie()
    : [];
  for (const raw of setCookies) {
    const first = raw.split(";")[0];
    const eq = first.indexOf("=");
    if (eq <= 0) continue;
    const name = first.slice(0, eq).trim();
    const val = first.slice(eq + 1).trim();
    if (val === "" || /Max-Age=0/i.test(raw)) {
      cookieJar.delete(name);
    } else {
      cookieJar.set(name, val);
    }
  }
}

function cookieHeader() {
  if (cookieJar.size === 0) return undefined;
  return Array.from(cookieJar.entries())
    .map(([k, v]) => `${k}=${v}`)
    .join("; ");
}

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
    const key = m[1].toLowerCase();
    const val = m[2] ?? m[3] ?? m[4] ?? "";
    attrs[key] = decodeHtmlEntities(val);
  }
  return attrs;
}

function parseForms(html) {
  const forms = [];
  const formRe = /<form\b([^>]*)>([\s\S]*?)<\/form>/gi;
  let fm;
  while ((fm = formRe.exec(html)) !== null) {
    const attrs = parseAttributes(fm[1]);
    const body = fm[2];
    const inputs = [];
    const inputRe = /<(input|button)\b([^>]*)>/gi;
    let im;
    while ((im = inputRe.exec(body)) !== null) {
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

function isCallbackTarget(urlStr) {
  const expected = new URL(expectedRedirect);
  let target;
  try {
    target = new URL(urlStr);
  } catch {
    return false;
  }
  if (target.origin === expected.origin && target.pathname === expected.pathname) {
    return true;
  }
  if (target.origin === expected.origin && target.pathname === "/unregistered-callback") {
    return true;
  }
  return false;
}

async function request(urlStr, opts = {}) {
  const targetUrl = rewriteLocal(urlStr);
  const headers = { ...(opts.headers || {}) };
  const cookie = cookieHeader();
  if (cookie) headers.Cookie = cookie;
  const res = await fetch(targetUrl, {
    ...opts,
    headers,
    redirect: "manual",
  });
  storeCookies(res);
  return res;
}

async function run() {
  let currentUrl = authUrl;
  let method = "GET";
  let body = undefined;
  let headers = {};

  for (let hop = 0; hop < 20; hop++) {
    const res = await request(currentUrl, { method, body, headers });

    if (res.status >= 300 && res.status < 400) {
      const loc = res.headers.get("location");
      if (!loc) {
        console.error(`HTTP ${res.status} without Location header at ${currentUrl}`);
        process.exit(1);
      }
      const nextUrl = new URL(loc, currentUrl).toString();
      if (isCallbackTarget(nextUrl)) {
        const cbRes = await fetch(nextUrl, { redirect: "manual" });
        await cbRes.text();
        process.exit(0);
      }
      currentUrl = nextUrl;
      method = "GET";
      body = undefined;
      headers = {};
      continue;
    }

    const html = await res.text();
    if (res.status >= 400) {
      console.error(`HTTP ${res.status} at ${currentUrl}: ${html.slice(0, 300)}`);
      process.exit(1);
    }

    const forms = parseForms(html);
    if (forms.length === 0) {
      console.error(`No <form> found on HTTP ${res.status} page at ${currentUrl}`);
      process.exit(1);
    }

    // Prefer a login form (has password input), otherwise a consent form (has approve button/input).
    let chosenForm = forms.find((f) =>
      f.inputs.some((i) => i.attrs.type === "password" || i.attrs.name === passwordField)
    );
    let isLogin = Boolean(chosenForm);

    if (!chosenForm) {
      chosenForm = forms.find((f) =>
        f.inputs.some(
          (i) =>
            i.attrs.name === consentSubmitField &&
            (i.attrs.value === consentApproveValue || !i.attrs.value)
        )
      ) || forms[0];
    }

    const params = new URLSearchParams();
    for (const input of chosenForm.inputs) {
      const { type = "", name, value = "" } = input.attrs;
      if (!name) continue;
      if (type === "hidden") {
        params.append(name, value);
      } else if (type === "checkbox" && "checked" in input.attrs) {
        params.append(name, value || "on");
      }
    }

    if (isLogin) {
      params.set(emailField, testUser.email || "");
      params.set(passwordField, testUser.password || "");
    } else {
      params.set(consentSubmitField, consentApproveValue);
    }

    const actionUrl = new URL(chosenForm.action || currentUrl, currentUrl).toString();
    if (chosenForm.method === "POST") {
      currentUrl = actionUrl;
      method = "POST";
      body = params.toString();
      headers = { "Content-Type": "application/x-www-form-urlencoded" };
    } else {
      const u = new URL(actionUrl);
      for (const [k, v] of params.entries()) u.searchParams.set(k, v);
      currentUrl = u.toString();
      method = "GET";
      body = undefined;
      headers = {};
    }
  }

  console.error("Exceeded maximum redirects/form hops without reaching callback");
  process.exit(1);
}

run().catch((err) => {
  console.error(err);
  process.exit(1);
});
