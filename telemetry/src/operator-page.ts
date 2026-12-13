// Minimal same-origin operator dashboard. The page holds no data: it asks for
// the operator token, keeps it in sessionStorage and calls the JSON API.

const SCRIPT = `
const $ = (s) => document.querySelector(s);
const esc = (s) => String(s ?? "").replace(/[&<>"']/g, (c) => "&#" + c.charCodeAt(0) + ";");
const fmtDate = (t) => t ? new Date(t).toLocaleString("fr-MA") : "—";
async function api(path, init = {}) {
  const token = sessionStorage.getItem("tel-op") || "";
  const res = await fetch(path, { ...init, headers: { authorization: "Bearer " + token, accept: "application/json", "content-type": "application/json" } });
  const body = await res.json();
  if (!res.ok) throw new Error(body.message || res.status);
  return body;
}
const table = (rows, cols) => "<table><tr>" + cols.map((c) => "<th>" + esc(c) + "</th>").join("") + "</tr>" +
  rows.map((r) => "<tr>" + cols.map((c) => "<td>" + esc(typeof r[c] === "number" ? Math.round(r[c] * 1000) / 1000 : r[c]) + "</td>").join("") + "</tr>").join("") + "</table>";
async function load() {
  try {
    const days = $("#days").value;
    const s = await api("/operator/telemetry/summary?days=" + days);
    $("#summary").innerHTML = "<h2>Versions</h2>" + table(s.versions, ["version", "installDays", "sessions"]) +
      "<h2>Taux sans plantage</h2>" + table(s.crashFree, ["version", "sessions", "crashes", "crashFreeRate"]) +
      "<h2>Systèmes</h2>" + table(s.os, ["os", "installDays"]) +
      "<h2>Fonctions les plus utilisées</h2>" + table(s.features, ["feature", "count"]) +
      "<h2>Durées (ms)</h2>" + table(s.timings, ["metric", "version", "p50", "p95", "n"]) +
      "<h2>Tailles</h2>" + table(s.sizes, ["bucket", "installDays"]);
    const { groups } = await api("/operator/telemetry/crashes?status=" + $("#status").value);
    $("#crashes").innerHTML = "<tr><th>Groupe</th><th>Nombre</th><th>Versions</th><th>Vu</th><th>Statut</th></tr>" + groups.map((g) =>
      "<tr><td><a href='#' data-fp='" + esc(g.fingerprint) + "'>" + esc(g.kind) + "</a><br><small>" + esc(g.title) + "</small></td><td>" + g.count +
      "</td><td>" + esc(g.first_version) + " → " + esc(g.last_version) + "</td><td>" + fmtDate(g.first_seen) + "<br>" + fmtDate(g.last_seen) +
      "</td><td><select data-s='" + esc(g.fingerprint) + "'>" + ["open", "fixed", "ignored"].map((v) => "<option" + (v === g.status ? " selected" : "") + ">" + v + "</option>").join("") +
      "</select></td></tr>").join("");
    $("#error").textContent = "";
  } catch (e) { $("#error").textContent = e.message; }
}
document.addEventListener("change", async (e) => {
  const fp = e.target.dataset && e.target.dataset.s;
  if (fp) { try { await api("/operator/telemetry/crashes/" + fp, { method: "PATCH", body: JSON.stringify({ status: e.target.value }) }); load(); } catch (err) { $("#error").textContent = err.message; } }
  else if (e.target.id === "status" || e.target.id === "days") load();
});
document.addEventListener("click", async (e) => {
  const fp = e.target.dataset && e.target.dataset.fp; if (!fp) return; e.preventDefault();
  try { $("#detail").textContent = JSON.stringify(await api("/operator/telemetry/crashes/" + fp), null, 2); } catch (err) { $("#error").textContent = err.message; }
});
$("#login").addEventListener("submit", (e) => { e.preventDefault(); sessionStorage.setItem("tel-op", $("#token").value); $("#token").value = ""; load(); });
if (sessionStorage.getItem("tel-op")) load();
`;

const HTML = `<!doctype html>
<html lang="fr"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<meta name="robots" content="noindex"><title>Télémétrie — Radex Paie &amp; RH</title>
<style>body{font:14px system-ui,sans-serif;margin:24px;color:#0b2540}table{border-collapse:collapse;margin:8px 0 16px}td,th{border:1px solid #ccd;padding:4px 8px;text-align:left;vertical-align:top}
#error{color:#b00020}pre{background:#f4f6fa;padding:12px;overflow:auto;max-height:480px}</style></head>
<body><h1>Télémétrie (opt-in)</h1>
<form id="login"><input id="token" type="password" placeholder="Jeton opérateur" autocomplete="off"> <button>Se connecter</button>
 Période <select id="days"><option>7</option><option selected>30</option><option>90</option><option>365</option></select> jours</form>
<p id="error" role="alert"></p><div id="summary"></div>
<h2>Plantages <select id="status"><option>open</option><option>fixed</option><option>ignored</option><option>all</option></select></h2>
<table id="crashes"></table><pre id="detail"></pre>
<script>${SCRIPT}</script></body></html>`;

export function operatorPage(): Response {
  return new Response(HTML, {
    headers: {
      "content-type": "text/html; charset=utf-8",
      "cache-control": "no-store",
      "content-security-policy": "default-src 'none'; script-src 'unsafe-inline'; style-src 'unsafe-inline'; connect-src 'self'; form-action 'none'; frame-ancestors 'none'",
      "x-content-type-options": "nosniff",
      "referrer-policy": "no-referrer",
    },
  });
}
