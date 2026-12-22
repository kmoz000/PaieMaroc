import { useCallback, useEffect, useState } from "react";
import {
  CreateMCPKey,
  ExportMCPCertificate,
  GetMCPStatus,
  ListMCPAudit,
  ListMCPKeys,
  ListSites,
  RevokeMCPKey,
  SetMCPHTTPS,
  SetMCPServer,
  TrustMCPCertificate,
  UntrustMCPCertificate,
} from "../wailsjs/go/main/App";
import { t, type MessageKey } from "./i18n";
import { translateError } from "./i18n/errors";
import { useFormValidation } from "./form-validation";
import { SortableTh, useSort, useSortedRows } from "./sortable-table";
import { Select } from "./ds-select";
import { Switch } from "./ds-switch";
import { InfoTip } from "./rules/info-tip";
import { MCP_CLIENTS, currentPlatform, mcpSnippet, type McpClient } from "./mcp-snippets";
import "./mcp-settings.css";

type Status = {
  enabled: boolean;
  running: boolean;
  port: number;
  url: string;
  error: string;
  exePath: string;
  activeKeys: number;
  scopes: string[];
  toolCount: number;
  https: boolean;
  caPath: string;
  certTrusted: boolean;
  certExpires: string;
};
type Key = {
  id: number;
  name: string;
  prefix: string;
  scopes: string[];
  siteIds: string[];
  createdAt: string;
  expiresAt: string;
  lastUsedAt: string;
  revokedAt: string;
};
type Audit = { id: number; keyName: string; tool: string; ok: boolean; detail: string; durationMs: number; createdAt: string };
type Site = { id: string; name: string };

const SCOPES = ["read", "write", "manage", "db.read", "db.write", "full"] as const;
const SQL_SCOPES = new Set(["db.read", "db.write", "full"]);
const EXPIRIES = [30, 90, 365, 0];
const PLACEHOLDER_KEY = "rxp_…";

const scopeKey = (scope: string) => `mcp.scope.${scope.replace(".", "_")}` as MessageKey;
const scopeHint = (scope: string) => `mcp.scopeHint.${scope.replace(".", "_")}` as MessageKey;

const isNative = () => Boolean((window as unknown as { go?: unknown }).go);

/** Backend messages are shown translated; JavaScript runtime errors (a missing
 * binding in the browser preview, a bug) are never shown raw. */
function errorText(error: unknown) {
  if (!isNative()) return t("mcp.desktopOnly");
  if (error instanceof TypeError || error instanceof ReferenceError || error instanceof SyntaxError) return t("common.operationFailed");
  return translateError(error);
}

/** Browser preview (no Go backend): a stopped server and one sample key. */
const demoStatus: Status = {
  enabled: false, running: false, port: 8765, url: "http://127.0.0.1:8765/mcp", error: "", exePath: "",
  activeKeys: 1, scopes: [...SCOPES], toolCount: 42, https: false, caPath: "", certTrusted: false, certExpires: "",
};
const demoKey = (id: number, name: string, scopes: string[], siteIds: string[], days: number): Key => {
  const now = new Date();
  return {
    id, name, prefix: `rxp_demo${id}`, scopes, siteIds, createdAt: now.toISOString(),
    expiresAt: days > 0 ? new Date(now.getTime() + days * 86_400_000).toISOString() : "", lastUsedAt: "", revokedAt: "",
  };
};

function keyState(key: Key): "revoked" | "expired" | "active" {
  if (key.revokedAt) return "revoked";
  if (key.expiresAt && new Date(key.expiresAt).getTime() <= Date.now()) return "expired";
  return "active";
}

function day(value: string) {
  return value ? value.slice(0, 10) : "—";
}

async function copy(text: string) {
  try {
    await navigator.clipboard.writeText(text);
    return true;
  } catch {
    return false;
  }
}

