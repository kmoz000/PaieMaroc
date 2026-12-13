import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";

const api = vi.hoisted(() => ({
  GetTelemetrySettings: vi.fn(),
  SaveTelemetrySettings: vi.fn(),
  ResetTelemetryID: vi.fn(),
  ListCrashReports: vi.fn(),
  PreviewCrashReport: vi.fn(),
  SendCrashReport: vi.fn(),
  ClearCrashReports: vi.fn(),
  ReportFrontendError: vi.fn(),
  TrackFeature: vi.fn(),
  TrackTiming: vi.fn(),
}));
vi.mock("../wailsjs/go/main/App", async (importOriginal) => ({ ...(await importOriginal<object>()), ...api }));
vi.mock("../wailsjs/runtime/runtime", () => ({ EventsOn: () => () => {} }));

import { DiagnosticPanel, PrivacyPanel, TelemetryConsentBanner } from "./privacy-settings";
import { installErrorReporting, reportError, reportUpdaterStatus, resetErrorReporting } from "./telemetry";

const settings = {
  crashReports: false,
  usageStats: false,
  decided: false,
  policy: "",
  installId: "0b9f3c1e-2a4d-4c8e-9f00-112233445566",
  canEdit: true,
  available: true,
};

beforeEach(() => {
  vi.clearAllMocks();
  (window as unknown as { go?: unknown }).go = {};
  api.GetTelemetrySettings.mockResolvedValue(settings);
  api.SaveTelemetrySettings.mockImplementation(async (choice) => ({ ...settings, ...choice, decided: true }));
  api.ReportFrontendError.mockResolvedValue(undefined);
  resetErrorReporting();
});
afterEach(() => {
  delete (window as unknown as { go?: unknown }).go;
});

const crashBox = () => screen.getByRole("checkbox", { name: /Envoyer les rapports de plantage/ });
const usageBox = () => screen.getByRole("checkbox", { name: /Statistiques d’utilisation anonymes/ });

describe("Paramètres › Confidentialité", () => {
  it("starts with both switches off and saves each change for the installation", async () => {
    render(<PrivacyPanel />);
    await waitFor(() => expect(crashBox()).toBeEnabled());
    expect(crashBox()).not.toBeChecked();
    expect(usageBox()).not.toBeChecked();
    await userEvent.click(usageBox());
    await waitFor(() => expect(api.SaveTelemetrySettings).toHaveBeenCalledWith({ crashReports: false, usageStats: true }));
    expect(await screen.findByText("Choix enregistré. Merci !")).toBeInTheDocument();
    await userEvent.click(usageBox());
    await waitFor(() => expect(api.SaveTelemetrySettings).toHaveBeenLastCalledWith({ crashReports: false, usageStats: false }));
    expect(await screen.findByText(/la file d’attente a été vidée/)).toBeInTheDocument();
  });

  it("locks the switches under an IT policy and for non-administrators", async () => {
    api.GetTelemetrySettings.mockResolvedValue({ ...settings, policy: "variable RADEXPAIERH_TELEMETRY=0" });
    const { unmount } = render(<PrivacyPanel />);
    expect(await screen.findByText(/Désactivé par votre service informatique/)).toBeInTheDocument();
    expect(crashBox()).toBeDisabled();
    unmount();
    api.GetTelemetrySettings.mockResolvedValue({ ...settings, canEdit: false });
    render(<PrivacyPanel />);
    expect(await screen.findByText("Seul un administrateur peut modifier ce choix.")).toBeInTheDocument();
    expect(usageBox()).toBeDisabled();
  });

  it("rotates the install ID", async () => {
    api.ResetTelemetryID.mockResolvedValue({ ...settings, installId: "11111111-2222-4333-8444-555555555555" });
    render(<PrivacyPanel />);
    await screen.findByText(settings.installId);
    await userEvent.click(screen.getByRole("button", { name: "Réinitialiser l’identifiant" }));
    expect(await screen.findByText("11111111-2222-4333-8444-555555555555")).toBeInTheDocument();
  });
});

describe("one-time question after an update", () => {
  it("asks administrators once; « Non merci » records both off", async () => {
    render(<TelemetryConsentBanner isAdmin />);
    await userEvent.click(await screen.findByRole("button", { name: "Non merci" }));
    expect(api.SaveTelemetrySettings).toHaveBeenCalledWith({ crashReports: false, usageStats: false });
    await waitFor(() => expect(screen.queryByRole("region", { name: "Diagnostics facultatifs" })).toBeNull());
  });

  it("saves the ticked choice", async () => {
    render(<TelemetryConsentBanner isAdmin />);
    await screen.findByRole("region", { name: "Diagnostics facultatifs" });
    await userEvent.click(crashBox());
    await userEvent.click(screen.getByRole("button", { name: "Enregistrer mon choix" }));
    expect(api.SaveTelemetrySettings).toHaveBeenCalledWith({ crashReports: true, usageStats: false });
  });

  it("stays hidden once decided, for other users and under a policy", async () => {
    api.GetTelemetrySettings.mockResolvedValue({ ...settings, decided: true });
    const { unmount } = render(<TelemetryConsentBanner isAdmin />);
    await waitFor(() => expect(api.GetTelemetrySettings).toHaveBeenCalled());
    expect(screen.queryByRole("region", { name: "Diagnostics facultatifs" })).toBeNull();
    unmount();
    render(<TelemetryConsentBanner isAdmin={false} />);
    expect(screen.queryByRole("region", { name: "Diagnostics facultatifs" })).toBeNull();
  });
});

