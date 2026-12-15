import { useEffect, useState } from "react";
import { GetCNSSExportSettings, SaveCNSSExportSettings } from "../wailsjs/go/main/App";
import { t } from "./i18n";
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

/** e-BDS options: declare 26 days for everyone; never under the SMIG (amount settable, legal by default). */
export function CnssExportOptions() {
  const [settings, setSettings] = useState<CnssExportSettings | null>(null);
  const [amount, setAmount] = useState("");
  const [error, setError] = useState("");
  const [saved, setSaved] = useState(false);
  const [busy, setBusy] = useState(false);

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

  async function save(next: CnssExportSettings) {
    setBusy(true);
    setError("");
    setSaved(false);
    try {
      const stored = (await SaveCNSSExportSettings(next as never)) as unknown as CnssExportSettings;
      setSettings(stored);
      setAmount(stored.smigMonthlyCentimes ? formatCentimes(stored.smigMonthlyCentimes) : "");
      setSaved(true);
    } catch (failure) {
      setError(errorText(failure));
    } finally {
      setBusy(false);
    }
  }

  const effective = settings.smigMonthlyCentimes || legal;

  return (
    <section className="cnss-options" aria-labelledby="cnss-options-title">
      <h3 id="cnss-options-title">{t("cnssopt.title")}</h3>
      <label className="cnss-option">
        <input
          type="checkbox"
          checked={settings.forceFullMonth}
          disabled={busy}
          onChange={(event) => void save({ ...settings, forceFullMonth: event.target.checked })}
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
          disabled={busy}
          onChange={(event) => void save({ ...settings, smigFloor: event.target.checked })}
        />
        <span>
          <strong>{t("cnssopt.smigFloor", { amount: formatCentimes(effective) })}</strong>
          <small>{t("cnssopt.smigFloorHint")}</small>
        </span>
      </label>
      <form
        className="cnss-smig"
        onSubmit={(event) => {
          event.preventDefault();
          if (typed === null) return;
          void save({ ...settings, smigMonthlyCentimes: typed });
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
              disabled={busy}
              onChange={(event) => {
                setAmount(event.target.value);
                setSaved(false);
              }}
            />
            <em>{CURRENCY}</em>
          </span>
        </label>
        <button type="submit" className="button secondary small" disabled={busy || typed === null || typed === settings.smigMonthlyCentimes}>
          {t("cnssopt.save")}
        </button>
        {settings.smigMonthlyCentimes > 0 && (
          <button type="button" className="link-button" disabled={busy} onClick={() => void save({ ...settings, smigMonthlyCentimes: 0 })}>
            {t("cnssopt.useLegal")}
          </button>
        )}
        <small className="cnss-smig-legal">{t("cnssopt.legal", { amount: formatCentimes(legal) })}</small>
      </form>
      {(amountError || error) && (
        <p className="cnss-options-error" role="alert">
          {amountError || error}
        </p>
      )}
      {saved && !error && (
        <p className="cnss-options-saved" role="status">
          {t("cnssopt.saved")}
        </p>
      )}
    </section>
  );
}
