// On/off switch: a native button with role="switch", so Space and Enter
// toggle it without extra key handling. `busy` keeps the switch focusable and
// the same size (aria-disabled, clicks ignored) while the change is applied.
import type { ReactNode } from "react";
import "./ds-switch.css";

export function Switch({
  checked,
  onChange,
  children,
  busy = false,
  disabled = false,
  className = "",
  id,
}: {
  checked: boolean;
  onChange: (next: boolean) => void;
  /** Visible label (also the accessible name). */
  children: ReactNode;
  busy?: boolean;
  disabled?: boolean;
  className?: string;
  id?: string;
}) {
  return (
    <button
      id={id}
      type="button"
      role="switch"
      aria-checked={checked}
      aria-busy={busy || undefined}
      aria-disabled={busy || undefined}
      disabled={disabled}
      className={`ds-switch${busy ? " busy" : ""}${className ? ` ${className}` : ""}`}
      onClick={() => {
        if (!busy) onChange(!checked);
      }}
    >
      <span className="ds-switch-track" aria-hidden="true">
        <span className="ds-switch-thumb" />
      </span>
      <span className="ds-switch-label">{children}</span>
    </button>
  );
}
