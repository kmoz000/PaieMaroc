// Small site-colour widgets: the frame colour assigned to each site
// (établissement) is shown wherever data belongs to a site.
import { SITE_COLORS, isSiteColor, siteColorOf, siteStyle } from "./site-colors";

type SiteLike = { id: string; name: string; color?: string };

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
  legend = "Couleur du site",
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
          const label = taken ? `${color.name} (déjà utilisée par ${taken})` : color.name;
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
