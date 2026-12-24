import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it } from "vitest";
import { computeSetupSteps, emptyFacts, plural, setupChecklistOpenKey, siteComplete, siteSetupItems, SetupChecklistPanel } from "./setup-checklist";
import type { SetupChecklist, SetupSiteFacts } from "./setup-checklist";

const site: SetupSiteFacts = {
  id: "SITE-01",
  name: "Siège",
  color: "#02522A",
  isLocal: true,
  hasCnssAffiliate: true,
  hasRib: true,
  hasSyncEndpoint: false,
  hasSyncToken: false,
  employees: 3,
};

function checklist(facts: Partial<SetupChecklist["facts"]> = {}, confirmed: string[] = []): SetupChecklist {
  return { confirmed, dismissed: false, facts: { ...emptyFacts, ...facts } };
}

const done = (list: ReturnType<typeof computeSetupSteps>) => list.filter((step) => step.done).map((step) => step.id);

describe("setup checklist auto-ticks", () => {
  it("starts with nothing done on a fresh installation", () => {
    const steps = computeSetupSteps(checklist({ sites: [{ ...site, hasCnssAffiliate: false, hasRib: false, employees: 0 }] }));
    expect(steps).toHaveLength(12);
    expect(done(steps)).toEqual([]);
    expect(steps.find((s) => s.id === "company")?.detail).toContain("ICE");
  });

  it("ticks steps from real data", () => {
    const steps = computeSetupSteps(
      checklist({
        companyMissing: [],
        hasLogo: true,
        sageMapped: true,
        sites: [site],
        nonAdminUsers: 2,
        employees: 3,
        periods: 1,
        devices: 1,
        relayConfigured: true,
        relayDailyBackup: true,
      }),
      { silentUpdates: true },
    );
    expect(done(steps)).toEqual(["company", "letterhead", "sites", "users", "employees", "devices", "period", "sage", "backup", "sync", "updates"]);
    // Payroll rules are always a human check.
    expect(steps.find((s) => s.id === "payroll")).toMatchObject({ done: false, manual: true });
  });

  it("accepts manual confirmations only on manual steps", () => {
    const steps = computeSetupSteps(checklist({}, ["users", "payroll", "backup", "employees", "company"]));
    expect(done(steps)).toEqual(["users", "payroll", "backup"]);
  });

  it("requires colour, CNSS affiliate, RIB and employees on every site; no per-site sync item", () => {
    expect(siteComplete(site)).toBe(true);
    expect(siteComplete({ ...site, hasRib: false })).toBe(false);
    expect(siteComplete({ ...site, color: "" })).toBe(false);
    // Employees are listed in the site sub-checklist, not required by the « Sites » step.
    expect(siteComplete({ ...site, employees: 0 })).toBe(true);
    expect(siteSetupItems({ ...site, employees: 0 }).find((item) => item.id === "employees")?.done).toBe(false);
    const remote = { ...site, id: "CASA", isLocal: false };
    // The legacy per-site token can no longer be issued: no « Point de synchronisation et jeton » item.
    expect(siteSetupItems({ ...remote, hasSyncEndpoint: true }).map((item) => item.id)).toEqual(["name", "color", "cnss", "rib", "employees"]);
    expect(siteComplete(remote)).toBe(true);
    const steps = computeSetupSteps(checklist({ sites: [site, { ...remote, hasCnssAffiliate: false }] }));
    expect(steps.find((s) => s.id === "sites")).toMatchObject({ done: false, detail: expect.stringContaining("1/2") });
  });
});

