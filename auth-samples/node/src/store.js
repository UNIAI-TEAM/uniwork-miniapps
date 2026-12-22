import crypto from "node:crypto";

// Existing product user table (replace with your own database/ORM).
export const USERS = [
  {
    id: "user-alice",
    email: "alice@acme.example",
    username: "alice",
    name: "Alice Nguyen",
    passwordHash: hashPassword("demo-pass-123"),
  },
  {
    id: "user-bob",
    email: "bob@acme.example",
    username: "bob",
    name: "Bob Tran",
    passwordHash: hashPassword("demo-pass-456"),
  },
];

export const ITEMS = [
  { id: "TK-101", title: "Renew SSL certificate", status: "open", ownerId: "user-alice" },
  { id: "TK-102", title: "Review Q4 onboarding checklist", status: "done", ownerId: "user-alice" },
  { id: "TK-201", title: "Audit billing webhooks", status: "open", ownerId: "user-bob" },
];

const sessions = new Map();

function hashPassword(plain) {
  return crypto.createHash("sha256").update(`acme-demo:${plain}`).digest("hex");
}

export function authenticateUser(email, password) {
  const user = USERS.find((u) => u.email.toLowerCase() === String(email || "").trim().toLowerCase());
  if (!user) return null;
  const candidate = hashPassword(String(password || ""));
  if (!crypto.timingSafeEqual(Buffer.from(user.passwordHash), Buffer.from(candidate))) {
    return null;
  }
  return user;
}

export function findUserById(id) {
  return USERS.find((u) => u.id === id) || null;
}

export function createSession(userId) {
  const sid = crypto.randomBytes(24).toString("hex");
  sessions.set(sid, { userId, createdAt: Date.now() });
  return sid;
}

export function getSessionUser(sid) {
  if (!sid) return null;
  const entry = sessions.get(sid);
  if (!entry) return null;
  return findUserById(entry.userId);
}

export function destroySession(sid) {
  if (sid) sessions.delete(sid);
}

export function listItemsForUser(userId) {
  return ITEMS.filter((item) => item.ownerId === userId).map(({ id, title, status }) => ({
    id,
    title,
    status,
  }));
}
