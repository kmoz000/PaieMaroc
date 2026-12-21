import { useEffect, useState } from "react";
import { GetCompanySettings, GetSiteIdentities, NormalizeDocumentAsset, NormalizeLogo, SaveSiteIdentityEdit } from "../wailsjs/go/main/App";
import { LetterheadSection, blankLetterhead, normalizeLetterhead, type Letterhead } from "./letterhead-settings";
import { Select } from "./ds-select";
import { t, type MessageKey } from "./i18n";
import "./site-identity.css";

type Identity = {
  legalName: string;
  address: string;
  city: string;
  ice: string;
  if: string;
  rc: string;
  patente: string;
  affiliateCnss: string;
  letterhead?: Letterhead | null;
};
type Company = { name: string; address: string; city: string; ice: string; if: string; rc: string; patente: string; affiliateCnss: string };

const empty: Identity = { legalName: "", address: "", city: "", ice: "", if: "", rc: "", patente: "", affiliateCnss: "", letterhead: null };
const FIELDS: { key: Exclude<keyof Identity, "letterhead">; label: MessageKey; numeric?: boolean }[] = [
  { key: "legalName", label: "sid.legalName" },
  { key: "address", label: "sid.address" },
  { key: "city", label: "sid.city" },
  { key: "ice", label: "sid.ice", numeric: true },
  { key: "if", label: "sid.if", numeric: true },
  { key: "rc", label: "sid.rc" },
  { key: "patente", label: "sid.patente", numeric: true },
  { key: "affiliateCnss", label: "sid.affiliateCnss", numeric: true },
];

/** Sites page: legal identity and letterhead of a site that is a separate company. */
export function SiteIdentityPanel({ sites, notify }: { sites: { id: string; name: string }[]; notify: (message: string) => void }) {
  const [siteId, setSiteId] = useState(sites[0]?.id ?? "SITE-01");
  const [all, setAll] = useState<Record<string, Identity>>({});
  const [draft, setDraft] = useState<Identity>(empty);
  const [company, setCompany] = useState<Company | null>(null);
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    let live = true;
    Promise.resolve()
      .then(() => Promise.all([GetSiteIdentities(), GetCompanySettings()]))
      .then(([identities, settings]) => {
        if (!live) return;
        setAll((identities ?? {}) as Record<string, Identity>);
        setCompany(settings as unknown as Company);
      })
      .catch(() => undefined);
    return () => {
      live = false;
    };
  }, []);

  // The identity as the form loaded it: only the fields changed from it are
  // saved over the stored identity (a change received meanwhile is kept).
  const [loaded, setLoaded] = useState<Identity>(empty);
  useEffect(() => {
    const current = all[siteId];
    const value = current ? { ...empty, ...current, letterhead: current.letterhead ? normalizeLetterhead(current.letterhead) : null } : empty;
    setDraft(value);
    setLoaded(value);
  }, [all, siteId]);

  const set = (key: Exclude<keyof Identity, "letterhead">) => (value: string) => setDraft((d) => ({ ...d, [key]: value }));
  const shown: Company = {
    name: draft.legalName || company?.name || "",
    address: draft.address || company?.address || "",
    city: draft.city || company?.city || "",
    ice: draft.ice || company?.ice || "",
    if: draft.if || company?.if || "",
    rc: draft.rc || company?.rc || "",
    patente: draft.patente || company?.patente || "",
    affiliateCnss: draft.affiliateCnss || company?.affiliateCnss || "",
  };

  async function save() {
    setBusy(true);
    try {
      const saved = (await SaveSiteIdentityEdit(siteId, loaded as never, draft as never)) as unknown as Identity;
      window.dispatchEvent(new Event("site-identities-changed"));
      setAll((current) => ({ ...current, [siteId]: saved }));
      notify(t("sid.saved"));
    } catch (error) {
      notify(error instanceof Error ? error.message : String(error));
    } finally {
      setBusy(false);
    }
  }

  return (
    <section className="panel site-identity" aria-labelledby="site-identity-title">
      <header className="panel-head">
        <div>
          <h2 id="site-identity-title">{t("sid.title")}</h2>
          <p>{t("sid.intro")}</p>
        </div>
      </header>
      <div className="site-identity-body">
        <label className="field site-identity-site">
          <span>{t("sid.site")}</span>
          <Select value={siteId} onChange={(event) => setSiteId(event.target.value)} aria-label={t("sid.site")}>
            {sites.map((site) => (
              <option key={site.id} value={site.id}>
                {site.name} ({site.id})
              </option>
            ))}
          </Select>
        </label>
      <div className="site-identity-grid">
        {FIELDS.map((field) => (
          <label key={field.key} className="field site-identity-field">
            <span>{t(field.label)}</span>
            <input
              value={draft[field.key]}
              inputMode={field.numeric ? "numeric" : undefined}
              placeholder={company?.[field.key === "legalName" ? "name" : field.key] || ""}
              onChange={(event) => set(field.key)(event.target.value)}
            />
          </label>
        ))}
      </div>
      <p className="site-identity-note">{t("sid.fallback")}</p>
      <label className="pm-check">
        <input
          type="checkbox"
          checked={Boolean(draft.letterhead)}
          onChange={(event) => setDraft((d) => ({ ...d, letterhead: event.target.checked ? { ...blankLetterhead } : null }))}
        />
        {t("sid.ownLetterhead")}
      </label>
      {draft.letterhead && (
        <LetterheadSection
          value={draft.letterhead}
          set={(letterhead) => setDraft((d) => ({ ...d, letterhead }))}
          company={shown}
          readOnly={busy}
          normalizeLogo={(dataURL) => NormalizeLogo(dataURL)}
          normalizeAsset={(kind, dataURL) => NormalizeDocumentAsset(kind, dataURL)}
          notify={notify}
        />
      )}
      <div className="settings-actions">
        <button type="button" className="button primary" disabled={busy} onClick={() => void save()}>
          {t("sid.save")}
        </button>
      </div>
      </div>
    </section>
  );
}
