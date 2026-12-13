import { useId } from "react";
import type { ReactNode } from "react";

// Lightweight field wrappers sharing App.tsx's `.field.pm-control` markup.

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
}) {
  const id = useId();
  return (
    <label className={`field pm-control ${error ? "invalid" : ""}`} htmlFor={id}>
      <span className="control-label">
        {label}
        {hint && <small>{hint}</small>}
      </span>
      <span className="control-shell">
        <input
          id={id}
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
          {error}
        </small>
      )}
    </label>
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
        <select id={id} value={value} onChange={(event) => set(event.target.value)} disabled={disabled}>
          {children}
        </select>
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
