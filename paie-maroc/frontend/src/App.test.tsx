import { fireEvent, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it } from "vitest";
import App from "./App";
import { nextEmployeeID, validateEmployee } from "./employee-validation";
import { OPEN_HOURLY_GATE, refreshHourlyGate, setDemoHourlyGate } from "./hourly-gate";

const validEmployee = {
  id: "EMP-0001",
  firstName: "Nadia",
  lastName: "Idrissi",
  cin: "AB123456",
  cnss: "123456784",
  rib: "011780000012345678901296",
  daysWorked: 26,
  dependants: 1,
  grossCentimes: 800_000,
  exemptCentimes: 0,
  advanceCentimes: 0,
};

describe("employee validation", () => {
  it("accepts a complete Moroccan payroll record", () => {
    expect(validateEmployee(validEmployee)).toEqual([]);
  });

  it("accepts an empty CNSS number for an employee awaiting registration", () => {
    // Empty CNSS saves with a non-blocking advisory, no error-severity issue.
    expect(validateEmployee({ ...validEmployee, cnss: "" }).filter((i) => i.severity === "error")).toEqual([]);
  });

  it("returns actionable errors before persistence", () => {
    const issues = validateEmployee({
      ...validEmployee,
      cnss: "12",
      rib: "123",
      daysWorked: 31,
    });
    expect(issues.map((issue) => issue.field)).toEqual([
      "cnss",
      "rib",
      "daysWorked",
    ]);
  });

  it("accepts any 9-digit CNSS number (no check digit) and an empty RIB", () => {
    // Empty CNSS/RIB now carry a non-blocking advisory; only error-severity blocks.
    const blocking = (e: Parameters<typeof validateEmployee>[0]) =>
      validateEmployee(e).filter((i) => i.severity === "error");
    for (const cnss of ["123456789", "123 456 784", "999999999", ""]) {
      expect(blocking({ ...validEmployee, cnss })).toEqual([]);
    }
    expect(blocking({ ...validEmployee, cnss: "12345678" })[0]?.field).toBe("cnss");
    expect(blocking({ ...validEmployee, rib: "" })).toEqual([]);
    expect(blocking({ ...validEmployee, rib: "1234" })[0]?.field).toBe("rib");
  });

  it("chooses the first available stable matricule", () => {
    expect(
      nextEmployeeID([
        { ...validEmployee, id: "EMP-0001" },
        { ...validEmployee, id: "EMP-0003" },
      ]),
    ).toBe("EMP-0002");
  });
});

