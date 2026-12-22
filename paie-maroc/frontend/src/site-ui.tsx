// Small site-colour widgets: the frame colour assigned to each site
// (établissement) is shown wherever data belongs to a site.
import { SITE_COLORS, isSiteColor, siteColorOf, siteStyle } from "./site-colors";
import { t } from "./i18n";

type SiteLike = { id: string; name: string; color?: string };

type SiteDetails = { address: string; cnssAffiliate: string; rib: string };
type SiteWithDetails = SiteLike & Partial<SiteDetails> & { isLocal?: boolean };
type CompanyDetails = { address?: string; city?: string; affiliateCnss?: string; rib?: string };

/** The first site (the one created at setup, SITE-01), else the local one, else the first listed. */
export function firstSite<T extends SiteWithDetails>(sites: T[], exceptId = ""): T | undefined {
  const others = sites.filter((s) => s.id !== exceptId);
  return others.find((s) => s.id === "SITE-01") ?? others.find((s) => s.isLocal) ?? others[0];
}

/**
 * « Reprendre les données du premier site »: address, CNSS affiliation and RIB
 * of the first site; a field it leaves empty falls back to the company settings
 * (the first site's company details). Returns null when there is nothing to copy.
 */
export function firstSiteDefaults(sites: SiteWithDetails[], company?: CompanyDetails | null, exceptId = ""): (SiteDetails & { from: string }) | null {
  const source = firstSite(sites, exceptId);
  const companyAddress = [company?.address, company?.city].map((v) => (v ?? "").trim()).filter(Boolean).join(", ");
  const details = {
    address: source?.address?.trim() || companyAddress,
    cnssAffiliate: source?.cnssAffiliate?.trim() || (company?.affiliateCnss ?? "").trim(),
    rib: source?.rib?.trim() || (company?.rib ?? "").trim(),
  };
  if (!details.address && !details.cnssAffiliate && !details.rib) return null;
  return { ...details, from: source?.name || t("site.theCompany") };
}

/** Coloured dot (decorative: the site name is always shown next to it). */
export function SiteDot({ color }: { color?: string }) {
  return <i className="site-dot" style={siteStyle(color)} aria-hidden="true" />;
}

/** Site name chip with its colour marker. */
export function SiteChip({ sites, siteId, compact = false }: { sites: SiteLike[] | undefined; siteId: string | undefined; compact?: boolean }) {
  const id = (siteId || "SITE-01").toUpperCase();
  const site = sites?.find((s) => s.id.toUpperCase() === id);
  const label = site?.name || id;
  return (
    <span className={`site-chip${compact ? " compact" : ""}`} style={siteStyle(siteColorOf(sites, id))} title={`${label} (${id})`}>
      <i className="site-dot" aria-hidden="true" />
      <span>{compact ? id : label}</span>
    </span>
  );
}

/** Accessible swatch picker (radio group) over the curated palette. */
export function SiteColorPicker({
  value,
  onChange,
  usedBy = {},
  legend = t("wizard.siteColor"),
}: {
  value: string;
  onChange: (hex: string) => void;
  /** hex → name of another site already using it (shown as a hint). */
  usedBy?: Record<string, string>;
  legend?: string;
}) {
  const current = isSiteColor(value) ? value.toUpperCase() : "";
  return (
    <fieldset className="site-color-picker">
      <legend>{legend}</legend>
      <div role="radiogroup" aria-label={legend}>
        {SITE_COLORS.map((color) => {
          const taken = usedBy[color.hex];
          const label = taken ? t("site.colorTaken", { color: color.name, site: taken }) : color.name;
          return (
            <label key={color.hex} className={`site-swatch${current === color.hex ? " selected" : ""}`} title={label} style={siteStyle(color.hex)}>
              <input
                type="radio"
                name="site-color"
                value={color.hex}
                checked={current === color.hex}
                onChange={() => onChange(color.hex)}
                aria-label={label}
              />
              <i aria-hidden="true" />
            </label>
          );
        })}
      </div>
    </fieldset>
  );
}
