import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";

const calls: string[] = [];
const mocks = vi.hoisted(() => ({
  CreateInitialAdmin: vi.fn(),
  GetCompanySettings: vi.fn(),
  SaveCompanySettings: vi.fn(),
  ListSites: vi.fn(),
  SaveSite: vi.fn(),
  LoadDemoData: vi.fn(),
  ChooseBackupToRestore: vi.fn(),
  RestoreDatabase: vi.fn(),
  GetAuthState: vi.fn(),
  RelayDeviceInfo: vi.fn(),
  RelayDeviceRequest: vi.fn(),
  RelayKeyBackupRestore: vi.fn(),
  SaveTelemetrySettings: vi.fn(),
  GetUpdateStatus: vi.fn(),
}));

vi.mock("../wailsjs/go/main/App", async (importOriginal) => ({
  ...(await importOriginal<Record<string, unknown>>()),
  ...mocks,
}));

const { FirstRunWizard, DEMO_EMPLOYEES, passwordStrength, validateAdmin } = await import("./first-run-wizard");

const adminState = { setupRequired: false, authenticated: true, user: { id: 1, role: "admin" } };
const mainSite = { id: "SITE-01", name: "Siège principal", address: "", cnssAffiliate: "", rib: "", isLocal: true, enabled: true, color: "" };

beforeEach(() => {
  calls.length = 0;
  for (const [name, fn] of Object.entries(mocks)) {
    fn.mockReset();
    fn.mockImplementation(async () => {
      calls.push(name);
      if (name === "CreateInitialAdmin") return adminState;
      if (name === "GetCompanySettings") return { name: "", sage: { journalCode: "PAIE" }, bankName: "BMCE" };
      if (name === "ListSites") return [mainSite];
      if (name === "GetUpdateStatus") return { currentVersion: "1.0.0" };
      if (name === "RelayDeviceInfo") return { deviceId: "7K2M-Q9XA-4D1T", os: "Windows", label: "PC-COMPTA", fingerprint: "311 590 772" };
      return {};
    });
  }
});

const next = () => userEvent.click(screen.getByRole("button", { name: "Suivant" }));
const current = () => screen.getByRole("listitem", { current: "step" });

async function fillToSummary() {
  await next(); // Bienvenue → Société (Nouvelle entreprise par défaut)
  await userEvent.type(screen.getByLabelText("Raison sociale"), "Atlas Conseil SARL");
  await userEvent.type(screen.getByLabelText(/^ICE/), "001234567000062");
  await next();
  expect(current()).toHaveTextContent("Premier site");
  await userEvent.clear(screen.getByLabelText("Nom du site"));
  await userEvent.type(screen.getByLabelText("Nom du site"), "Casablanca");
  await userEvent.click(screen.getByRole("radio", { name: "Bleu" }));
  await next();
  await userEvent.type(screen.getByLabelText("Nom complet"), "Karim Benali");
  await userEvent.type(screen.getByLabelText("Identifiant"), "Admin.Paie");
  await userEvent.type(screen.getByLabelText("Mot de passe"), "Secret-Paie-2026");
  await userEvent.type(screen.getByLabelText("Confirmer le mot de passe"), "Secret-Paie-2026");
  await next();
  expect(current()).toHaveTextContent("Récapitulatif");
}

const userCalls = () => calls.filter((name) => name !== "GetUpdateStatus");

