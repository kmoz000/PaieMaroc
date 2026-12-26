import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";

const api = vi.hoisted(() => {
  (window as unknown as { go: unknown }).go = {};
  return {
    GetCompanySettings: vi.fn(),
    SaveCompanySettingsEdit: vi.fn(),
    GetLetterhead: vi.fn(),
    SaveLetterheadEdit: vi.fn(),
    DefaultSageConfig: vi.fn(),
    SaveSageConfigKit: vi.fn(),
    NormalizeLogo: vi.fn(),
    NormalizeDocumentAsset: vi.fn(),
    HourlyPayStatus: vi.fn(async () => ({ blocked: false, postes: [] })),
  };
});
vi.mock("../wailsjs/go/main/App", async (importOriginal) => ({
  ...(await importOriginal<Record<string, unknown>>()),
  ...api,
}));

const { default: CompanySettingsPage, companySettingsDirty, blankCompany } = await import("./company-settings");
const { hasUnsaved, setUnsaved } = await import("./unsaved-changes");
const { refreshHourlyGate } = await import("./hourly-gate");
const { t } = await import("./i18n");

const account = (value: string) => ({ account: value, tiers: "" });
const defaults = {
  journalCode: "OD", accountLength: 8, decimalComma: true, includeHeader: false, utf8: false, netPerEmployee: false,
  sectionByCostCenter: false,
  gross: account("61710000"), employerSocial: account("61740000"), netPay: account("44320000"), advances: account("34310000"),
  cnss: account("44410000"), amo: account("44410000"), cimr: account("44430000"), mutuelle: account("44480000"),
  incomeTax: account("44525000"), otherDeductions: account("44870000"), suspense: account("47100000"),
};
const company = (sage = defaults) => ({ ...blankCompany, name: "Atlas Conseil", sage });

// The database of the test: what SaveCompanySettings wrote is what the next load reads.
let stored = company({ ...defaults, gross: account("61719999") });

const grossInput = () => screen.findByLabelText("Compte général · Rémunérations brutes");
const saveButton = () => screen.getByRole("button", { name: "Enregistrer" });

beforeEach(() => {
  stored = company({ ...defaults, gross: account("61719999") });
  setUnsaved("company-settings", null);
  api.GetCompanySettings.mockReset().mockImplementation(async () => structuredClone(stored));
  api.SaveCompanySettingsEdit.mockReset().mockImplementation(async (_base, value) => {
    stored = structuredClone(value);
    return structuredClone(value);
  });
  api.GetLetterhead.mockReset().mockResolvedValue({});
  api.SaveLetterheadEdit.mockReset().mockImplementation(async (_base, value) => value);
  api.DefaultSageConfig.mockReset().mockResolvedValue(defaults);
});

describe("companySettingsDirty", () => {
  it("compares with the saved value, never with the defaults", () => {
    const saved = company({ ...defaults, gross: account("61719999") });
    expect(companySettingsDirty(company(), saved)).toBe(true);
    expect(companySettingsDirty(company(), company())).toBe(false);
  });
});

describe("Sage accounts in Paramètres société", () => {
  it("saves an account set back to its default value, and a reload shows it", async () => {
    const notify = vi.fn();
    const { unmount } = render(<CompanySettingsPage isAdmin notify={notify} />);
    const input = await grossInput();
    expect(input).toHaveValue("61719999");
    expect(saveButton()).toBeDisabled();
    expect(screen.getByTestId("settings-save-state")).toHaveTextContent("Enregistré");

    fireEvent.change(input, { target: { value: "61710000" } }); // the CGNC default
    expect(saveButton()).toBeEnabled();
    expect(screen.getByTestId("settings-save-state")).toHaveTextContent("Modifications non enregistrées");
    expect(hasUnsaved()).toBe(true);
    await act(async () => {
      fireEvent.click(saveButton());
    });
    await waitFor(() => expect(api.SaveCompanySettingsEdit).toHaveBeenCalledTimes(1));
    expect(api.SaveCompanySettingsEdit.mock.calls[0][1].sage.gross.account).toBe("61710000");
    // The settings as loaded go as the base: only what the form changed is written.
    expect(api.SaveCompanySettingsEdit.mock.calls[0][0].sage.gross.account).toBe("61719999");
    await waitFor(() => expect(saveButton()).toBeDisabled());
    expect(hasUnsaved()).toBe(false);

    unmount();
    render(<CompanySettingsPage isAdmin notify={notify} />);
    expect(await grossInput()).toHaveValue("61710000");
  });

  it("« Rétablir les comptes CGNC » marks the form unsaved; Enregistrer persists the defaults", async () => {
    // Saved with the old default: AMO on 4445; the CGNC defaults now put it on 4441 (CNSS).
    stored = company({ ...defaults, gross: account("61719999"), amo: account("44450000") });
    render(<CompanySettingsPage isAdmin notify={vi.fn()} />);
    await grossInput();
    await act(async () => {
      fireEvent.click(screen.getByRole("button", { name: "Rétablir les comptes CGNC par défaut" }));
    });
    expect(await grossInput()).toHaveValue("61710000");
    expect(screen.getByTestId("settings-save-state")).toHaveTextContent("Modifications non enregistrées");
    await act(async () => {
      fireEvent.click(saveButton());
    });
    await waitFor(() => expect(stored.sage.gross.account).toBe("61710000"));
    expect(stored.sage.amo.account).toBe("44410000");
    expect(stored.sage.suspense.account).toBe("47100000");
  });

  it("says why it does not save when a field is invalid (never silent)", async () => {
    // An older 6-character chart: every account fits, then one 8-digit default is typed.
    const six = Object.fromEntries(Object.entries(defaults).map(([key, value]) => [key, typeof value === "object" ? account(value.account.slice(0, 6)) : value]));
    stored = company({ ...defaults, ...six, accountLength: 6, gross: account("617199") } as typeof defaults);
    const notify = vi.fn();
    render(<CompanySettingsPage isAdmin notify={notify} />);
    fireEvent.change(await grossInput(), { target: { value: "61710000" } }); // longer than 6
    expect(saveButton()).toBeEnabled();
    await act(async () => {
      fireEvent.click(saveButton());
    });
    expect(api.SaveCompanySettingsEdit).not.toHaveBeenCalled();
    expect(notify).toHaveBeenCalledWith(expect.stringMatching(/Corrigez 1 champ/));
    expect(screen.getByTestId("settings-save-state")).toHaveTextContent("Corrigez 1 champ");
  });
});

