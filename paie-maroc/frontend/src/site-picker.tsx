import { useEffect, useId, useRef, useState, type KeyboardEvent } from "react";
import { t } from "./i18n";
import { siteStyle } from "./site-colors";
import "./site-picker.css";

export type SitePickerSite = { id: string; name: string; color?: string; logo?: string };

type Option = { value: string; name: string; code?: string; color?: string; logo?: string };

/** Image source of a stored site logo (base64 PNG, or already a URL); undefined when none. */
export function siteLogoSrc(logo?: string): string | undefined {
  if (!logo) return undefined;
  return /^(data:|blob:|https?:)/.test(logo) ? logo : `data:image/png;base64,${logo}`;
}

/** Sites without a picker logo take their letterhead logo (keyed by site id); a picker logo always wins. */
export function withLetterheadLogos<S extends SitePickerSite>(sites: S[], letterheadLogos: Record<string, string>): S[] {
  return sites.map((s) => (s.logo || !letterheadLogos[s.id] ? s : { ...s, logo: letterheadLogos[s.id] }));
}

/** Two letters of the site name ("Siège principal" → "SP"); the placeholder when a site has no logo. */
export function siteInitials(name: string): string {
  const words = name
    .replace(/[^\p{L}\p{N}\s]/gu, " ")
    .split(/\s+/)
    .filter(Boolean);
  if (words.length === 0) return "?";
  const letters = words.length === 1 ? words[0].slice(0, 2) : words[0][0] + words[1][0];
  return letters.toLocaleUpperCase();
}

function SiteAvatar({ option }: { option: Option }) {
  if (option.logo) {
    return (
      <span className="site-avatar logo" aria-hidden="true">
        <img src={option.logo} alt="" />
      </span>
    );
  }
  if (option.value === "ALL") {
    return (
      <span className="site-avatar all" aria-hidden="true">
        <svg viewBox="0 0 24 24" width="15" height="15" focusable="false">
          <path
            d="M4 20V9l5-3v14M9 20V4l6 3v13M15 20v-9l5 2v7M3 20h18"
            fill="none"
            stroke="currentColor"
            strokeWidth="1.8"
            strokeLinecap="round"
            strokeLinejoin="round"
          />
        </svg>
      </span>
    );
  }
  return (
    <span className="site-avatar" style={siteStyle(option.color)} aria-hidden="true">
      {siteInitials(option.name)}
    </span>
  );
}

/** Active site of the top bar: a listbox with each site's logo (or coloured
 * initials), name and code, instead of the system select. */
export function SitePicker({
  sites,
  value,
  onChange,
}: {
  sites: SitePickerSite[];
  value: string;
  onChange: (value: string) => void;
}) {
  const options: Option[] = [
    { value: "ALL", name: t("shell.allSites", { count: sites.length }) },
    ...sites.map((s) => ({ value: s.id, name: s.name, code: s.id, color: s.color, logo: siteLogoSrc(s.logo) })),
  ];
  const selectedIndex = Math.max(0, options.findIndex((o) => o.value === value));
  const selected = options[selectedIndex];
  const [open, setOpen] = useState(false);
  const [active, setActive] = useState(selectedIndex);
  const root = useRef<HTMLDivElement>(null);
  const trigger = useRef<HTMLButtonElement>(null);
  const list = useRef<HTMLUListElement>(null);
  const id = useId();

  useEffect(() => {
    if (!open) return;
    const close = (event: MouseEvent) => {
      if (!root.current?.contains(event.target as Node)) setOpen(false);
    };
    document.addEventListener("mousedown", close);
    return () => document.removeEventListener("mousedown", close);
  }, [open]);

  useEffect(() => {
    if (open) list.current?.querySelector<HTMLElement>(`[data-index="${active}"]`)?.scrollIntoView({ block: "nearest" });
  }, [open, active]);

  const show = () => {
    setActive(selectedIndex);
    setOpen(true);
  };
  const pick = (index: number) => {
    setOpen(false);
    trigger.current?.focus();
    if (options[index].value !== value) onChange(options[index].value);
  };
  const onKeyDown = (event: KeyboardEvent) => {
    if (!open) {
      if (["ArrowDown", "ArrowUp", "Enter", " "].includes(event.key)) {
        event.preventDefault();
        show();
      }
      return;
    }
    const last = options.length - 1;
    if (event.key === "ArrowDown") setActive((i) => (i >= last ? 0 : i + 1));
    else if (event.key === "ArrowUp") setActive((i) => (i <= 0 ? last : i - 1));
    else if (event.key === "Home") setActive(0);
    else if (event.key === "End") setActive(last);
    else if (event.key === "Enter" || event.key === " ") pick(active);
    else if (event.key === "Escape" || event.key === "Tab") {
      setOpen(false);
      if (event.key === "Tab") return;
    } else return;
    event.preventDefault();
  };

  return (
    <div className={`site-picker${open ? " open" : ""}`} ref={root} onKeyDown={onKeyDown}>
      <button
        ref={trigger}
        type="button"
        className="site-picker-trigger"
        aria-haspopup="listbox"
        aria-expanded={open}
        aria-controls={`${id}-list`}
        aria-label={`${t("shell.activeSite")} : ${selected.name}`}
        aria-activedescendant={open ? `${id}-${active}` : undefined}
        onClick={() => (open ? setOpen(false) : show())}
      >
        <SiteAvatar option={selected} />
        <span className="site-picker-name">{selected.name}</span>
        {selected.code && <span className="site-picker-code">{selected.code}</span>}
        <span className="select-glyph" aria-hidden="true">
          <i />
        </span>
      </button>
      {open && (
        <ul className="site-picker-list" role="listbox" id={`${id}-list`} aria-label={t("shell.activeSite")} ref={list}>
          {options.map((option, index) => (
            <li
              key={option.value}
              id={`${id}-${index}`}
              data-index={index}
              role="option"
              aria-selected={option.value === value}
              className={`site-picker-option${index === active ? " active" : ""}`}
              onMouseMove={() => setActive(index)}
              onMouseDown={(event) => event.preventDefault()}
              onClick={() => pick(index)}
            >
              <SiteAvatar option={option} />
              <span className="site-picker-option-text">
                <strong>{option.name}</strong>
                {option.code && <small>{option.code}</small>}
              </span>
              {option.value === value && (
                <svg className="site-picker-check" viewBox="0 0 24 24" width="16" height="16" aria-hidden="true" focusable="false">
                  <path d="m5 12.5 4.5 4.5L19 7.5" fill="none" stroke="currentColor" strokeWidth="2.2" strokeLinecap="round" strokeLinejoin="round" />
                </svg>
              )}
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}