describe("FirstRunWizard", () => {
  it("walks the steps with Précédent/Suivant and saves nothing before the last step", async () => {
    render(<FirstRunWizard onSuccess={vi.fn()} />);
    expect(current()).toHaveTextContent("Bienvenue");
    expect(screen.getByRole("radio", { name: /Nouvelle entreprise/ })).toBeChecked();
    await fillToSummary();
    await userEvent.click(screen.getByRole("button", { name: "Précédent" }));
    expect(current()).toHaveTextContent("Compte administrateur");
    expect(screen.getByLabelText("Nom complet")).toHaveValue("Karim Benali");
    expect(userCalls()).toEqual([]);
  });

  it("blocks Suivant while the current step is invalid", async () => {
    render(<FirstRunWizard onSuccess={vi.fn()} />);
    await next();
    await next();
    expect(current()).toHaveTextContent("Société");
    expect(screen.getByText("Indiquez la raison sociale.")).toBeInTheDocument();
    await userEvent.type(screen.getByLabelText("Raison sociale"), "Atlas");
    await userEvent.type(screen.getByLabelText(/^ICE/), "12AB");
    await next();
    expect(current()).toHaveTextContent("Société");
    expect(screen.getByLabelText(/^ICE/)).toHaveAttribute("aria-invalid", "true");
    await userEvent.clear(screen.getByLabelText(/^ICE/));
    await next();
    await next();
    expect(current()).toHaveTextContent("Compte administrateur");
    await userEvent.type(screen.getByLabelText("Nom complet"), "Karim");
    await userEvent.type(screen.getByLabelText("Identifiant"), "admin");
    await userEvent.type(screen.getByLabelText("Mot de passe"), "court");
    await next();
    expect(current()).toHaveTextContent("Compte administrateur");
    expect(screen.getByText(/au moins 12 caractères/)).toBeInTheDocument();
    expect(userCalls()).toEqual([]);
  });

  it("creates the admin, then company, then site, demo off by default", async () => {
    const onSuccess = vi.fn();
    render(<FirstRunWizard onSuccess={onSuccess} />);
    await fillToSummary();
    expect(screen.getByRole("checkbox", { name: /Charger des données de démonstration/ })).not.toBeChecked();
    await userEvent.click(screen.getByRole("button", { name: "Créer mon espace" }));
    await waitFor(() => expect(onSuccess).toHaveBeenCalledWith(adminState));
    expect(userCalls()).toEqual(["CreateInitialAdmin", "GetCompanySettings", "SaveCompanySettings", "ListSites", "SaveSite", "SaveTelemetrySettings"]);
    // Diagnostics are opt-in: both boxes start unticked and « no » is recorded so the question is not asked again.
    expect(mocks.SaveTelemetrySettings).toHaveBeenCalledWith({ crashReports: false, usageStats: false });
    expect(mocks.CreateInitialAdmin).toHaveBeenCalledWith({
      displayName: "Karim Benali", username: "admin.paie", password: "Secret-Paie-2026", role: "admin",
    });
    expect(mocks.SaveCompanySettings.mock.calls[0][0]).toMatchObject({
      name: "Atlas Conseil SARL", ice: "001234567000062", bankName: "BMCE", sage: { journalCode: "PAIE" },
    });
    expect(mocks.SaveSite.mock.calls[0][0]).toMatchObject({ id: "SITE-01", name: "Casablanca", color: "#1E5AA8", isLocal: true });
    expect(mocks.LoadDemoData).not.toHaveBeenCalled();
  });

  it("gives the first site the company's address, CNSS affiliation and RIB", async () => {
    const onSuccess = vi.fn();
    render(<FirstRunWizard onSuccess={onSuccess} />);
    await next();
    await userEvent.type(screen.getByLabelText("Raison sociale"), "Atlas Conseil SARL");
    await userEvent.type(screen.getByLabelText(/^Adresse/), "12 rue Allal Ben Abdellah");
    await userEvent.type(screen.getByLabelText(/^Ville/), "Casablanca");
    await userEvent.type(screen.getByLabelText(/^N° d’affiliation CNSS/), "6389408");
    await userEvent.type(screen.getByLabelText(/^RIB émetteur/), "007780000123456789012396");
    await next();
    expect(current()).toHaveTextContent("Premier site");
    expect(screen.getByText(/reprend les coordonnées de la société/)).toHaveTextContent("12 rue Allal Ben Abdellah, Casablanca · CNSS 6389408 · RIB renseigné");
    await next();
    await userEvent.type(screen.getByLabelText("Nom complet"), "Karim Benali");
    await userEvent.type(screen.getByLabelText("Identifiant"), "admin.paie");
    await userEvent.type(screen.getByLabelText("Mot de passe"), "Secret-Paie-2026");
    await userEvent.type(screen.getByLabelText("Confirmer le mot de passe"), "Secret-Paie-2026");
    await next();
    await userEvent.click(screen.getByRole("button", { name: "Créer mon espace" }));
    await waitFor(() => expect(onSuccess).toHaveBeenCalledWith(adminState));
    expect(mocks.SaveCompanySettings.mock.calls[0][0]).toMatchObject({ rib: "007780000123456789012396", affiliateCnss: "6389408" });
    expect(mocks.SaveSite.mock.calls[0][0]).toMatchObject({
      id: "SITE-01",
      address: "12 rue Allal Ben Abdellah, Casablanca",
      cnssAffiliate: "6389408",
      rib: "007780000123456789012396",
    });
  });

  it("refuses a RIB that is not 24 digits on the company step", async () => {
    render(<FirstRunWizard onSuccess={vi.fn()} />);
    await next();
    await userEvent.type(screen.getByLabelText("Raison sociale"), "Atlas");
    await userEvent.type(screen.getByLabelText(/^RIB émetteur/), "1234");
    await next();
    expect(current()).toHaveTextContent("Société");
    expect(screen.getByLabelText(/^RIB émetteur/)).toHaveAttribute("aria-invalid", "true");
  });

  it("records the opt-in diagnostics ticked on the summary", async () => {
    render(<FirstRunWizard onSuccess={vi.fn()} />);
    await fillToSummary();
    const crash = screen.getByRole("checkbox", { name: /Envoyer les rapports de plantage/ });
    const usage = screen.getByRole("checkbox", { name: /Statistiques d’utilisation anonymes/ });
    expect(crash).not.toBeChecked();
    expect(usage).not.toBeChecked();
    await userEvent.click(crash);
    await userEvent.click(screen.getByRole("button", { name: "Créer mon espace" }));
    await waitFor(() => expect(mocks.SaveTelemetrySettings).toHaveBeenCalledWith({ crashReports: true, usageStats: false }));
  });

  it("loads the demo data last when the box is ticked", async () => {
    render(<FirstRunWizard onSuccess={vi.fn()} />);
    await fillToSummary();
    await userEvent.click(screen.getByRole("checkbox", { name: /Charger des données de démonstration/ }));
    await userEvent.click(screen.getByRole("button", { name: "Créer mon espace" }));
    await waitFor(() => expect(mocks.LoadDemoData).toHaveBeenCalledWith(DEMO_EMPLOYEES));
    expect(userCalls().at(-1)).toBe("LoadDemoData");
  });

  it("does not strand the user when a later step fails, and never creates the admin twice", async () => {
    mocks.SaveSite.mockRejectedValueOnce("le nom du site est déjà utilisé");
    const onSuccess = vi.fn();
    render(<FirstRunWizard onSuccess={onSuccess} />);
    await fillToSummary();
    await userEvent.click(screen.getByRole("button", { name: "Créer mon espace" }));
    expect(await screen.findByText(/Premier site : le nom du site est déjà utilisé/)).toBeInTheDocument();
    expect(onSuccess).not.toHaveBeenCalled();
    await userEvent.click(screen.getByRole("button", { name: "Réessayer" }));
    await waitFor(() => expect(onSuccess).toHaveBeenCalledWith(adminState));
    expect(mocks.CreateInitialAdmin).toHaveBeenCalledTimes(1);
    expect(mocks.SaveCompanySettings).toHaveBeenCalledTimes(1);
    expect(mocks.SaveSite).toHaveBeenCalledTimes(2);
  });

  it("restores a backup after creating the provisional administrator", async () => {
    mocks.ChooseBackupToRestore.mockResolvedValue({ path: "/tmp/b.paiebak", info: { employees: 4, periods: 2, lastMonth: "2026-09" } });
    mocks.GetAuthState.mockResolvedValue({ setupRequired: false, authenticated: false });
    const onSuccess = vi.fn();
    render(<FirstRunWizard onSuccess={onSuccess} />);
    await userEvent.click(screen.getByRole("radio", { name: /Restaurer une sauvegarde/ }));
    await next();
    await userEvent.type(screen.getByLabelText("Nom complet"), "Karim Benali");
    await userEvent.type(screen.getByLabelText("Identifiant"), "admin.paie");
    await userEvent.type(screen.getByLabelText("Mot de passe"), "Secret-Paie-2026");
    await userEvent.type(screen.getByLabelText("Confirmer le mot de passe"), "Secret-Paie-2026");
    await next();
    expect(userCalls()).toEqual([]);
    await userEvent.click(screen.getByRole("button", { name: "Choisir la sauvegarde…" }));
    const confirm = await screen.findByRole("alertdialog", { name: "Confirmer la restauration" });
    expect(confirm).toHaveTextContent("4 salarié(s)");
    await userEvent.click(screen.getByRole("button", { name: "Restaurer" }));
    await waitFor(() => expect(onSuccess).toHaveBeenCalledWith({ setupRequired: false, authenticated: false }));
    expect(mocks.RestoreDatabase).toHaveBeenCalledWith("/tmp/b.paiebak");
    expect(mocks.CreateInitialAdmin).toHaveBeenCalledTimes(1);
  });

  it("restores a group owner from the recovery ID and passphrase after creating the admin", async () => {
    render(<FirstRunWizard onSuccess={vi.fn()} />);
    await userEvent.click(screen.getByRole("radio", { name: /Restaurer le propriétaire d’un groupe/ }));
    await next();
    expect(current()).toHaveTextContent("Récupération");
    expect(screen.getByLabelText("Adresse du relais")).toHaveValue("https://paie-relay.radex.ma");
    await userEvent.type(screen.getByLabelText(/^Identifiant de récupération/), "pas-un-id");
    await userEvent.type(screen.getByLabelText("Phrase de récupération"), "court");
    await next();
    expect(current()).toHaveTextContent("Récupération");
    expect(screen.getByText(/32 caractères hexadécimaux/)).toBeInTheDocument();
    expect(screen.getByText(/12 caractères au moins/)).toBeInTheDocument();
    await userEvent.clear(screen.getByLabelText(/^Identifiant de récupération/));
    await userEvent.type(screen.getByLabelText(/^Identifiant de récupération/), "AB".repeat(16));
    await userEvent.type(screen.getByLabelText("Phrase de récupération"), " de récupération");
    await next();
    await userEvent.type(screen.getByLabelText("Nom complet"), "Karim Benali");
    await userEvent.type(screen.getByLabelText("Identifiant"), "admin.paie");
    await userEvent.type(screen.getByLabelText("Mot de passe"), "Secret-Paie-2026");
    await userEvent.type(screen.getByLabelText("Confirmer le mot de passe"), "Secret-Paie-2026");
    await next();
    expect(current()).toHaveTextContent("Récapitulatif");
    expect(userCalls()).toEqual([]);
    await userEvent.click(screen.getByRole("button", { name: "Créer le compte et restaurer" }));
    await waitFor(() => expect(mocks.RelayKeyBackupRestore).toHaveBeenCalledWith({
      relayUrl: "https://paie-relay.radex.ma", room: "ab".repeat(16), passphrase: "court de récupération",
    }));
    expect(userCalls().indexOf("CreateInitialAdmin")).toBeLessThan(userCalls().indexOf("RelayKeyBackupRestore"));
    expect(await screen.findByText(/Propriétaire du groupe restauré/)).toBeInTheDocument();
  });

  it("join path shows this poste's device ID, no token to type", async () => {
    render(<FirstRunWizard onSuccess={vi.fn()} />);
    await userEvent.click(screen.getByRole("radio", { name: /Rejoindre un groupe existant/ }));
    await next();
    expect(await screen.findByTestId("device-id")).toHaveTextContent("7K2M-Q9XA-4D1T");
    expect(screen.getByTestId("device-fingerprint")).toHaveTextContent("311 590 772");
    expect(screen.queryByLabelText(/Jeton/)).toBeNull();
    expect(userCalls()).toEqual(["RelayDeviceInfo"]); // nothing created
  });
});

describe("password hints", () => {
  it("mirror the server minimum without blocking long passwords", () => {
    expect(passwordStrength("court").label).toBe("Trop court");
    expect(passwordStrength("douzecaracts").score).toBe(2);
    expect(passwordStrength("Une-Phrase-De-Passe-2026").score).toBe(4);
    const base = { displayName: "Karim", username: "admin", confirmation: "" };
    expect(validateAdmin({ ...base, password: "a".repeat(12), confirmation: "a".repeat(12) })).toEqual({});
    expect(validateAdmin({ ...base, password: "é".repeat(65), confirmation: "é".repeat(65) }).password).toMatch(/128 octets/);
  });
});