/** Paramètres › MCP: local server switch, keys, setup snippets and audit (administrators). */
export function McpSettingsPanel({ isAdmin }: { isAdmin: boolean }) {
  const [status, setStatus] = useState<Status | null>(null);
  const [keys, setKeys] = useState<Key[]>([]);
  const [audit, setAudit] = useState<Audit[]>([]);
  const [sites, setSites] = useState<Site[]>([]);
  const [message, setMessage] = useState("");
  const [busy, setBusy] = useState(false);
  const [port, setPort] = useState("");
  const [name, setName] = useState("");
  const keyForm = useFormValidation();
  const [scopes, setScopes] = useState<string[]>(["read"]);
  const [siteIds, setSiteIds] = useState<string[]>([]);
  const [expires, setExpires] = useState("90");
  const [secret, setSecret] = useState<{ name: string; value: string } | null>(null);
  const [client, setClient] = useState<McpClient>("claude-code");
  const [confirmRevoke, setConfirmRevoke] = useState<Key | null>(null);
  const [copied, setCopied] = useState("");
  const { sort, onSort } = useSort();
  const sortedKeys = useSortedRows(keys, sort, {
    name: (k) => k.name,
    lastUsed: (k) => k.lastUsedAt,
    expiry: (k) => k.expiresAt,
  });

  const load = useCallback(async () => {
    try {
      const [nextStatus, nextKeys, nextAudit, nextSites] = await Promise.all([
        GetMCPStatus(),
        ListMCPKeys(),
        ListMCPAudit(0),
        ListSites(),
      ]);
      setStatus(nextStatus as Status);
      setPort(String((nextStatus as Status).port));
      setKeys((nextKeys ?? []) as Key[]);
      setAudit((nextAudit ?? []) as Audit[]);
      setSites(((nextSites ?? []) as Site[]).map((s) => ({ id: s.id, name: s.name })));
    } catch (error) {
      if (!isNative()) {
        setStatus(demoStatus);
        setPort(String(demoStatus.port));
        setKeys((current) => (current.length ? current : [demoKey(1, "Assistant (démo)", ["read"], [], 90)]));
        setAudit([]);
        setSites([{ id: "SITE-01", name: "Siège principal" }]);
        return;
      }
      setMessage(errorText(error));
    }
  }, []);

  useEffect(() => {
    if (!isAdmin) return;
    // Through a promise: in the browser preview (no backend) the bindings throw synchronously.
    void Promise.resolve().then(load);
  }, [isAdmin, load]);

  async function run(action: () => Promise<void>) {
    setBusy(true);
    setMessage("");
    try {
      await action();
    } catch (error) {
      setMessage(errorText(error));
    } finally {
      setBusy(false);
    }
  }

  if (!isAdmin) {
    return (
      <section className="panel settings-section">
        <p>{t("mcp.adminOnly")}</p>
      </section>
    );
  }

  const sqlBlocked = siteIds.length > 0;
  const toggleScope = (scope: string) =>
    setScopes((current) => (current.includes(scope) ? current.filter((s) => s !== scope) : [...current, scope]));
  const toggleSite = (id: string) =>
    setSiteIds((current) => (current.includes(id) ? current.filter((s) => s !== id) : [...current, id]));

  const snippet = status
    ? mcpSnippet(client, {
        url: status.url,
        port: status.port,
        key: secret?.value ?? PLACEHOLDER_KEY,
        exePath: status.exePath,
        platform: currentPlatform(),
        caPath: status.https ? status.caPath : undefined,
      })
    : null;

  async function copyText(id: string, text: string) {
    if (await copy(text)) {
      setCopied(id);
      window.setTimeout(() => setCopied((current) => (current === id ? "" : current)), 1600);
    }
  }

  return (
    <div className="settings-stack mcp-settings">
      <section className="panel settings-section" aria-labelledby="mcp-server-title">
        <header className="settings-section-head">
          <div>
            <h3 id="mcp-server-title">
              {t("mcp.serverTitle")}{" "}
              <InfoTip className="help-tip" label={t("mcp.securityTitle")} title={t("mcp.securityTitle")} description={t("mcp.securityBody")}>
                <span className="info-tip-line">{t("mcp.securityBody")}</span>
              </InfoTip>
            </h3>
            <p>{t("mcp.serverIntro")}</p>
          </div>
        </header>
        <div className="mcp-server-line">
          <Switch
            checked={Boolean(status?.enabled)}
            busy={busy}
            disabled={!status}
            onChange={(next) => void run(async () => setStatus((await SetMCPServer(next, Number(port) || 0)) as Status))}
          >
            {t("mcp.enable")}
          </Switch>
          <span className={`mcp-state ${status?.running ? "on" : "off"}`} role="status">
            <i aria-hidden="true" />
            {status?.running ? t("mcp.running") : t("mcp.stopped")}
          </span>
        </div>
        <div className="mcp-server-fields">
          <label className="mcp-port">
            <span className="mcp-label">{t("mcp.port")}</span>
            <input
              inputMode="numeric"
              value={port}
              onChange={(event) => setPort(event.target.value.replace(/\D/g, "").slice(0, 5))}
              onBlur={() => {
                if (status && Number(port) !== status.port)
                  void run(async () => setStatus((await SetMCPServer(status.enabled, Number(port) || 0)) as Status));
              }}
            />
          </label>
          <div className="mcp-url-field">
            <span className="mcp-label" id="mcp-url-label">{t("mcp.urlTitle")}</span>
            <div className="mcp-code-row">
              <code aria-labelledby="mcp-url-label">{status?.url ?? "—"}</code>
              <button type="button" className="button secondary small mcp-copy" disabled={!status} onClick={() => status && void copyText("url", status.url)}>
                {copied === "url" ? t("mcp.copied") : t("mcp.copy")}
              </button>
            </div>
          </div>
        </div>
        <div className="mcp-https">
          <Switch
            checked={Boolean(status?.https)}
            busy={busy}
            disabled={!status}
            onChange={(next) => void run(async () => setStatus((await SetMCPHTTPS(next)) as Status))}
          >
            {t("mcp.https")}
          </Switch>
          {status?.caPath ? (
            <>
              <button
                type="button"
                className="button secondary small"
                disabled={busy}
                onClick={() =>
                  void run(async () => setStatus((await (status.certTrusted ? UntrustMCPCertificate() : TrustMCPCertificate())) as Status))
                }
              >
                {/* Both labels share one cell: the button keeps the wider width in either state. */}
                <span className="mcp-swap-label">
                  <span aria-hidden={!status.certTrusted} className={status.certTrusted ? "" : "off"}>{t("mcp.certUntrust")}</span>
                  <span aria-hidden={status.certTrusted} className={status.certTrusted ? "off" : ""}>{t("mcp.certTrust")}</span>
                </span>
              </button>
              <button
                type="button"
                className="button secondary small"
                disabled={busy}
                onClick={() =>
                  void run(async () => {
                    const path = await ExportMCPCertificate();
                    if (path) setMessage(t("mcp.certExported", { path }));
                  })
                }
              >
                {t("mcp.certExport")}
              </button>
              <span className="mcp-cert-line">
                {t(status.certTrusted ? "mcp.certTrusted" : "mcp.certUntrusted", { date: day(status.certExpires) })}
              </span>
            </>
          ) : (
            <span className="mcp-cert-line">{t("mcp.httpsHint")}</span>
          )}
        </div>
        {status && <p className="mcp-meta">{t("mcp.toolCount", { count: status.toolCount })}</p>}
        {status?.error && <p className="rx-alert">{status.error}</p>}
      </section>

      <section className="panel settings-section" aria-labelledby="mcp-new-title">
        <header className="settings-section-head">
          <div>
            <h3 id="mcp-new-title">{t("mcp.newKeyTitle")}</h3>
            <p>{t("mcp.newKeyIntro")}</p>
          </div>
        </header>
        <form
          ref={keyForm.ref}
          className="mcp-key-form"
          noValidate
          onSubmit={(event) => {
            event.preventDefault();
            if (!keyForm.validate()) return;
            void run(async () => {
              const request = {
                name,
                scopes: sqlBlocked ? scopes.filter((s) => !SQL_SCOPES.has(s)) : scopes,
                siteIds,
                expiresInDays: Number(expires),
              };
              let created: { key: Key; secret: string };
              try {
                created = (await CreateMCPKey(request as never)) as { key: Key; secret: string };
              } catch (error) {
                if (isNative()) throw error;
                // Browser preview: a sample key kept in this screen only.
                const key = demoKey(Date.now(), request.name, request.scopes, request.siteIds, request.expiresInDays);
                setKeys((current) => [key, ...current]);
                setSecret({ name: key.name, value: `${key.prefix}_${Math.random().toString(36).slice(2, 14)}` });
                setName("");
                keyForm.reset();
                return;
              }
              setSecret({ name: created.key.name, value: created.secret });
              setName("");
              keyForm.reset();
              await load();
            });
          }}
        >
          <label className="field mcp-name">
            <span className="mcp-label">{t("mcp.keyName")}</span>
            <input name="name" value={name} maxLength={80} onChange={(event) => setName(event.target.value)} required aria-invalid={Boolean(keyForm.errors.name)} />
            {keyForm.errors.name && <small className="field-error">{keyForm.errors.name}</small>}
          </label>
          <fieldset className="mcp-scopes">
            <legend className="mcp-label">{t("mcp.scopes")}</legend>
            {SCOPES.map((scope) => {
              const disabled = sqlBlocked && SQL_SCOPES.has(scope);
              return (
                <label key={scope} className={`mcp-scope${disabled ? " disabled" : ""}`}>
                  <input type="checkbox" checked={scopes.includes(scope) && !disabled} disabled={disabled} onChange={() => toggleScope(scope)} />
                  <span>
                    <strong>{t(scopeKey(scope))}</strong>
                    <small>{t(scopeHint(scope))}</small>
                  </span>
                </label>
              );
            })}
          </fieldset>
          <fieldset className="mcp-sites">
            <legend className="mcp-label">{t("mcp.sites")}</legend>
            <label className="mcp-chip">
              <input type="checkbox" checked={siteIds.length === 0} onChange={() => setSiteIds([])} />
              <span>{t("mcp.allSites")}</span>
            </label>
            {sites.map((site) => (
              <label key={site.id} className="mcp-chip">
                <input type="checkbox" checked={siteIds.includes(site.id)} onChange={() => toggleSite(site.id)} />
                <span>
                  {site.name} <small>{site.id}</small>
                </span>
              </label>
            ))}
            {sqlBlocked && <p className="mcp-note">{t("mcp.sitesLimitNote")}</p>}
          </fieldset>
          <label className="field mcp-expiry">
            <span className="mcp-label">{t("mcp.expiry")}</span>
            <Select value={expires} onChange={(event) => setExpires(event.target.value)} aria-label={t("mcp.expiry")}>
              {EXPIRIES.map((days) => (
                <option key={days} value={String(days)}>
                  {days === 0 ? t("mcp.never") : t("mcp.days", { count: days })}
                </option>
              ))}
            </Select>
          </label>
          <div className="settings-actions">
            <button type="submit" className="button primary" disabled={busy || !name.trim() || scopes.length === 0}>
              {t("mcp.create")}
            </button>
          </div>
        </form>
        {secret && (
          <div className="mcp-secret" role="alert">
            <p>
              <strong>{t("mcp.secretTitle", { name: secret.name })}</strong> {t("mcp.secretOnce")}
            </p>
            <div className="mcp-code-row">
              <code>{secret.value}</code>
              <button type="button" className="button secondary small mcp-copy" onClick={() => void copyText("secret", secret.value)}>
                {copied === "secret" ? t("mcp.copied") : t("mcp.copy")}
              </button>
            </div>
            <button type="button" className="link-button" onClick={() => setSecret(null)}>
              {t("mcp.hideSecret")}
            </button>
          </div>
        )}
        {message && (
          <p className="settings-message" role="status">
            {message}
          </p>
        )}
      </section>

      <section className="panel settings-section" aria-labelledby="mcp-install-title">
        <header className="settings-section-head">
          <div>
            <h3 id="mcp-install-title">{t("mcp.installTitle")}</h3>
            <p>{secret ? t("mcp.installWithKey", { name: secret.name }) : t("mcp.installPlaceholder")}</p>
          </div>
        </header>
        <div className="folder-tabs mcp-client-tabs" role="tablist" aria-label={t("mcp.installTitle")}>
          {MCP_CLIENTS.map((id) => (
            <button key={id} type="button" role="tab" aria-selected={client === id} className={client === id ? "active" : ""} onClick={() => setClient(id)}>
              {t(`mcp.client.${id.replace("-", "_")}` as MessageKey)}
            </button>
          ))}
        </div>
        {snippet && (
          <div className="folder-body mcp-snippet" role="tabpanel">
            <p className="mcp-howto">{t(`mcp.howto.${snippet.howto.replace("-", "_")}` as MessageKey)}</p>
            {snippet.where !== "terminal" && (
              <p className="mcp-where">
                {t("mcp.whereFile")} <code>{snippet.where}</code>
              </p>
            )}
            <div className="mcp-code-block">
              <pre>
                <code>{snippet.text}</code>
              </pre>
              <button type="button" className="button secondary small mcp-copy" onClick={() => void copyText("snippet", snippet.text)}>
                {copied === "snippet" ? t("mcp.copied") : t("mcp.copy")}
              </button>
            </div>
            {snippet.ca && (
              <>
                <p className="mcp-where">
                  {t("mcp.caExtra")}
                  {snippet.ca.where !== "terminal" && (
                    <>
                      {" "}
                      <code>{snippet.ca.where}</code>
                    </>
                  )}
                </p>
                <div className="mcp-code-block">
                  <pre>
                    <code>{snippet.ca.text}</code>
                  </pre>
                  <button type="button" className="button secondary small mcp-copy" onClick={() => void copyText("ca", snippet.ca!.text)}>
                    {copied === "ca" ? t("mcp.copied") : t("mcp.copy")}
                  </button>
                </div>
              </>
            )}
            {!status?.running && <p className="mcp-note">{t("mcp.startFirst")}</p>}
          </div>
        )}
      </section>

      <section className="panel settings-section" aria-labelledby="mcp-keys-title">
        <header className="settings-section-head">
          <div>
            <h3 id="mcp-keys-title">{t("mcp.keysTitle")}</h3>
          </div>
        </header>
        {keys.length === 0 ? (
          <p className="mcp-empty">{t("mcp.noKeys")}</p>
        ) : (
          <div className="mcp-table-wrap table-scroll">
            <table className="mcp-table">
              <thead>
                <tr>
                  <SortableTh sortKey="name" sort={sort} onSort={onSort}>{t("mcp.keyName")}</SortableTh>
                  <th>{t("mcp.access")}</th>
                  <SortableTh sortKey="lastUsed" sort={sort} onSort={onSort}>{t("mcp.lastUsed")}</SortableTh>
                  <SortableTh sortKey="expiry" sort={sort} onSort={onSort}>{t("mcp.expiry")}</SortableTh>
                  <th className="col-actions" />
                </tr>
              </thead>
              <tbody>
                {sortedKeys.map((key) => {
                  const state = keyState(key);
                  return (
                    <tr key={key.id} className={state}>
                      <td>
                        <strong>{key.name}</strong>
                        <small>
                          <code>{key.prefix}…</code> · {day(key.createdAt)}
                        </small>
                      </td>
                      <td>
                        <span className="mcp-chips">
                          {key.scopes.map((scope) => (
                            <span key={scope} className="mcp-scope-chip">
                              {t(scopeKey(scope))}
                            </span>
                          ))}
                        </span>
                        <small>{key.siteIds.length ? key.siteIds.join(", ") : t("mcp.allSites")}</small>
                      </td>
                      <td>{day(key.lastUsedAt)}</td>
                      <td>
                        {state === "active" ? (key.expiresAt ? day(key.expiresAt) : t("mcp.never")) : <span className="mcp-badge">{t(`mcp.state.${state}` as MessageKey)}</span>}
                      </td>
                      <td className="mcp-actions col-actions">
                        {state === "active" && (
                          <button type="button" className="button secondary small" disabled={busy} onClick={() => setConfirmRevoke(key)}>
                            {t("mcp.revoke")}
                          </button>
                        )}
                      </td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
          </div>
        )}
        {confirmRevoke && (
          <div className="settings-confirm" role="alertdialog" aria-label={t("mcp.revoke")}>
            <p>{t("mcp.revokeConfirm", { name: confirmRevoke.name })}</p>
            <div className="settings-actions">
              <button type="button" className="button secondary" onClick={() => setConfirmRevoke(null)} disabled={busy}>
                {t("common.cancel")}
              </button>
              <button
                type="button"
                className="button danger"
                disabled={busy}
                onClick={() =>
                  void run(async () => {
                    await RevokeMCPKey(confirmRevoke.id);
                    setConfirmRevoke(null);
                    await load();
                  })
                }
              >
                {t("mcp.revoke")}
              </button>
            </div>
          </div>
        )}
      </section>

      <section className="panel settings-section" aria-labelledby="mcp-audit-title">
        <header className="settings-section-head">
          <div>
            <h3 id="mcp-audit-title">{t("mcp.auditTitle")}</h3>
            <p>{t("mcp.auditIntro")}</p>
          </div>
          <button type="button" className="button secondary small" disabled={busy} onClick={() => void load()}>
            {t("mcp.refresh")}
          </button>
        </header>
        {audit.length === 0 ? (
          <p className="mcp-empty">{t("mcp.noAudit")}</p>
        ) : (
          <div className="mcp-table-wrap">
            <table className="mcp-table mcp-audit">
              <tbody>
                {audit.map((entry) => (
                  <tr key={entry.id} className={entry.ok ? "" : "failed"}>
                    <td className="mcp-time">{entry.createdAt.replace("T", " ").slice(0, 19)}</td>
                    <td>{entry.keyName}</td>
                    <td>
                      <code>{entry.tool}</code>
                    </td>
                    <td>{entry.ok ? <span className="mcp-ok">{t("mcp.ok")}</span> : <span className="mcp-fail">{entry.detail || t("mcp.failed")}</span>}</td>
                    <td className="mcp-ms">{entry.durationMs} ms</td>
                  </tr>
                ))}
              </tbody>
            </table>
            {audit.length >= 100 && (
              <button
                type="button"
                className="button secondary wide"
                disabled={busy}
                onClick={() =>
                  void run(async () => {
                    const more = (await ListMCPAudit(audit[audit.length - 1].id)) as Audit[];
                    setAudit((current) => [...current, ...(more ?? [])]);
                  })
                }
              >
                {t("mcp.more")}
              </button>
            )}
          </div>
        )}
      </section>
    </div>
  );
}