describe("employee dialog", () => {
  it("shows validation feedback inside the open dialog", async () => {
    const user = userEvent.setup();
    render(<App />);
    await user.click(await screen.findByRole("button", { name: /Collaborateurs/ }, { timeout: 2000 }));

    await user.click(
      await screen.findByRole("button", { name: "Nouveau collaborateur" }, { timeout: 2000 }),
    );
    await user.click(screen.getByRole("button", { name: "Enregistrer" }));

    expect(screen.getByRole("alert")).toHaveTextContent("champs signalés");
    expect(screen.getByText("Le prénom est obligatoire.")).toBeVisible();
    expect(screen.getByLabelText(/Prénom/)).toHaveAttribute(
      "aria-invalid",
      "true",
    );
    expect(screen.getByRole("dialog", { hidden: true })).toBeInTheDocument();
  });

  it("gives a new fiche the « Aucun » rest day, Sunday while an older poste blocks it", async () => {
    const restDay = () =>
      screen.getAllByLabelText(/Jour de repos \(Navette\)/).find((el) => el.tagName === "SELECT") as HTMLSelectElement;
    const user = userEvent.setup();
    try {
      render(<App />);
      await user.click(await screen.findByRole("button", { name: /Collaborateurs/ }, { timeout: 2000 }));
      await user.click(await screen.findByRole("button", { name: "Nouveau collaborateur" }, { timeout: 2000 }));
      expect(restDay().value).toBe("AUC");
      await user.click(screen.getAllByRole("button", { name: /^Annuler$/ })[0]);
      setDemoHourlyGate({ blocked: false, postes: [], dailyBlocked: true, dailyPostes: ["Agadir"] });
      await refreshHourlyGate();
      await user.click(await screen.findByRole("button", { name: "Nouveau collaborateur" }, { timeout: 2000 }));
      expect(restDay().value).toBe("DIM");
      const none = Array.from(restDay().options).find((option) => option.value === "AUC")!;
      expect(none.disabled).toBe(true);
    } finally {
      setDemoHourlyGate(OPEN_HOURLY_GATE);
      await refreshHourlyGate();
    }
  }, 20_000);

  it("keeps a newly saved employee visible in the browser preview", async () => {
    const user = userEvent.setup();
    render(<App />);
    await user.click(await screen.findByRole("button", { name: /Collaborateurs/ }, { timeout: 2000 }));

    await user.click(
      await screen.findByRole("button", { name: "Nouveau collaborateur" }, { timeout: 2000 }),
    );
    await user.type(screen.getByLabelText(/Prénom/), validEmployee.firstName);
    await user.type(screen.getByLabelText(/^Nom/), validEmployee.lastName);
    await user.type(screen.getByLabelText(/^CIN/), validEmployee.cin);
    await user.type(screen.getByLabelText(/^N° CNSS/), validEmployee.cnss);
    await user.type(screen.getByLabelText(/^RIB marocain/), validEmployee.rib);
    await user.click(screen.getByRole("button", { name: "Enregistrer" }));

    expect(await screen.findByText("Nadia Idrissi")).toBeVisible();
    expect(screen.queryByRole("button", { name: "Enregistrer" })).toBeNull();
  }, 20_000);

  it("saves despite a non-blocking warning (odd phone) instead of blocking", async () => {
    const user = userEvent.setup();
    render(<App />);
    await user.click(await screen.findByRole("button", { name: /Collaborateurs/ }, { timeout: 2000 }));
    await user.click(
      await screen.findByRole("button", { name: "Nouveau collaborateur" }, { timeout: 2000 }),
    );
    await user.type(screen.getByLabelText(/Prénom/), validEmployee.firstName);
    await user.type(screen.getByLabelText(/^Nom/), validEmployee.lastName);
    await user.type(screen.getByLabelText(/^CIN/), validEmployee.cin);
    await user.type(screen.getByLabelText(/^N° CNSS/), validEmployee.cnss);
    // An ill-formed phone number is a warning, never a block.
    await user.type(screen.getByLabelText(/Téléphone/), "0412345678");
    await user.click(screen.getByRole("button", { name: "Enregistrer" }));

    // The record is saved (the dialog closes), with the warning surfaced.
    expect(await screen.findByText("Nadia Idrissi")).toBeVisible();
    expect(screen.queryByRole("button", { name: "Enregistrer" })).toBeNull();
  }, 20_000);
});

describe("CNSS visual workflow", () => {
  it("shows the preflight, guided stages and warnings before export", async () => {
    const user = userEvent.setup();
    render(<App />);

    const cnssNavigation = await screen.findByRole(
      "button",
      { name: /Déclaration CNSS/ },
      { timeout: 2000 },
    );
    await user.click(cnssNavigation);

    expect(screen.getByTestId("cnss-workbench")).toBeVisible();
    expect(screen.getByText("Contrôler avant de remettre")).toBeVisible();
    expect(
      screen.getByRole("list", { name: "Étapes de génération BDS" }),
    ).toBeVisible();
    expect(screen.getByText("Période encore modifiable")).toBeVisible();
    expect(
      screen.getByRole("button", { name: /Choisir et générer/ }),
    ).toBeEnabled();
  });
});

describe("attendance journal", () => {
  it("guides the user from raw punches to calendar and work rules", async () => {
    const user = userEvent.setup();
    render(<App />);

    await user.click(
      await screen.findByRole(
        "button",
        { name: /Journal de pointage/ },
        { timeout: 2000 },
      ),
    );

    expect(screen.getByRole("heading", { name: "Journal de pointage" })).toBeVisible();
    expect(screen.getAllByText("Lina Benjelloun")[0]).toBeVisible();
    expect(screen.getByText(/événement\(s\) attendent un salarié/)).toBeVisible();

    await user.click(screen.getByRole("button", { name: "Calendrier & coefficients" }));
    expect(screen.getByRole("heading", { name: /Calendrier/ })).toBeVisible();
    expect(screen.getByRole("heading", { name: "Ajouter un jour spécial" })).toBeVisible();

    await user.click(screen.getByRole("button", { name: "Règles de travail" }));
    expect(screen.getByRole("heading", { name: "Temps de travail et majorations" })).toBeVisible();
    expect(screen.getByText("Garde-fou de calcul")).toBeVisible();
  });
});

