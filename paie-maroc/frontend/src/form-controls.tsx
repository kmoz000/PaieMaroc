import { useId } from "react";
import type { ButtonHTMLAttributes, ReactNode } from "react";
import { t } from "./i18n";
import { translateKnown } from "./i18n/errors";
import type { RuleId } from "./rules/legal-catalog";
import { FieldLabel, FieldRoot } from "./rules/rule-field";
import { Select as DsSelect } from "./ds-select";

// Lightweight field wrappers sharing App.tsx's `.field.pm-control` markup.
//
// Label rule (design system):
// - search / filter text fields: NO visible label. Magnifier icon + placeholder;
//   the label is kept for assistive tech only (visually-hidden <label>).
// - regular form fields: a visible label; the placeholder never repeats it —
//   only a format example ("ex. 6389408") or nothing.

/**
 * Button whose width never changes while an action runs: the idle label stays
 * in the layout (visibility: hidden) and a centred spinner overlays it. The
 * busy text is announced through a visually hidden span, so the accessible
 * name while busy is `busyText` (e.g. « Enregistrement… »).
 */
export function BusyButton({
  busy,
  busyText,
  disabled,
  className = "button",
  children,
  ...rest
}: ButtonHTMLAttributes<HTMLButtonElement> & {
  busy: boolean;
  /** Announced to assistive tech while busy; never shown visually. */
  busyText: string;
}) {
  return (
    <button
      {...rest}
      className={busy ? `${className} is-busy` : className}
      disabled={disabled || busy}
      aria-busy={busy || undefined}
    >
      <span className="busy-content" aria-hidden={busy || undefined}>
        {children}
      </span>
      {busy && (
        <span className="visually-hidden" role="status">
          {busyText}
        </span>
      )}
    </button>
  );
}

/** Search / filter text field: icon + placeholder, hidden label, clear button. */
export function SearchInput({
  label,
  value,
  set,
  placeholder,
  autoFocus,
  className = "",
}: {
  /** Accessible name (visually hidden). */
  label: string;
  value: string;
  set: (value: string) => void;
  placeholder?: string;
  autoFocus?: boolean;
  className?: string;
}) {
  const id = useId();
  return (
    <div className={`search-control ${className}`.trim()} role="search">
      <label className="visually-hidden" htmlFor={id}>
        {label}
      </label>
      <svg viewBox="0 0 24 24" width="15" height="15" aria-hidden="true" focusable="false">
        <circle cx="11" cy="11" r="6.5" fill="none" stroke="currentColor" strokeWidth="2" />
        <path d="m16 16 4.5 4.5" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" />
      </svg>
      <input
        id={id}
        type="search"
        value={value}
        onChange={(event) => set(event.target.value)}
        placeholder={placeholder}
        autoFocus={autoFocus}
      />
      {/* The clear button's slot is always reserved: typing never shifts the field. */}
      <button
        type="button"
        className="search-clear"
        onClick={() => set("")}
        aria-label={t("app.effacerLaRecherche")}
        disabled={!value}
      >
        ×
      </button>
    </div>
  );
}

export function Input({
  label,
  value,
  set,
  hint,
  error,
  type = "text",
  placeholder,
  disabled,
  inputMode,
  maxLength,
  required = false,
  list,
  onBlur,
  name,
  rule,
}: {
  label: string;
  value: string;
  set: (value: string) => void;
  hint?: string;
  error?: string;
  type?: string;
  placeholder?: string;
  disabled?: boolean;
  inputMode?: "text" | "numeric" | "decimal" | "tel" | "email";
  maxLength?: number;
  required?: boolean;
  list?: string;
  /** Normalisation when the field loses focus (ma-validation.ts). */
  onBlur?: () => void;
  /** Form field name (deep links from the notifications centre focus it). */
  name?: string;
  /** Legal tooltip (« ? ») of the rule behind this field. */
  rule?: RuleId;
}) {
  const id = useId();
  return (
    <FieldRoot rule={rule} className={`field pm-control ${error ? "invalid" : ""}`} htmlFor={id}>
      <span className="control-label">
        <FieldLabel id={id} label={label} rule={rule} />
        {hint && <small>{hint}</small>}
      </span>
      <span className="control-shell">
        <input
          id={id}
          name={name}
          type={type}
          value={value}
          onChange={(event) => set(event.target.value)}
          onBlur={onBlur}
          placeholder={placeholder}
          disabled={disabled}
          inputMode={inputMode}
          maxLength={maxLength}
          required={required}
          list={list}
          aria-invalid={Boolean(error)}
          aria-describedby={error ? `${id}-error` : undefined}
        />
      </span>
      {error && (
        <small className="field-error" id={`${id}-error`}>
          {translateKnown(error)}
        </small>
      )}
    </FieldRoot>
  );
}

export function Select({
  label,
  value,
  set,
  children,
  hint,
  disabled,
}: {
  label: string;
  value: string;
  set: (value: string) => void;
  children: ReactNode;
  hint?: string;
  disabled?: boolean;
}) {
  const id = useId();
  return (
    <label className="field pm-control" htmlFor={id}>
      <span className="control-label">
        {label}
        {hint && <small>{hint}</small>}
      </span>
      <span className="control-shell">
        <DsSelect id={id} value={value} onChange={(event) => set(event.target.value)} disabled={disabled}>
          {children}
        </DsSelect>
      </span>
    </label>
  );
}

export function Toggle({
  label,
  checked,
  set,
  hint,
  disabled,
}: {
  label: string;
  checked: boolean;
  set: (value: boolean) => void;
  hint?: string;
  disabled?: boolean;
}) {
  return (
    <label className="pm-toggle">
      <input type="checkbox" checked={checked} onChange={(event) => set(event.target.checked)} disabled={disabled} />
      <span>
        {label}
        {hint && <small>{hint}</small>}
      </span>
    </label>
  );
}