describe("setup checklist panel", () => {
  it("shows the progress and lets a manual step be marked as done (browser preview)", async () => {
    const user = userEvent.setup();
    render(<SetupChecklistPanel placement="settings" />);
    const panel = await screen.findByRole("region", { name: "Configuration de l’entreprise" });
    expect(panel).toHaveTextContent("0/12");
    await user.click(within(panel).getByRole("button", { name: "Afficher les étapes" }));
    await user.click(within(panel).getByRole("button", { name: "Marquer comme fait : Utilisateurs & droits" }));
    await waitFor(() => expect(panel).toHaveTextContent("1/12"));
    expect(within(panel).getByRole("button", { name: "Rouvrir l’étape Utilisateurs & droits" })).toBeInTheDocument();
    expect(within(panel).queryByRole("button", { name: /Marquer comme fait : Salariés/ })).toBeNull();
  });

  it("is a dropdown: closed by default to its header row, open/closed remembered", async () => {
    window.localStorage.removeItem(setupChecklistOpenKey("overview"));
    const user = userEvent.setup();
    const first = render(<SetupChecklistPanel placement="overview" />);
    const panel = await screen.findByRole("region", { name: "Configuration de l’entreprise" });
    const toggle = within(panel).getByRole("button", { name: "Afficher les étapes" });
    expect(toggle).toHaveAttribute("aria-expanded", "false");
    expect(panel).toHaveTextContent("0/12");
    expect(within(panel).queryByRole("button", { name: /^Ouvrir l/ })).toBeNull();
    await user.click(toggle);
    expect(toggle).toHaveAttribute("aria-expanded", "true");
    expect(within(panel).getAllByRole("button", { name: /^Ouvrir l/ })).toHaveLength(12);
    expect(window.localStorage.getItem(setupChecklistOpenKey("overview"))).toBe("1");
    first.unmount();
    render(<SetupChecklistPanel placement="overview" />);
    const again = await screen.findByRole("region", { name: "Configuration de l’entreprise" });
    expect(within(again).getByRole("button", { name: "Replier les étapes" })).toHaveAttribute("aria-expanded", "true");
    await user.click(within(again).getByRole("button", { name: "Replier les étapes" }));
    expect(window.localStorage.getItem(setupChecklistOpenKey("overview"))).toBe("0");
    expect(within(again).queryByRole("button", { name: /^Ouvrir l/ })).toBeNull();
  });

  it("can be hidden from the overview", async () => {
    const user = userEvent.setup();
    render(<SetupChecklistPanel placement="overview" />);
    await user.click(await screen.findByRole("button", { name: "Masquer la liste" }));
    expect(screen.queryByRole("region", { name: "Configuration de l’entreprise" })).toBeNull();
  });
});

describe("settings deep links", () => {
  it("opens the requested tab each time, even the same one twice", async () => {
    const { GuideProvider, useGuide } = await import("./guide-context");
    const { default: SettingsHub } = await import("../settings-hub");
    const { useState } = await import("react");
    function Harness() {
      const [page, setPage] = useState("settings");
      return (
        <GuideProvider page={page} username="karim" navigate={setPage}>
          <Links />
          {page === "settings" && <SettingsHub isAdmin={false} notify={() => {}} />}
        </GuideProvider>
      );
    }
    function Links() {
      const guide = useGuide();
      return (
        <>
          <button onClick={() => guide.open("settings", "help")}>vers aide</button>
          <button onClick={() => guide.open("settings", "sync")}>vers synchro</button>
        </>
      );
    }
    const user = userEvent.setup();
    render(<Harness />);
    const selected = () => screen.getByRole("tab", { selected: true }).textContent;
    expect(selected()).toBe("Société & comptabilité");
    await user.click(screen.getByRole("button", { name: "vers aide" }));
    expect(selected()).toBe("Aide");
    await user.click(screen.getByRole("tab", { name: "Synchronisation" }));
    expect(selected()).toBe("Synchronisation");
    await user.click(screen.getByRole("button", { name: "vers aide" }));
    expect(selected()).toBe("Aide");
  });
});

describe("plural", () => {
  it("never doubles a final s and pluralises every word", () => {
    expect(plural(3, "mois")).toBe("3 mois");
    expect(plural(1, "salarié")).toBe("1 salarié");
    expect(plural(4, "salarié")).toBe("4 salariés");
    expect(plural(2, "compte gestionnaire")).toBe("2 comptes gestionnaires");
  });
});
