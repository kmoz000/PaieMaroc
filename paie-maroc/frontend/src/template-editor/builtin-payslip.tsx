import { useCallback, useEffect, useRef, useState } from "react";
import { ListPeriods, RenderPayslipsPDF } from "../../wailsjs/go/main/App";
import { Select } from "../ds-select";
import { BusyButton } from "../form-controls";
import { intlLocale, t as tr } from "../i18n";
import PdfPreview from "./pdf-preview";

type EmployeeOption = { id: string; firstName: string; lastName: string };

const errorText = (reason: unknown) =>
  typeof reason === "string" ? reason : reason instanceof Error ? reason.message : tr("tpl.operationImpossible");

const A4_WIDTH_PX = 794; // 210 mm at 96 dpi

function monthLabel(period: string) {
  const [y, m] = period.split("-").map(Number);
  if (!y || !m) return period;
  return new Date(y, m - 1, 1).toLocaleDateString(intlLocale(), { month: "long", year: "numeric" });
}

/**
 * The built-in payslip listed among the document models: read-only, previewed
 * with real data (latest month, one employee). Same renderer as every payslip
 * export (RenderPayslipsPDF); nothing here is saved or synced.
 */
export default function BuiltinPayslipModel({ employees }: { employees: EmployeeOption[] }) {
  const [period, setPeriod] = useState("");
  const [employeeId, setEmployeeId] = useState(employees[0]?.id ?? "");
  const [preview, setPreview] = useState<{ pdf: string; pages: number } | null>(null);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const [width, setWidth] = useState(0);
  const inFlight = useRef(false);
  const host = useRef<HTMLDivElement>(null);

  useEffect(() => {
    let live = true;
    ListPeriods()
      .then((list) => {
        if (!live) return;
        const latest = (list as unknown as { period: string }[])[0]?.period ?? "";
        setPeriod(latest);
        if (!latest) setError(tr("tpl.bulletinAucunMois"));
      })
      .catch((reason) => live && setError(errorText(reason)));
    return () => {
      live = false;
    };
  }, []);

  useEffect(() => {
    if (!employeeId && employees[0]) setEmployeeId(employees[0].id);
  }, [employees, employeeId]);

  useEffect(() => {
    const el = host.current;
    if (!el || typeof ResizeObserver === "undefined") return;
    const observer = new ResizeObserver(([entry]) => setWidth(entry.contentRect.width));
    observer.observe(el);
    return () => observer.disconnect();
  }, []);

  const run = useCallback(async () => {
    if (!period || !employeeId || inFlight.current) return;
    inFlight.current = true;
    setBusy(true);
    try {
      const file = (await RenderPayslipsPDF({ period, employeeIds: [employeeId], zip: false } as never)) as unknown as { pdfBase64: string; pages: number };
      setPreview({ pdf: file.pdfBase64, pages: file.pages });
      setError("");
    } catch (reason) {
      setPreview(null);
      setError(errorText(reason));
    } finally {
      inFlight.current = false;
      setBusy(false);
    }
  }, [period, employeeId]);

  useEffect(() => {
    void run();
  }, [run]);

  const zoom = width > 0 ? Math.min(1.25, Math.max(0.5, (width - 32) / A4_WIDTH_PX)) : 1;

  return (
    <div className="wd-main wd-builtin-payslip" aria-label={tr("tpl.bulletinIntegre")}>
      <div className="wd-titlebar">
        <strong className="wd-builtin-title">{tr("tpl.bulletinIntegre")}</strong>
        <span className="wd-spacer" />
        <span className="wd-badge">{tr("tpl.lectureSeule")}</span>
      </div>
      <p className="wd-muted wd-builtin-note">{tr("tpl.bulletinIntegreNote")}</p>
      <div className="wd-preview" ref={host}>
        <div className="wd-preview-bar">
          <Select aria-label={tr("tpl.salariePourLapercu")} className="wd-select" value={employeeId} onChange={(e) => setEmployeeId(e.target.value)}>
            {!employees.length && <option value="">{tr("tpl.aucunSalarie")}</option>}
            {employees.map((e) => (
              <option key={e.id} value={e.id}>
                {e.lastName} {e.firstName}
              </option>
            ))}
          </Select>
          {period && <span className="wd-muted">{tr("tpl.bulletinMois", { month: monthLabel(period) })}</span>}
          <BusyButton busy={busy} busyText={tr("tpl.generation")} type="button" className="wd-mini" onClick={() => void run()} disabled={busy || !employeeId || !period}>
            {tr("tpl.actualiser")}
          </BusyButton>
        </div>
        {error && (
          <p className="wd-error" role="alert">
            {error}
          </p>
        )}
        {preview && <PdfPreview pdfBase64={preview.pdf} zoom={zoom} />}
      </div>
    </div>
  );
}