describe("pointer connectivity", () => {
  it("separates local polling, ADMS firewall consent and userspace WireGuard", async () => {
    const user = userEvent.setup();
    render(<App />);

    await user.click(
      await screen.findByRole(
        "button",
        { name: /Pointeuses ZKTeco/ },
        { timeout: 2000 },
      ),
    );

    expect(screen.getByTestId("pointer-connectivity")).toBeVisible();
    expect(screen.getByText(/Aucun port entrant à ouvrir/)).toBeVisible();
    expect(screen.getByText(/Aucune route système ni interface noyau/)).toBeVisible();

    await user.click(screen.getByRole("button", { name: /Configurer/ }));
    await user.click(
      screen.getByRole("checkbox", {
        name: /Recevoir les journaux des pointeuses/,
      }),
    );
    expect(screen.getByText("Autorisation du pare-feu")).toBeVisible();
    expect(
      screen.getByRole("checkbox", {
        name: /J’autorise cette écoute entrante/,
      }),
    ).toBeRequired();

    await user.click(
      screen.getByRole("checkbox", {
        name: /Activer le tunnel privé des pointeuses/,
      }),
    );
    expect(screen.getByLabelText(/Passerelle WireGuard/)).toBeVisible();
    expect(screen.getByText(/Les routes par défaut sont refusées/)).toBeVisible();

    fireEvent.change(
      screen.getByLabelText("Configuration WireGuard à importer"),
      { target: { value: `[Interface]
PrivateKey = interface-private
Address = 10.255.255.36/32

[Peer]
PublicKey = gateway-public
Endpoint = wg.wantastic.app:51820
AllowedIPs = 10.255.255.32/27
PersistentKeepalive = 25` } },
    );
    await user.click(screen.getByRole("button", { name: "Analyser et remplir" }));
    expect(screen.getByLabelText(/\[Interface\] PrivateKey/)).toHaveValue("interface-private");
    expect(screen.getByLabelText(/\[Peer\] PublicKey/)).toHaveValue("gateway-public");
  });
});

describe("Moroccan payroll & interactive manual pointing", () => {
  it("opens the Moroccan Art. 370 payslip and Livre de paie", async () => {
    const user = userEvent.setup();
    render(<App />);
    await user.click(await screen.findByRole("button", { name: /Préparer la paie/ }, { timeout: 2000 }));

    const bulletinButtons = await screen.findAllByRole("button", { name: "Bulletin" }, { timeout: 2000 });
    await user.click(bulletinButtons[0]);
    expect(screen.getByRole("dialog", { name: /Bulletin de paie/ })).toBeVisible();
    expect(screen.getByText(/conservez ce bulletin de paie sans limitation de durée/)).toBeVisible();
    await user.click(screen.getByRole("button", { name: "Fermer" }));

    await user.click(screen.getByRole("button", { name: /Exports bancaires/ }));
    expect(screen.getByRole("button", { name: /Bordereau CNSS/ })).toBeVisible();
    await user.click(screen.getByRole("button", { name: /Livre de paie \(Art/ }));
    expect(screen.getByRole("heading", { name: /Livre de paie/ })).toBeVisible();
  });

  it("supports interactive manual pointing grid and Moroccan leaves", async () => {
    const user = userEvent.setup();
    render(<App />);

    await user.click(await screen.findByRole("button", { name: /Journal de pointage/ }, { timeout: 2000 }));
    expect(screen.getByText("POINTAGE MANUEL INTERACTIF")).toBeVisible();

    await user.click(screen.getByRole("button", { name: "Grille interactive" }));
    expect(screen.getByText(/Cliquez sur une cellule pour pointer/)).toBeVisible();

    await user.click(screen.getByRole("button", { name: "Congés & absences" }));
    expect(screen.getByRole("heading", { name: "Congés & Absences" })).toBeVisible();
    expect(screen.getByText("DROIT ANNUEL")).toBeVisible();

    await user.click(screen.getByRole("button", { name: "État Navette" }));
    expect(screen.getByRole("heading", { name: /État Navette Pointage/ })).toBeVisible();

    await user.click(screen.getByRole("button", { name: /Exports bancaires/ }));
    expect(screen.getByRole("button", { name: /Sage 100 Compta i7/ })).toBeVisible();

    await user.click(screen.getByRole("button", { name: /Multi-Sites & Synchro/ }));
    expect(screen.getByRole("heading", { name: /Sites & Synchro Live/ })).toBeVisible();

    await user.click(screen.getByRole("button", { name: /Accès & utilisateurs/ }));
    expect(screen.getAllByRole("button", { name: "Pause" })[0]).toBeVisible();
    expect(screen.getAllByRole("button", { name: /Modules/ })[0]).toBeVisible();
  });
});
