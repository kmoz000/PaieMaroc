// Form fields with a legal tooltip: the « ? » button must not sit inside the
// <label> (it would join the field's accessible name and be « labelled » by
// it), so such a field is a <div> whose label text alone is the <label>.
import type { ReactNode } from "react";
import type { RuleId } from "./legal-catalog";
import { LegalTip } from "./legal-tip";

export function FieldRoot({ rule, htmlFor, className, children }: { rule?: RuleId; htmlFor: string; className: string; children: ReactNode }) {
  return rule ? (
    <div className={className}>{children}</div>
  ) : (
    <label className={className} htmlFor={htmlFor}>
      {children}
    </label>
  );
}

/** Label text of a field, followed by its legal tooltip when `rule` is set. */
export function FieldLabel({ id, label, rule }: { id: string; label: ReactNode; rule?: RuleId }) {
  if (!rule) return <>{label}</>;
  return (
    <span className="control-label-main">
      <label htmlFor={id}>{label}</label>
      <LegalTip rule={rule} />
    </span>
  );
}
