// Minimal same-origin operator dashboard. The page holds no data: it asks
// for the operator token, keeps it in sessionStorage and calls the JSON API.

const SCRIPT = `
const $ = (s) => document.querySelector(s);
const fmtBytes = (n) => n >= 1048576 ? (n / 1048576).toFixed(1) + " Mo" : n >= 1024 ? (n / 1024).toFixed(1) + " Ko" : n + " o";
const fmtDate = (t) => t ? new Date(t).toLocaleString("fr-MA") : "—";
const esc = (s) => String(s ?? "").replace(/[&<>"']/g, (c) => "&#" + c.charCodeAt(0) + ";");
async function api(path, init = {}) {
  const token = sessionStorage.getItem("op") || "";
  const res = await fetch(path, { ...init, headers: { authorization: "Bearer " + token, "content-type": "application/json" } });
  const body = await res.json();
  if (!res.ok) throw new Error(body.message || res.status);
  return body;
}
async function load() {
  try {
    const stats = await api("/v1/operator/stats");
    $("#stats").textContent = stats.rooms + " instance(s) principale(s) · " + stats.members.subSites + " sous-site(s) actif(s) · " +
      stats.members.pending + " en attente · " + stats.events + " événement(s) · " + fmtBytes(stats.bytes) + " · actives 24 h : " + stats.roomsActive24h;
    const { rooms } = await api("/v1/operator/rooms");
    $("#rooms").innerHTML = rooms.map((r) => "<tr><td><code>" + esc(r.id) + "</code><br>" + esc(r.label) + "</td><td>" + r.activeMembers +
      " / " + r.pendingMembers + " / " + r.revokedMembers + "</td><td>" + fmtDate(r.lastSeenAt) + "</td><td>" + r.eventCount + " · " +
      fmtBytes(r.eventBytes) + "</td><td><input data-k='rateLimitBps' data-r='" + esc(r.id) + "' value='" + r.rateLimitBps + "' size='8'> o/s<br>" +
      "<input data-k='tokenMaxUses' data-r='" + esc(r.id) + "' value='" + r.tokenMaxUses + "' size='3'> util./jeton</td><td><label><input type='checkbox' data-k='backupEnabled' data-r='" +
      esc(r.id) + "'" + (r.backupEnabled ? " checked" : "") + "> activée</label><br><input data-k='backupQuotaBytes' data-r='" + esc(r.id) + "' value='" +
      r.backupQuotaBytes + "' size='10'> o (" + fmtBytes(r.backupUsedBytes) + " utilisés)</td><td><label><input type='checkbox' data-k='suspended' data-r='" +
      esc(r.id) + "'" + (r.suspended ? " checked" : "") + "> suspendue</label></td><td>v" + esc(r.protocol) + "<br>" +
      "<input data-k='maxClonesPerSite' data-r='" + esc(r.id) + "' value='" + esc(r.maxClonesPerSite) + "' size='3'> install./site<br>" +
      "<input data-k='maxBranchSites' data-r='" + esc(r.id) + "' value='" + esc(r.maxBranchSites) + "' size='3'> sites annexes<br>" +
      "<input data-k='maxUsersPerInstallation' data-r='" + esc(r.id) + "' value='" + esc(r.maxUsersPerInstallation) + "' size='3'> util./install.</td></tr>").join("");
    $("#error").textContent = "";
  } catch (e) { $("#error").textContent = e.message; }
}
document.addEventListener("change", async (e) => {
  const el = e.target; const room = el.dataset.r; if (!room) return;
  const value = el.type === "checkbox" ? el.checked : Number(el.value);
  try { await api("/v1/operator/rooms/" + room, { method: "PATCH", body: JSON.stringify({ [el.dataset.k]: value }) }); load(); }
  catch (err) { $("#error").textContent = err.message; }
});
$("#login").addEventListener("submit", (e) => { e.preventDefault(); sessionStorage.setItem("op", $("#token").value); $("#token").value = ""; load(); });
if (sessionStorage.getItem("op")) load();
`;

export function operatorPage(): Response {
  const nonce = btoa(String.fromCharCode(...crypto.getRandomValues(new Uint8Array(16))));
  const html = `<!doctype html><html lang="fr"><head><meta charset="utf-8"><title>Relais Radex Paie &amp; RH — opérateur</title>
<meta name="viewport" content="width=device-width,initial-scale=1">
<style nonce="${nonce}">body{font:14px system-ui,sans-serif;margin:24px;color:#1f2933}table{border-collapse:collapse;width:100%}
td,th{border-bottom:1px solid #e4e7eb;padding:6px;text-align:left;vertical-align:top}#error{color:#b42318}code{font-size:12px}</style></head>
<body><h1>Relais Radex Paie &amp; RH</h1><form id="login"><input id="token" type="password" placeholder="Jeton opérateur" autocomplete="off">
<button>Connexion</button></form><p id="stats"></p><p id="error"></p>
<table><thead><tr><th>Salle</th><th>Actifs / attente / révoqués</th><th>Vu</th><th>Volume</th><th>Débit &amp; jetons</th><th>Sauvegarde premium</th><th>État</th><th>Protocole &amp; limites</th></tr></thead>
<tbody id="rooms"></tbody></table><script nonce="${nonce}">${SCRIPT}</script></body></html>`;
  return new Response(html, {
    headers: {
      "content-type": "text/html; charset=utf-8",
      "cache-control": "no-store",
      "x-content-type-options": "nosniff",
      "x-frame-options": "DENY",
      "referrer-policy": "no-referrer",
      "content-security-policy": `default-src 'none'; script-src 'nonce-${nonce}'; style-src 'nonce-${nonce}'; connect-src 'self'; form-action 'none'; frame-ancestors 'none'; base-uri 'none'`,
    },
  });
}
