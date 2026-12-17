import { Toggle } from "./form-controls";

/**
 * Standalone, controlled toggle for the payroll pay-frequency switch
 * (CompanySettings.payFrequency: "monthly" by default, "quinzaine" = twice a
 * month). Kept separate so it can be dropped into the company-settings form
 * without touching App.tsx.
 *
 * INTEGRATION NOTE (not wired yet — owner of company-settings.tsx / App.tsx):
 *   1. Add `payFrequency?: string;` to the CompanySettings type in
 *      company-settings.tsx (the Go field is `payFrequency`, omitempty).
 *   2. Render <PayFrequencyToggle value={settings.payFrequency}
 *        onChange={(v) => setSettings({ ...settings, payFrequency: v })} />
 *      inside the company settings form; it round-trips through the existing
 *      GetCompanySettings / SaveCompanySettings bindings with no new call.
 *   3. When the switch is on, call the new Go binding
 *      App.CalculateQuinzainePeriod(period, siteID) and show its first/second
 *      half bulletins; leave CalculatePeriod for the monthly view. (The Wails
 *      binding for the new method is generated at build; regenerate bindings.)
 */
export function PayFrequencyToggle({
  value,
  onChange,
  disabled,
}: {
  value?: string;
  onChange: (scheme: string) => void;
  disabled?: boolean;
}) {
  const twiceMonthly = (value ?? "").toLowerCase() === "quinzaine";
  return (
    <Toggle
      label="Paie deux fois par mois (quinzaine)"
      hint="Deux bulletins par mois : 1–15 (acompte) puis 16–fin (solde). Par défaut, un seul bulletin mensuel."
      checked={twiceMonthly}
      set={(on) => onChange(on ? "quinzaine" : "monthly")}
      disabled={disabled}
    />
  );
}
