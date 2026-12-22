import { useEffect, useState } from "react";
import { GetCNSSExportSettings, SaveCNSSExportSettings } from "../wailsjs/go/main/App";
import { t } from "./i18n";
import { useAutoSave } from "./auto-save";
import "./cnss-export-options.css";

const CURRENCY = "MAD";

export type CnssExportSettings = {
  forceFullMonth: boolean;
  smigFloor: boolean;
  /** 0 = the legal SMIG. */
  smigMonthlyCentimes: number;
  legalSmigMonthlyCentimes: number;
};

/** "3 422,72" / "3422.72" / "3 422" → centimes; null when not a positive amount. */
export function parseMadToCentimes(text: string): number | null {
  const clean = text.replace(/[\s  ]/g, "").replace(/MAD|DH/gi, "").replace(",", ".");
  if (!/^\d+(\.\d{1,2})?$/.test(clean)) return null;
  const centimes = Math.round(Number(clean) * 100);
  return centimes > 0 ? centimes : null;
}

export function formatCentimes(centimes: number): string {
  return (centimes / 100).toLocaleString("fr-MA", { minimumFractionDigits: 2, maximumFractionDigits: 2 });
}

function errorText(error: unknown) {
  const text = error instanceof Error ? error.message : String(error);
  return text.replace(/^smigMonthlyCentimes:\s*/, "");
}

/**
 * e-BDS options: declare 26 days for everyone; never under the SMIG (amount
 * settable, legal by default). Auto-saved (auto-save.ts): each change is saved
 * ~500 ms later, the latest value winning; no « Enregistrer » button.
 */
export function CnssExportOptions() {
  const [settings, setSettings] = useState<CnssExportSettings | null>(null);
  const [amount, setAmount] = useState("");
  const autoSave = useAutoSave(
    (next: CnssExportSettings) => SaveCNSSExportSettings(next as never) as unknown as Promise<CnssExportSettings>,
    {
      // Only the server's answer to the latest change is applied (never an older one).
      onSaved: (stored) => {
        setSettings(stored);
        setAmount((typedNow) => {
          const current = typedNow.trim() === "" ? 0 : parseMadToCentimes(typedNow);
          return current === stored.smigMonthlyCentimes ? typedNow : stored.smigMonthlyCentimes ? formatCentimes(stored.smigMonthlyCentimes) : "";
        });
      },
      describeError: errorText,
    },
  );

  useEffect(() => {
    let live = true;
    Promise.resolve()
      .then(() => GetCNSSExportSettings())
      .then((value) => {
        if (!live) return;
        const next = value as unknown as CnssExportSettings;
        setSettings(next);
        setAmount(next.smigMonthlyCentimes ? formatCentimes(next.smigMonthlyCentimes) : "");
      })
      .catch(() => {
        if (live) setSettings(null); // browser preview or no rights: the block stays hidden
      });
    return () => {
      live = false;
    };
  }, []);

  if (!settings) return null;

  const legal = settings.legalSmigMonthlyCentimes;
  const typed = amount.trim() === "" ? 0 : parseMadToCentimes(amount);
  const amountError = typed === null ? t("cnssopt.amountInvalid") : "";

  /** Shows the change at once and saves it shortly after. */
  function change(next: CnssExportSettings) {
    setSettings(next);
    autoSave.schedule(next);
  }
  function changeAmount(text: string) {
    setAmount(text);
    const centimes = text.trim() === "" ? 0 : parseMadToCentimes(text);
    if (centimes !== null) change({ ...settings!, smigMonthlyCentimes: centimes });
  }

  const effective = settings.smigMonthlyCentimes || legal;
  const problem = amountError || (autoSave.state === "error" ? autoSave.error : "");
  const status = autoSave.state === "saving" || autoSave.state === "pending" ? t("common.saving") : autoSave.state === "saved" ? t("cnssopt.saved") : "";

  return (
    <section className="cnss-options" aria-labelledby="cnss-options-title">
      <h3 id="cnss-options-title">{t("cnssopt.title")}</h3>
      <label className="cnss-option">
        <input
          type="checkbox"
          checked={settings.forceFullMonth}
          onChange={(event) => change({ ...settings, forceFullMonth: event.target.checked })}
        />
        <span>
          <strong>{t("cnssopt.force26")}</strong>
          <small>{t("cnssopt.force26Hint")}</small>
        </span>
      </label>
      <label className="cnss-option">
        <input
          type="checkbox"
          checked={settings.smigFloor}
          onChange={(event) => change({ ...settings, smigFloor: event.target.checked })}
        />
        <span>
          <strong>{t("cnssopt.smigFloor", { amount: formatCentimes(effective) })}</strong>
          <small>{t("cnssopt.smigFloorHint")}</small>
        </span>
      </label>
      <form
        className="cnss-smig"
        noValidate
        onSubmit={(event) => {
          event.preventDefault();
          void autoSave.flush();
        }}
      >
        <label>
          <span>{t("cnssopt.smigAmount")}</span>
          <span className="cnss-smig-input">
            <input
              inputMode="decimal"
              value={amount}
              placeholder={formatCentimes(legal)}
              aria-invalid={Boolean(amountError)}
              onChange={(event) => changeAmount(event.target.value)}
            />
            <em>{CURRENCY}</em>
          </span>
        </label>
        {settings.smigMonthlyCentimes > 0 && (
          <button type="button" className="link-button" onClick={() => changeAmount("")}>
            {t("cnssopt.useLegal")}
          </button>
        )}
        <small className="cnss-smig-legal">{t("cnssopt.legal", { amount: formatCentimes(legal) })}</small>
      </form>
      {/* One line always present: the state changes, the layout does not. */}
      <p className={problem ? "cnss-options-error" : "cnss-options-saved"} role={problem ? "alert" : "status"}>
        {problem || status}
      </p>
    </section>
  );
}
