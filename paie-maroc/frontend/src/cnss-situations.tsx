// Préétabli employees the payroll could not declare: the user chooses their
// e-BDS situation (SO, CS…), stored per period, and the next generation
// writes their B02 line with 0 jour / 0 salaire. Without a choice the line is
// left out and Damancom will probably refuse the file (warned).
import { useState } from "react";
import { SaveCNSSSituation } from "../wailsjs/go/main/App";
import { Select } from "./ds-select";
import { friendlyError } from "./document-output";
import { t } from "./i18n";
import type { MessageKey } from "./i18n/locales/fr";

export type PreEstablishedLine = {
  cnss: string;
  name: string;
  employeeId?: string;
  reason: string;
  /** Chosen code ("" = none: the line is left out). */
  situation: string;
};

/** Codes of the e-BDS spec for a B02 line at 0 jour / 0 salaire (internal/cnss SituationCodes). */
export const situationCodes: { code: string; key: MessageKey }[] = [
  { code: "SO", key: "cnssSit.SO" },
  { code: "DE", key: "cnssSit.DE" },
  { code: "IT", key: "cnssSit.IT" },
  { code: "IL", key: "cnssSit.IL" },
  { code: "AT", key: "cnssSit.AT" },
  { code: "CS", key: "cnssSit.CS" },
  { code: "MS", key: "cnssSit.MS" },
  { code: "MP", key: "cnssSit.MP" },
];

export function CNSSSituations({ period, lines }: { period: string; lines: PreEstablishedLine[] }) {
  const [chosen, setChosen] = useState<Record<string, string>>(() =>
    Object.fromEntries(lines.map((line) => [line.cnss, line.situation ?? ""])),
  );
  const [status, setStatus] = useState("");
  if (!lines.length) return null;
  const missing = lines.filter((line) => !chosen[line.cnss]).length;

  const choose = async (line: PreEstablishedLine, code: string) => {
    const previous = chosen[line.cnss] ?? "";
    setChosen((current) => ({ ...current, [line.cnss]: code }));
    try {
      await SaveCNSSSituation(period, line.cnss, code);
      setStatus(t("cnssSit.saved"));
    } catch (error) {
      setChosen((current) => ({ ...current, [line.cnss]: previous }));
      setStatus(friendlyError(error));
    }
  };

  return (
    <div className="cnss-situations" data-testid="cnss-situations">
      <h3>{t("cnssSit.title", { count: lines.length })}</h3>
      <p role={missing ? "alert" : undefined}>
        {missing ? t("cnssSit.missing", { count: missing }) : t("cnssSit.complete")}
      </p>
      <table>
        <thead>
          <tr>
            <th>{t("cnssSit.employee")}</th>
            <th>{t("cnssSit.reason")}</th>
            <th>{t("cnssSit.situation")}</th>
          </tr>
        </thead>
        <tbody>
          {lines.map((line) => (
            <tr key={line.cnss}>
              <td>
                {line.name} · CNSS {line.cnss}
              </td>
              <td>{line.reason}</td>
              <td>
                <Select
                  aria-label={t("cnssSit.selectLabel", { name: line.name })}
                  value={chosen[line.cnss] ?? ""}
                  onChange={(event) => void choose(line, event.target.value)}
                >
                  <option value="">{t("cnssSit.none")}</option>
                  {situationCodes.map((item) => (
                    <option key={item.code} value={item.code}>
                      {item.code} · {t(item.key)}
                    </option>
                  ))}
                </Select>
              </td>
            </tr>
          ))}
        </tbody>
      </table>
      {status ? <p className="cnss-situations-status">{status}</p> : null}
    </div>
  );
}
