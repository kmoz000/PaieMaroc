import { describe, expect, it, vi } from "vitest";
import { act, fireEvent, render, screen } from "@testing-library/react";
import { ExportFeedback, formatExportWarning, settleExport, useExportFeedback, type ExportWarning } from "./export-feedback";

const warning: ExportWarning = {
  employeeId: "E2",
  employee: "Bennani Sara",
  field: "rib",
  message: "RIB manquant ou incomplet (24 chiffres)",
  action: "salarié exclu du fichier",
};

/** An export button wired like the exports screen. */
function Harness({ call }: { call: () => Promise<{ warnings?: ExportWarning[] }> | { warnings?: ExportWarning[] } }) {
  const feedback = useExportFeedback();
  return (
    <>
      <button type="button" onClick={() => void feedback.run(call, (value) => ({ title: "Fichier enregistré", warnings: value.warnings }))}>
        Exporter
      </button>
      <ExportFeedback feedback={feedback.feedback} dismiss={feedback.dismiss} />
    </>
  );
}

async function click() {
  await act(async () => {
    fireEvent.click(screen.getByRole("button", { name: "Exporter" }));
  });
}

describe("settleExport", () => {
  it("turns every outcome into a visible result", async () => {
    expect((await settleExport(() => ({ warnings: [] }), () => ({ title: "ok" }))).tone).toBe("success");
    expect((await settleExport(async () => 1, () => ({ title: "ok", warnings: [warning] }))).tone).toBe("warning");
    const sync = await settleExport(() => {
      throw new Error("boom synchrone");
    }, () => ({ title: "ok" }));
    expect(sync).toMatchObject({ tone: "error", detail: "boom synchrone" });
    const rejected = await settleExport(() => Promise.reject("écriture du fichier: disque plein"), () => ({ title: "ok" }));
    expect(rejected.tone).toBe("error");
    expect(rejected.detail).toMatch(/disque plein/);
    expect((await settleExport(() => Promise.reject(new Error("enregistrement annulé")), () => ({ title: "ok" }))).tone).toBe("cancelled");
    const badDescribe = await settleExport(async () => null, () => {
      throw new TypeError("lecture impossible");
    });
    expect(badDescribe.tone).toBe("error");
    expect((await settleExport(() => Promise.reject(new Error("startDay: jour invalide")), () => ({ title: "ok" }))).detail).toBe("jour invalide");
  });

  it("formats a warning as employee, field, problem and action", () => {
    expect(formatExportWarning(warning)).toBe("Bennani Sara (E2) · RIB : RIB manquant ou incomplet (24 chiffres) — salarié exclu du fichier");
    expect(formatExportWarning({ field: "journalCode", message: "« OD » utilisé", action: "valeur par défaut utilisée" })).toBe(
      "Code journal : « OD » utilisé — valeur par défaut utilisée",
    );
  });
});

describe("export button feedback", () => {
  it("lists the warnings after a successful export", async () => {
    render(<Harness call={async () => ({ warnings: [warning] })} />);
    await click();
    const panel = screen.getByTestId("export-feedback");
    expect(panel).toHaveTextContent("Fichier enregistré");
    expect(panel).toHaveTextContent("1 point(s) à vérifier");
    expect(screen.getAllByRole("listitem")).toHaveLength(1);
    expect(screen.getByRole("listitem")).toHaveTextContent("Bennani Sara (E2)");
  });

  it("shows an error when the binding throws synchronously", async () => {
    const call = vi.fn(() => {
      throw new Error("binding absent");
    });
    render(<Harness call={call} />);
    await click();
    expect(screen.getByRole("alert")).toHaveTextContent("binding absent");
  });

  it("shows an error when the binding rejects, and shows it again on the next click", async () => {
    render(<Harness call={() => Promise.reject(new Error("écriture du fichier: permission refusée"))} />);
    await click();
    expect(screen.getByRole("alert")).toHaveTextContent("L’export a échoué");
    fireEvent.click(screen.getByRole("button", { name: "Fermer" }));
    expect(screen.queryByTestId("export-feedback")).toBeNull();
    await click();
    expect(screen.getByRole("alert")).toBeInTheDocument();
  });

  it("says when the save dialog was cancelled", async () => {
    render(<Harness call={() => Promise.reject(new Error("enregistrement annulé"))} />);
    await click();
    expect(screen.getByRole("status")).toHaveTextContent("Export annulé");
  });
});