describe("Paramètres › Diagnostic", () => {
  const crash = {
    id: "1796893200000000000-abcdef12",
    report: {
      kind: "pg_start", occurredAt: "2026-12-10T09:00:00Z", component: "pgserver", errorType: "*exec.ExitError",
      message: "PG_INITDB_FAILED", stack: "", app: { version: "1.4.2" },
    },
    detail: "pgserver: initdb: exit status 1",
  };

  it("shows exactly what will be sent before sending to support", async () => {
    const payload = JSON.stringify({ schema: 1, kind: "pg_start", manual: true }, null, 2);
    api.ListCrashReports.mockResolvedValue([crash]);
    api.PreviewCrashReport.mockResolvedValue(payload);
    api.SendCrashReport.mockResolvedValue(payload);
    render(<DiagnosticPanel isAdmin />);
    expect(await screen.findByText("Démarrage de la base")).toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: "Envoyer au support…" }));
    const dialog = await screen.findByRole("alertdialog", { name: "Confirmer l’envoi au support" });
    expect(dialog.querySelector("pre")!.textContent).toBe(payload);
    expect(dialog.textContent).toContain("Aucun texte libre n’est transmis");
    expect(dialog.textContent).toContain("« [texte retiré] »");
    expect(screen.getByText(/Détail conservé sur ce poste \(jamais transmis\)/)).toBeInTheDocument();
    expect(api.SendCrashReport).not.toHaveBeenCalled();
    await userEvent.click(screen.getByRole("button", { name: "Envoyer" }));
    await waitFor(() => expect(api.SendCrashReport).toHaveBeenCalledWith(crash.id));
    expect(await screen.findByText("Rapport envoyé au support. Merci !")).toBeInTheDocument();
  });

  it("is reserved to administrators", async () => {
    render(<DiagnosticPanel isAdmin={false} />);
    expect(screen.getByText("Réservé aux administrateurs.")).toBeInTheDocument();
    expect(api.ListCrashReports).not.toHaveBeenCalled();
  });
});

describe("interface error reporting", () => {
  it("reports each distinct error once and ignores user-facing string rejections", async () => {
    const off = installErrorReporting();
    const error = new TypeError("Cannot read properties of undefined");
    reportError("js_error", error);
    reportError("js_error", error);
    window.dispatchEvent(Object.assign(new Event("unhandledrejection"), { reason: "mot de passe incorrect" }));
    off();
    expect(api.ReportFrontendError).toHaveBeenCalledTimes(1);
    expect(api.ReportFrontendError.mock.calls[0][0]).toMatchObject({ kind: "js_error", errorType: "TypeError" });
  });

  it("reports updater failures and rollbacks by code only", () => {
    reportUpdaterStatus({ state: "error", error: "signature invalide pour karim.benali", errorCode: "UPDATE_SIGNATURE_INVALID" });
    reportUpdaterStatus({ rolledBackFrom: "1.5.0", rollbackCode: "UPDATE_ROLLBACK_START_FAILED" });
    expect(api.ReportFrontendError.mock.calls[0][0]).toMatchObject({ kind: "updater", component: "updater", message: "UPDATE_SIGNATURE_INVALID" });
    expect(api.ReportFrontendError.mock.calls[1][0]).toMatchObject({ message: "UPDATE_ROLLBACK · UPDATE_ROLLBACK_START_FAILED" });
    expect(JSON.stringify(api.ReportFrontendError.mock.calls)).not.toMatch(/karim|signature invalide|1\.5\.0/);
  });

  it("never passes user-typed text on: only type, frames and allowlisted messages", () => {
    const canaries = ["karim.benali", "karim.benali@atlas.ma", "BE152487", "1234567890", "011780000012345678901234", "12 345,67 MAD", "le salarié a refusé la prime"];
    const free = canaries.join(" ");
    // A message spanning lines, one shaped like a frame, must not become a frame.
    const error = new Error(`Échec pour ${free}\n    at karim.benali (x.js:1:1)`);
    error.stack = `Error: ${error.message}\n    at saveEmployee (wails://wails/assets/index-abc.js?user=karim.benali:12:34)\n    at save (wails://wails/assets/index-abc.js:56:7)`;
    reportError("js_error", error, "window");
    reportError("react_render", new TypeError(`Cannot read properties of undefined (reading '${canaries[0]}')`), "react", "\n    at EmployeeForm (http://wails.localhost/assets/index.js?q=karim:1:2)");
    reportError("js_error", `rejet ${free}`, "promise");
    const named = new Error("x");
    named.name = "karim.benali";
    reportError("js_error", named, "window");
    const sent = JSON.stringify(api.ReportFrontendError.mock.calls);
    expect(api.ReportFrontendError).toHaveBeenCalledTimes(4);
    expect(sent).not.toMatch(/karim|benali|atlas|BE152487|1234567|0117800|345,67|salarié|prime|Échec|\?q=|\?user=/);
    const [first, second, third] = api.ReportFrontendError.mock.calls.map((call) => call[0]);
    expect(first).toMatchObject({ errorType: "Error", message: "[texte retiré]" });
    expect(first.stack).toBe("    at saveEmployee (index-abc.js:12:34)\n    at save (index-abc.js:56:7)");
    expect(second).toMatchObject({ errorType: "TypeError", message: "Cannot read properties of undefined" });
    expect(second.stack.endsWith("    at EmployeeForm (index.js:1:2)")).toBe(true);
    expect(third).toMatchObject({ errorType: "string", message: "[texte retiré]" });
  });
});
