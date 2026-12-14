// Pure rules shared by the Worker and its tests.

// Keys CI may write: download tree (latest/, vX.Y.Z/) and update tree
// (stable/manifest.json, releases/X.Y.Z/...), plus the immutable mirror of the
// pinned PostgreSQL archives (deps/postgres/<jar>, SHA-256 checked by
// fetchpostgres) used when Maven Central rate-limits CI. Nothing else, never "..".
const KEY_RULES = [
  { re: /^latest\/[A-Za-z0-9][A-Za-z0-9._-]{0,127}$/, immutable: false },
  { re: /^v\d{1,4}\.\d{1,4}\.\d{1,4}\/[A-Za-z0-9][A-Za-z0-9._-]{0,127}$/, immutable: true },
  { re: /^stable\/manifest\.json$/, immutable: false },
  { re: /^deps\/postgres\/embedded-postgres-binaries-[a-z0-9-]+-\d{1,3}\.\d{1,3}\.\d{1,3}\.jar$/, immutable: true },
  { re: /^releases\/\d{1,4}\.\d{1,4}\.\d{1,4}\/[A-Za-z0-9][A-Za-z0-9._\/-]{0,200}$/, immutable: true },
];

export function keyRule(key) {
  if (typeof key !== "string" || key.includes("..") || key.includes("//")) return null;
  return KEY_RULES.find((rule) => rule.re.test(key)) || null;
}

const CACHE_VALUES = new Set(["no-cache", "public, max-age=300", "public, max-age=31536000, immutable"]);
export function cacheControl(value) {
  return CACHE_VALUES.has(value) ? value : null;
}

const TYPES = {
  ".json": "application/json",
  ".appinstaller": "application/appinstaller",
  ".msix": "application/msix",
  ".exe": "application/vnd.microsoft.portable-executable",
  ".dmg": "application/x-apple-diskimage",
  ".deb": "application/vnd.debian.binary-package",
  ".cer": "application/pkix-cert",
  ".txt": "text/plain; charset=utf-8",
  ".xz": "application/x-xz",
  ".jar": "application/java-archive",
};
export function contentType(key) {
  const dot = key.lastIndexOf(".");
  return (dot >= 0 && TYPES[key.slice(dot).toLowerCase()]) || "application/octet-stream";
}

// Constant-time comparison of two strings.
export function safeEqual(a, b) {
  const enc = new TextEncoder();
  const x = enc.encode(a || "");
  const y = enc.encode(b || "");
  let diff = x.length ^ y.length;
  for (let i = 0; i < Math.max(x.length, y.length); i++) diff |= (x[i] || 0) ^ (y[i] || 0);
  return diff === 0;
}