describe("leaving with unsaved changes", () => {
  it("asks before switching settings tab, and stays when the user says so", async () => {
    const { confirmLeave } = await import("./unsaved-changes");
    const { DialogHost } = await import("./ui-dialogs");
    render(
      <>
        <DialogHost />
        <CompanySettingsPage isAdmin notify={vi.fn()} />
      </>,
    );
    fireEvent.change(await grossInput(), { target: { value: "61710000" } });
    let answer: boolean | undefined;
    void confirmLeave().then((ok) => (answer = ok));
    const dialog = await screen.findByRole("alertdialog");
    expect(dialog).toHaveTextContent("Modifications non enregistrées");
    fireEvent.click(screen.getByRole("button", { name: "Rester" }));
    await waitFor(() => expect(answer).toBe(false));
    expect(await grossInput()).toHaveValue("61710000");
    expect(hasUnsaved()).toBe(true);
  });
});

describe("prime d'ancienneté default in Paramètres", () => {
  const toggle = () => screen.getByRole("checkbox", { name: new RegExp(t("cs.seniorityDefault").replace(/[()]/g, "\\$&")) }) as HTMLInputElement;

  it("is on by default; turning it off warns and saves seniorityBonusOff", async () => {
    render(<CompanySettingsPage isAdmin notify={vi.fn()} />);
    await grossInput();
    expect(toggle().checked).toBe(true);
    expect(screen.queryByTestId("seniority-default-off")).toBeNull();
    fireEvent.click(toggle());
    expect(screen.getByTestId("seniority-default-off").textContent).toBe(t("cs.seniorityDefaultOff"));
    await act(async () => {
      fireEvent.click(saveButton());
    });
    await waitFor(() => expect(api.SaveCompanySettingsEdit).toHaveBeenCalledTimes(1));
    expect(api.SaveCompanySettingsEdit.mock.calls[0][1].seniorityBonusOff).toBe(true);
    expect(api.SaveCompanySettingsEdit.mock.calls[0][0].seniorityBonusOff).toBeUndefined();
  });

  it("cannot be turned off while a poste of the group is older; turning it back on stays possible", async () => {
    api.HourlyPayStatus.mockResolvedValue({ blocked: false, postes: [], dailyBlocked: true, dailyPostes: ["Agadir"] } as never);
    await refreshHourlyGate();
    const view = render(<CompanySettingsPage isAdmin notify={vi.fn()} />);
    await grossInput();
    expect(toggle().disabled).toBe(true);
    expect(screen.getByTestId("seniority-default-blocked").textContent).toBe(t("cs.seniorityDefaultBlocked", { postes: "Agadir" }));
    view.unmount();
    stored = { ...stored, seniorityBonusOff: true } as typeof stored;
    render(<CompanySettingsPage isAdmin notify={vi.fn()} />);
    await grossInput();
    expect(toggle().checked).toBe(false);
    expect(toggle().disabled).toBe(false);
    api.HourlyPayStatus.mockResolvedValue({ blocked: false, postes: [] });
    await refreshHourlyGate();
  });
});
