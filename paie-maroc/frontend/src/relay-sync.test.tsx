import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

const relayJoin = vi.hoisted(() => vi.fn());
const relayJoinPreview = vi.hoisted(() => vi.fn(async () => ({ needsChoice: false, hasData: false, sites: [] })));
const issueToken = vi.hoisted(() => vi.fn());
const keyBackupUpload = vi.hoisted(() => vi.fn());
const keyBackupDelete = vi.hoisted(() => vi.fn());
const keyBackupRestore = vi.hoisted(() => vi.fn());
const panel = vi.hoisted(() => ({ RelayStatus: vi.fn(), RelayMembers: vi.fn(), ListSites: vi.fn(), RelayRegrantMember: vi.fn() }));
vi.mock("../wailsjs/go/main/App", async (importOriginal) => ({
  ...(await importOriginal<Record<string, unknown>>()),
  RelayJoin: relayJoin,
  RelayJoinPreview: relayJoinPreview,
  RelayIssueJoinToken: issueToken,
  RelayKeyBackupUpload: keyBackupUpload,
  RelayKeyBackupDelete: keyBackupDelete,
  RelayKeyBackupRestore: keyBackupRestore,
  ...panel,
}));

const {
  canManageBackups, contactURL, describeRelayState, formatBytes, parseSites, RelayAdmissionSection, RelayBackupSectionView,
  RelayInviteSection, RelayKeyBackupSection, RelayMembersSection, RelayResetSection, RelaySetupSection, sitesLabel,
  passphraseStrength, relayErrorText, RelaySyncPanel, RelayKeyAlerts, RelayRotationSection, RelayTestModeSection, minutesLeft,
} = await import("./relay-sync");
import type { RelayMember, RelayStatusInfo } from "./relay-sync";

describe("relay sync helpers", () => {
  it("labels engine states in French", () => {
    expect(describeRelayState({ configured: false, enabled: false, state: "off" })[0]).toBe("Non configurée");
    expect(describeRelayState({ configured: true, enabled: false, state: "online" })[0]).toBe("Désactivée");
    expect(describeRelayState({ configured: true, enabled: true, state: "online" })).toEqual(["Connectée en temps réel", "success"]);
    expect(describeRelayState({ configured: true, enabled: true, state: "pending" })[1]).toBe("warning");
  });

  it("parses and shows site lists", () => {
    expect(parseSites(" site-01, SITE-02;site-03 ")).toEqual(["SITE-01", "SITE-02", "SITE-03"]);
    expect(parseSites("")).toEqual([]);
    expect(sitesLabel("*")).toBe("Tous les sites");
    expect(sitesLabel("SITE-01,SITE-02")).toBe("SITE-01, SITE-02");
  });

  it("builds the contact link for a self-hosted relay", () => {
    expect(contactURL("karim@radex.ma")).toMatch(/^mailto:karim@radex\.ma\?subject=/);
  });
});

describe("members table", () => {
  const members: RelayMember[] = [
    { kid: "a".repeat(32), label: "Siège", role: "owner", sites: "*", status: "active", joinedAt: 1, lastSeenAt: 0, isSelf: true },
    { kid: "b".repeat(32), label: "Tanger", role: "paie", sites: "SITE-02", status: "active", joinedAt: 2, lastSeenAt: 0, isSelf: false },
  ];

  it("asks for confirmation before revoking, and never offers to revoke the owner", () => {
    const onRevoke = vi.fn();
    render(<RelayMembersSection members={members} canRevoke busy="" onRevoke={onRevoke} />);
    const buttons = screen.getAllByText("Révoquer");
    expect(buttons).toHaveLength(1);
    fireEvent.click(buttons[0]);
    expect(onRevoke).not.toHaveBeenCalled();
    fireEvent.click(screen.getAllByText("Révoquer")[1]);
    expect(onRevoke).toHaveBeenCalledWith(members[1]);
  });

  it("hides revocation from non-administrators", () => {
    render(<RelayMembersSection members={members} canRevoke={false} busy="" onRevoke={() => undefined} />);
    expect(screen.queryByText("Révoquer")).toBeNull();
  });
});

const baseStatus: RelayStatusInfo = {
  configured: true, enabled: true, connected: true, state: "online", relayUrl: "https://relay", room: "r".repeat(32), roomLabel: "Groupe",
  kid: "a".repeat(32), label: "Siège", role: "owner", sites: "*", isOwner: true, epoch: 1, lastSeq: 3, headSeq: 3, pending: 2,
  skipped: 0, lastError: "", lastSyncAt: "", tokenMaxUses: 3, defaultRelayUrl: "", contactEmail: "karim@radex.ma",
};

describe("encrypted relay backups", () => {
  const list = {
    backups: [{ name: "auto-RadexPaieRH-1.paiebak", size: 2048, createdAt: 1, createdBy: "a", automatic: true }],
    usedBytes: 2048, quotaBytes: 1 << 30, canManage: true,
  };
  const handlers = { onUpload: vi.fn(), onRestore: vi.fn(), onDelete: vi.fn(), onDaily: vi.fn() };

  it("explains the premium service when the operator has not enabled it", () => {
    render(<RelayBackupSectionView status={{ ...baseStatus, backupEnabled: false }} list={null} busy="" error="" {...handlers} />);
    expect(screen.getByText("Non activé")).toBeTruthy();
    expect(screen.queryByText("Sauvegarder maintenant")).toBeNull();
  });

  it("uploads, restores after confirmation, and offers the daily schedule (off by default)", () => {
    render(<RelayBackupSectionView status={{ ...baseStatus, backupEnabled: true }} list={list} busy="" error="" {...handlers} />);
    fireEvent.click(screen.getByText("Sauvegarder maintenant"));
    expect(handlers.onUpload).toHaveBeenCalled();
    const daily = screen.getByRole("checkbox") as HTMLInputElement;
    expect(daily.checked).toBe(false);
    fireEvent.click(daily);
    expect(handlers.onDaily).toHaveBeenCalledWith(true);
    fireEvent.click(screen.getByText("Restaurer"));
    expect(handlers.onRestore).not.toHaveBeenCalled();
    fireEvent.click(screen.getAllByText("Restaurer")[1]);
    expect(handlers.onRestore).toHaveBeenCalledWith(list.backups[0]);
  });

  it("keeps the table narrow: size under the name, actions on one row in the pinned column", () => {
    const { container } = render(<RelayBackupSectionView status={{ ...baseStatus, backupEnabled: true }} list={list} busy="" error="" {...handlers} />);
    expect(screen.getByText("2 Ko · automatique")).toBeTruthy();
    expect(screen.queryByText("Taille")).toBeNull();
    const actions = container.querySelector("td.col-actions > .row-actions");
    expect(actions?.textContent).toBe("RestaurerSupprimer");
  });

  it("lets a site-limited instance restore but not upload or delete", () => {
    render(<RelayBackupSectionView status={{ ...baseStatus, role: "paie", sites: "SITE-02", isOwner: false, backupEnabled: true }}
      list={{ ...list, canManage: false }} busy="" error="" {...handlers} />);
    expect(screen.queryByText("Sauvegarder maintenant")).toBeNull();
    expect(screen.queryByText("Supprimer")).toBeNull();
    expect(screen.getByText("Restaurer")).toBeTruthy();
  });

  it("formats sizes and roles", () => {
    expect(formatBytes(2048)).toBe("2 Ko");
    expect(formatBytes(3 * 1024 * 1024)).toBe("3,0 Mo");
    expect(canManageBackups({ role: "admin", sites: "*" })).toBe(true);
    expect(canManageBackups({ role: "admin", sites: "SITE-01" })).toBe(false);
  });
});

describe("admission policy and reset", () => {
  it("lets only the owner change the owner-only admission rule", () => {
    const onChange = vi.fn();
    const { unmount } = render(<RelayAdmissionSection status={baseStatus} busy="" onChange={onChange} />);
    fireEvent.click(screen.getByLabelText("Seul le propriétaire peut admettre de nouvelles instances"));
    expect(onChange).toHaveBeenCalledWith(true);
    unmount();
    render(<RelayAdmissionSection status={{ ...baseStatus, role: "admin", isOwner: false, ownerOnlyAdmit: true }} busy="" onChange={onChange} />);
    expect(screen.queryByRole("checkbox")).toBeNull();
    expect(screen.getByText(/Seul le propriétaire admet/)).toBeTruthy();
  });

  it("asks for confirmation and warns about unsent changes before resetting", () => {
    const onReset = vi.fn();
    render(<RelayResetSection status={{ ...baseStatus, state: "revoked", isOwner: false }} busy="" onReset={onReset} />);
    fireEvent.click(screen.getByText("Quitter / réinitialiser la synchronisation", { selector: "button" }));
    expect(onReset).not.toHaveBeenCalled();
    expect(screen.getByRole("alertdialog").textContent).toContain("2 modification(s)");
    fireEvent.click(screen.getByText("Réinitialiser"));
    expect(onReset).toHaveBeenCalled();
  });
});

function b64url(raw: Uint8Array | string): string {
  const bytes = typeof raw === "string" ? new TextEncoder().encode(raw) : raw;
  let binary = "";
  bytes.forEach((b) => (binary += String.fromCharCode(b)));
  return btoa(binary).replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/, "");
}

const validJoinToken = "paie1." + b64url(JSON.stringify({
  u: "https://relay.radex.ma", r: "r".repeat(32), t: b64url(new Uint8Array(16).fill(7)),
  s: b64url(new Uint8Array(32).fill(8)), m: b64url(new Uint8Array(32).fill(9)),
}));

describe("join token sharing and checks", () => {
  it("refuses a malformed join token inline without calling the backend", async () => {
    const run = vi.fn(async (_name: string, action: () => Promise<string | void>) => { await action(); });
    render(<RelaySetupSection status={baseStatus} busy="" run={run} />);
    const area = screen.getByLabelText("Jeton d'invitation");
    fireEvent.change(area, { target: { value: "paie3.abcdef" } });
    fireEvent.click(screen.getByText("Rejoindre"));
    expect(screen.getByRole("alert")).toHaveTextContent("commencer par « paie1. »");
    expect(run).not.toHaveBeenCalled();
    expect(relayJoin).not.toHaveBeenCalled();

    fireEvent.change(area, { target: { value: validJoinToken } });
    expect(screen.queryByRole("alert")).toBeNull();
    fireEvent.click(screen.getByText("Rejoindre"));
    await waitFor(() => expect(relayJoin).toHaveBeenCalledWith({ token: validJoinToken, instanceLabel: "", mode: "", targetSiteId: "", targetSiteName: "" }));
  });

  it("a poste with data must choose migrate or replace: counts shown, confirm disabled until chosen, errors inline", async () => {
    relayJoin.mockReset();
    relayJoinPreview.mockResolvedValueOnce({
      employees: 12, periods: 3, payrollEntries: 30, navette: 140, leaves: 2, punches: 0, talents: 1, hasData: true, needsChoice: true,
      kind: "", relayHost: "relay.radex.ma", sites: [{ id: "SITE-01", name: "Siège", employees: 12 }],
    } as never);
    const run = vi.fn(async (_name: string, action: () => Promise<string | void>) => { await action(); });
    render(<RelaySetupSection status={baseStatus} busy="" run={run} />);
    fireEvent.change(screen.getByLabelText("Jeton d'invitation"), { target: { value: validJoinToken } });
    fireEvent.click(screen.getByText("Rejoindre"));
    await screen.findByText("Ce poste contient déjà des données");
    expect(screen.getByText("Salariés").nextElementSibling).toHaveTextContent("12");
    expect(screen.getByText(/SITE-01 Siège \(12 salariés\)/)).toBeTruthy();
    const confirm = screen.getByRole("button", { name: "Rejoindre le groupe" });
    expect(confirm).toBeDisabled();
    expect(screen.getByLabelText(/Migrer mes données vers le groupe/)).not.toBeChecked();
    expect(screen.getByLabelText(/Repartir des données du groupe/)).not.toBeChecked();
    expect(relayJoin).not.toHaveBeenCalled();

    fireEvent.click(screen.getByLabelText(/Migrer mes données vers le groupe/));
    expect(confirm).toBeEnabled();
    fireEvent.change(screen.getByLabelText("Nom du site"), { target: { value: "Agence Tanger" } });
    relayJoin.mockRejectedValueOnce(new Error("adhésion annulée, rien n'a été modifié : le snapshot de sécurité a échoué (disque plein)"));
    fireEvent.click(confirm);
    expect(await screen.findByRole("alert")).toHaveTextContent("snapshot de sécurité a échoué");
    expect(relayJoin).toHaveBeenCalledWith({ token: validJoinToken, instanceLabel: "", mode: "migrate", targetSiteId: "", targetSiteName: "Agence Tanger" });
    // The choice stays on screen after the error; replace is sent as chosen.
    fireEvent.click(screen.getByLabelText(/Repartir des données du groupe/));
    relayJoin.mockResolvedValueOnce({});
    fireEvent.click(screen.getByRole("button", { name: "Rejoindre le groupe" }));
    await waitFor(() => expect(relayJoin).toHaveBeenLastCalledWith(expect.objectContaining({ mode: "replace" })));
    await waitFor(() => expect(screen.queryByText("Ce poste contient déjà des données")).toBeNull());
  });

  it("copies the issued token and prepares the e-mail with uses, expiry and a deletion warning", async () => {
    const expiresAt = Date.UTC(2026, 11, 16, 10, 0, 0);
    issueToken.mockResolvedValue({ token: validJoinToken, role: "paie", sites: "*", maxUses: 3, expiresAt });
    const writeText = vi.fn(async () => undefined);
    Object.defineProperty(navigator, "clipboard", { value: { writeText }, configurable: true });
    const open = vi.fn();
    (window as unknown as { runtime: unknown }).runtime = { BrowserOpenURL: open };
    try {
      render(<RelayInviteSection status={{ ...baseStatus, roomLabel: "Atlas & Fils" }} />);
      fireEvent.click(screen.getByText("Générer un jeton"));
      expect(await screen.findByText(validJoinToken)).toBeInTheDocument();

      fireEvent.click(screen.getByText("Copier"));
      expect(await screen.findByText("Jeton copié dans le presse-papiers.")).toBeInTheDocument();
      expect(writeText).toHaveBeenCalledWith(validJoinToken);

      fireEvent.click(screen.getByText("Envoyer par e-mail"));
      expect(open).not.toHaveBeenCalled();
      fireEvent.change(screen.getByLabelText("E-mail du destinataire"), { target: { value: "tanger@atlas.ma" } });
      fireEvent.click(screen.getByText("Envoyer par e-mail"));
      const href = open.mock.calls[0][0] as string;
      expect(href.startsWith("mailto:tanger@atlas.ma?subject=")).toBe(true);
      expect(href).not.toContain("+");
      const url = new URL(href);
      expect(url.searchParams.get("subject")).toContain("« Atlas & Fils »");
      const body = url.searchParams.get("body") || "";
      expect(body).toContain(validJoinToken);
      expect(body).toContain("3 utilisation(s) au plus");
      expect(body).toContain(new Date(expiresAt).toLocaleString("fr-MA"));
      expect(body).toMatch(/supprimez cet e-mail/);
    } finally {
      delete (window as unknown as { runtime?: unknown }).runtime;
    }
  });
});

describe("protocol v2", () => {
  const v2Status: RelayStatusInfo = {
    ...baseStatus, protocol: 2, kind: "main",
    limits: { maxClonesPerSite: 5, maxBranchSites: 3, maxUsersPerInstallation: 10 },
    usage: { clones: { "*": 2 }, branchSites: 1 },
  };
  const siteIds = ["SITE-01", "SITE-02", "SITE-03"];

  it("offers clone and branch to the owner, issues a branch token without SITE-01", async () => {
    issueToken.mockReset();
    issueToken.mockResolvedValue({ token: "paie1.x", kind: "branch", role: "admin", sites: "SITE-02", maxUses: 1, expiresAt: 1 });
    render(<RelayInviteSection status={v2Status} siteIds={siteIds} />);
    expect(screen.getByRole("tab", { name: "Clone (poste supplémentaire du même site)" })).toHaveAttribute("aria-selected", "true");
    expect(screen.getByText("Clones du site principal : 2 / 5")).toBeInTheDocument();
    expect(screen.getByText("Sites succursales : 1 / 3")).toBeInTheDocument();
    fireEvent.click(screen.getByRole("tab", { name: "Site succursale" }));
    expect(screen.queryByRole("checkbox", { name: "SITE-01" })).toBeNull();
    const generate = screen.getByRole("button", { name: "Générer un jeton" });
    expect(generate).toBeDisabled();
    fireEvent.click(screen.getByRole("checkbox", { name: "SITE-02" }));
    expect(generate).toBeEnabled();
    fireEvent.click(generate);
    await waitFor(() => expect(issueToken).toHaveBeenCalled());
    expect(issueToken.mock.calls[0][0]).toMatchObject({ kind: "branch", sites: ["SITE-02"] });
    expect(await screen.findByText("Type : Site succursale")).toBeInTheDocument();
  });

  it("hides the branch option from non-owners and sends a clone kind", async () => {
    issueToken.mockReset();
    issueToken.mockResolvedValue({ token: "paie1.y", kind: "clone", role: "paie", sites: "*", maxUses: 1, expiresAt: 1 });
    render(<RelayInviteSection status={{ ...v2Status, role: "admin", isOwner: false }} siteIds={siteIds} />);
    expect(screen.queryByRole("tab", { name: "Site succursale" })).toBeNull();
    expect(screen.queryByText(/Sites succursales :/)).toBeNull();
    fireEvent.click(screen.getByText("Générer un jeton"));
    await waitFor(() => expect(issueToken).toHaveBeenCalled());
    expect(issueToken.mock.calls[0][0]).toMatchObject({ kind: "clone", sites: [] });
  });

  it("sends no kind on a protocol 1 group and shows no kind choice", async () => {
    issueToken.mockReset();
    issueToken.mockResolvedValue({ token: "paie1.z", kind: "", role: "paie", sites: "*", maxUses: 1, expiresAt: 1 });
    render(<RelayInviteSection status={baseStatus} />);
    expect(screen.queryByRole("tablist")).toBeNull();
    fireEvent.click(screen.getByText("Générer un jeton"));
    await waitFor(() => expect(issueToken).toHaveBeenCalled());
    expect(issueToken.mock.calls[0][0]).toMatchObject({ kind: "" });
  });

  it("disables issuing when a limit is reached", () => {
    const full = { ...v2Status, usage: { clones: { "*": 5 }, branchSites: 3 } };
    render(<RelayInviteSection status={full} siteIds={siteIds} />);
    expect(screen.getByText("Clones du site principal : 5 / 5")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Générer un jeton" })).toBeDisabled();
    expect(screen.getByRole("status")).toHaveTextContent("5 postes au plus");
    fireEvent.click(screen.getByRole("tab", { name: "Site succursale" }));
    fireEvent.click(screen.getByRole("checkbox", { name: "SITE-02" }));
    expect(screen.getByRole("button", { name: "Générer un jeton" })).toBeDisabled();
    expect(screen.getByRole("status")).toHaveTextContent("3 sites succursales au plus");
  });

  it("upgrades a branch with the complete site list after confirmation", () => {
    const members: RelayMember[] = [
      { kid: "a".repeat(32), label: "Siège", role: "owner", sites: "*", status: "active", kind: "main", joinedAt: 1, lastSeenAt: 0, isSelf: true },
      { kid: "c".repeat(32), label: "Rabat", role: "paie", sites: "*", status: "active", kind: "clone", joinedAt: 2, lastSeenAt: 0, isSelf: false },
      { kid: "b".repeat(32), label: "Tanger", role: "admin", sites: "SITE-02", status: "active", kind: "branch", joinedAt: 2, lastSeenAt: 0, isSelf: false },
    ];
    const onRegrant = vi.fn();
    render(<RelayMembersSection members={members} canRevoke busy="" onRevoke={vi.fn()} canRegrant siteIds={siteIds} onRegrant={onRegrant} />);
    expect(screen.getAllByText("Site succursale")).toHaveLength(1);
    expect(screen.getByText("Clone")).toBeInTheDocument();
    const upgrade = screen.getAllByText("Mettre à niveau");
    expect(upgrade).toHaveLength(1);
    fireEvent.click(upgrade[0]);
    const dialog = screen.getByRole("dialog", { name: "Mettre à niveau un site succursale" });
    expect(screen.queryByRole("checkbox", { name: "SITE-01" })).toBeNull();
    expect(screen.queryByRole("checkbox", { name: "SITE-02" })).toBeNull();
    const confirmUpgrade = () => screen.getAllByText("Mettre à niveau").find((b) => dialog.contains(b))!;
    expect(confirmUpgrade()).toBeDisabled();
    fireEvent.click(screen.getByRole("checkbox", { name: "SITE-03" }));
    fireEvent.click(confirmUpgrade());
    expect(onRegrant).not.toHaveBeenCalled();
    expect(screen.getByRole("alertdialog")).toHaveTextContent("SITE-02, SITE-03");
    fireEvent.click(screen.getByText("Confirmer la mise à niveau"));
    expect(onRegrant).toHaveBeenCalledWith(members[2], ["SITE-02", "SITE-03"]);
  });

  it("offers no upgrade without the owner right", () => {
    const branch: RelayMember = { kid: "b".repeat(32), label: "Tanger", role: "admin", sites: "SITE-02", status: "active", kind: "branch", joinedAt: 2, lastSeenAt: 0, isSelf: false };
    render(<RelayMembersSection members={[branch]} canRevoke busy="" onRevoke={vi.fn()} onRegrant={vi.fn()} />);
    expect(screen.queryByText("Mettre à niveau")).toBeNull();
  });

  it("validates the key backup passphrase before uploading", async () => {
    keyBackupUpload.mockReset();
    keyBackupUpload.mockResolvedValue({ ...v2Status, lastKeyBackupAt: "2026-12-16T10:00:00Z" });
    const onChanged = vi.fn();
    render(<RelayKeyBackupSection status={v2Status} onChanged={onChanged} />);
    expect(screen.getByText(v2Status.room)).toBeInTheDocument();
    expect(screen.getByRole("note")).toHaveTextContent("ne peut pas être récupérée");
    const pass = screen.getByLabelText("Phrase de récupération");
    const confirm = screen.getByLabelText("Confirmer la phrase");
    fireEvent.change(pass, { target: { value: "court" } });
    fireEvent.click(screen.getByText("Sauvegarder les clés"));
    expect(screen.getByRole("alert")).toHaveTextContent("12 caractères au moins");
    fireEvent.change(pass, { target: { value: "cheval agrafe batterie" } });
    fireEvent.change(confirm, { target: { value: "cheval agrafe batteri" } });
    fireEvent.click(screen.getByText("Sauvegarder les clés"));
    expect(screen.getByRole("alert")).toHaveTextContent("ne correspondent pas");
    expect(keyBackupUpload).not.toHaveBeenCalled();
    fireEvent.change(confirm, { target: { value: "cheval agrafe batterie" } });
    fireEvent.click(screen.getByText("Sauvegarder les clés"));
    await waitFor(() => expect(keyBackupUpload).toHaveBeenCalledWith("cheval agrafe batterie"));
    expect(await screen.findByText("Clés sauvegardées sur le relais.")).toBeInTheDocument();
    expect(onChanged).toHaveBeenCalled();
    expect(screen.getByText("Supprimer la sauvegarde des clés")).toBeInTheDocument();
  });

  it("deletes the key backup only after confirmation", async () => {
    keyBackupDelete.mockReset();
    keyBackupDelete.mockResolvedValue({ ...v2Status, lastKeyBackupAt: "" });
    render(<RelayKeyBackupSection status={{ ...v2Status, lastKeyBackupAt: "2026-12-16T10:00:00Z" }} onChanged={vi.fn()} />);
    fireEvent.click(screen.getByText("Supprimer la sauvegarde des clés"));
    expect(keyBackupDelete).not.toHaveBeenCalled();
    fireEvent.click(screen.getByText("Supprimer"));
    await waitFor(() => expect(keyBackupDelete).toHaveBeenCalled());
    expect(await screen.findByText("Sauvegarde des clés supprimée du relais.")).toBeInTheDocument();
  });

  it("rates passphrases and maps relay error codes", () => {
    expect(passphraseStrength("short").score).toBe(0);
    expect(passphraseStrength("abcdefghijkl").score).toBe(1);
    expect(passphraseStrength("cheval agrafe batterie").score).toBe(3);
    expect(relayErrorText(new Error("relais: nombre maximal atteint (5) (limit_clones)"))).toMatch(/^Nombre maximal de postes/);
    expect(relayErrorText("relais: x (limit_branches)")).toMatch(/sites succursales/);
    expect(relayErrorText("relais: x (owner_only_branch)")).toMatch(/^Seul le propriétaire/);
    expect(relayErrorText("relais: x (wrap_exists)")).toMatch(/Réessayez/);
    expect(relayErrorText("relais: x (forbidden_backups)")).toMatch(/site principal/);
    expect(relayErrorText("autre erreur")).toBe("autre erreur");
  });
});

describe("protocol v2 panel", () => {
  const status: RelayStatusInfo = {
    ...baseStatus, protocol: 2, kind: "main", backfilling: true, backupEnabled: false,
    limits: { maxClonesPerSite: 5, maxBranchSites: 3, maxUsersPerInstallation: 10 },
    usage: { clones: { "*": 1 }, branchSites: 1 },
  };
  const branch: RelayMember = { kid: "b".repeat(32), label: "Tanger", role: "admin", sites: "SITE-02", status: "active", kind: "branch", joinedAt: 2, lastSeenAt: 0, isSelf: false };

  it("shows v2 status, backfilling and the key backup card, and regrants through the backend", async () => {
    (window as unknown as { go?: unknown }).go = {};
    panel.RelayStatus.mockResolvedValue(status);
    panel.RelayMembers.mockResolvedValue([branch]);
    panel.ListSites.mockResolvedValue([{ id: "SITE-01" }, { id: "SITE-02" }, { id: "SITE-03" }]);
    panel.RelayRegrantMember.mockResolvedValue({ ...branch, sites: "SITE-02,SITE-03" });
    try {
      const { unmount } = render(<RelaySyncPanel isAdmin />);
      expect(await screen.findByText("v2")).toBeInTheDocument();
      expect(screen.getAllByText("Site principal").length).toBeGreaterThan(0);
      expect(screen.getByText(/Rattrapage de l'historique/)).toBeInTheDocument();
      expect(screen.getByText("Sauvegarde des clés du propriétaire")).toBeInTheDocument();
      fireEvent.click(await screen.findByText("Mettre à niveau"));
      fireEvent.click(await screen.findByRole("checkbox", { name: "SITE-03" }));
      const dialog = screen.getByRole("dialog");
      fireEvent.click(screen.getAllByText("Mettre à niveau").find((b) => dialog.contains(b))!);
      fireEvent.click(screen.getByText("Confirmer la mise à niveau"));
      await waitFor(() => expect(panel.RelayRegrantMember).toHaveBeenCalledWith({ kid: branch.kid, sites: ["SITE-02", "SITE-03"] }));
      expect(await screen.findByText("« Tanger » couvre désormais : SITE-02, SITE-03.")).toBeInTheDocument();
      unmount();
    } finally {
      delete (window as unknown as { go?: unknown }).go;
    }
  });

  it("hides the key backup card from a non-owner administrator", async () => {
    (window as unknown as { go?: unknown }).go = {};
    panel.RelayStatus.mockResolvedValue({ ...status, role: "admin", isOwner: false, kind: "clone", backfilling: false });
    panel.RelayMembers.mockResolvedValue([]);
    try {
      const { unmount } = render(<RelaySyncPanel isAdmin />);
      expect(await screen.findByText("v2")).toBeInTheDocument();
      expect(screen.queryByText("Sauvegarde des clés du propriétaire")).toBeNull();
      expect(screen.queryByText(/Rattrapage de l'historique/)).toBeNull();
      unmount();
    } finally {
      delete (window as unknown as { go?: unknown }).go;
    }
  });

  it("restores the owner from the setup screen after checking the recovery ID and passphrase", async () => {
    keyBackupRestore.mockReset();
    const run = vi.fn(async (_name: string, action: () => Promise<string | void>) => { await action(); });
    render(<RelaySetupSection status={{ ...baseStatus, configured: false, defaultRelayUrl: "https://paie-relay.radex.ma" }} busy="" run={run} />);
    fireEvent.change(screen.getByLabelText("Identifiant de récupération"), { target: { value: "xyz" } });
    fireEvent.click(screen.getByText("Restaurer"));
    expect(screen.getByRole("alert")).toHaveTextContent("32 caractères hexadécimaux");
    fireEvent.change(screen.getByLabelText("Identifiant de récupération"), { target: { value: "AB".repeat(16) } });
    fireEvent.change(screen.getByLabelText("Phrase de récupération"), { target: { value: "cheval agrafe batterie" } });
    fireEvent.click(screen.getByText("Restaurer"));
    await waitFor(() => expect(keyBackupRestore).toHaveBeenCalledWith({
      relayUrl: "https://paie-relay.radex.ma", room: "ab".repeat(16), passphrase: "cheval agrafe batterie",
    }));
  });
});

describe("protocol v3: device verification, rotation, e2e test mode", () => {
  const base = {
    configured: true, enabled: true, connected: true, state: "online", relayUrl: "", room: "r", roomLabel: "G", kid: "a".repeat(32),
    label: "Siège", role: "owner", sites: "*", isOwner: true, epoch: 2, lastSeq: 0, headSeq: 0, pending: 0, skipped: 0, lastError: "",
    lastSyncAt: "", tokenMaxUses: 1, defaultRelayUrl: "", contactEmail: "",
  } as RelayStatusInfo;
  const members: RelayMember[] = [
    { kid: "a".repeat(32), label: "Siège", role: "owner", sites: "*", status: "active", joinedAt: 1, lastSeenAt: 0, isSelf: false },
    { kid: "b".repeat(32), label: "Tanger", role: "paie", sites: "SITE-02", status: "active", joinedAt: 2, lastSeenAt: 0, isSelf: true },
    { kid: "c".repeat(32), label: "Fès", role: "admin", sites: "*", status: "active", joinedAt: 3, lastSeenAt: 0, isSelf: false, verified: true },
    { kid: "d".repeat(32), label: "Agadir", role: "paie", sites: "*", status: "active", joinedAt: 4, lastSeenAt: 0, isSelf: false, newDevice: true },
  ];

  it("shows the safety number and marks a member verified", async () => {
    const onSafetyNumber = vi.fn().mockResolvedValue({ kid: "a".repeat(32), label: "Siège", number: "12345 67890 11111 22222 33333 44444 55555 66666 77777 88888 99999 00000", verified: false });
    const onSetVerified = vi.fn().mockResolvedValue(undefined);
    render(<RelayMembersSection members={members} canRevoke={false} busy="" onRevoke={vi.fn()} onSafetyNumber={onSafetyNumber} onSetVerified={onSetVerified} />);
    expect(screen.getByText("Vérifié")).toBeTruthy();
    expect(screen.getByText("Nouvel appareil")).toBeTruthy();
    const buttons = screen.getAllByTitle("Numéro de sécurité");
    expect(buttons).toHaveLength(3); // never on this computer's own row
    fireEvent.click(buttons[0]);
    await waitFor(() => expect(screen.getByTestId("safety-number").textContent).toContain("12345 67890"));
    expect(onSafetyNumber).toHaveBeenCalledWith("a".repeat(32));
    fireEvent.click(screen.getByText("Marquer comme vérifié"));
    await waitFor(() => expect(onSetVerified).toHaveBeenCalledWith("a".repeat(32), true));
    await waitFor(() => expect(screen.getByText("Retirer la vérification")).toBeTruthy());
  });

  it("puts sites under the role and the last-seen time under the state, with one-line actions", () => {
    const { container } = render(<RelayMembersSection members={members} canRevoke busy="" onRevoke={vi.fn()} onSafetyNumber={vi.fn()} />);
    const headers = screen.getAllByRole("columnheader").map((th) => th.textContent);
    expect(headers).not.toContain("Sites");
    expect(headers).not.toContain("Vu");
    expect(screen.getAllByText("Tous les sites").length).toBeGreaterThan(0);
    expect(screen.getAllByText(/^Vu /).length).toBe(members.length);
    expect(screen.getAllByRole("button", { name: "Vérifier" }).length).toBe(3);
    expect(container.querySelectorAll("td.col-actions > .row-actions").length).toBe(members.length);
  });

  it("lists key alerts", () => {
    render(<RelayKeyAlerts alerts={[{ kind: "new_device", kid: "d".repeat(32), label: "Agadir" }, { kind: "verification_lost", kid: "c".repeat(32), label: "Fès" }]} />);
    expect(screen.getByText("Nouvel appareil pour Agadir : vérifiez le numéro de sécurité")).toBeTruthy();
    expect(screen.getByText(/Les clés de Fès ont changé/)).toBeTruthy();
  });

  it("changes the owner's rotation schedule", () => {
    const onChange = vi.fn();
    render(<RelayRotationSection status={{ ...base, rotateEveryDays: 0, epochSince: Date.now() }} busy="" onChange={onChange} />);
    fireEvent.change(screen.getByLabelText(/Renouveler les clés/, { selector: "select" }), { target: { value: "90" } });
    expect(onChange).toHaveBeenCalledWith(90);
  });

  it("turns the e2e test mode on for the owner by default, shows the time left and turns it off", () => {
    const onChange = vi.fn();
    const { rerender } = render(<RelayTestModeSection status={{ ...base, isOwner: false, role: "paie" }} members={members} busy="" onChange={onChange} />);
    fireEvent.click(screen.getByText("Activer pour 60 minutes"));
    expect(onChange).toHaveBeenCalledWith(true, ["a".repeat(32)]);
    fireEvent.change(screen.getByLabelText(/Coordinateur autorisé/, { selector: "select" }), { target: { value: "c".repeat(32) } });
    fireEvent.click(screen.getByText("Activer pour 60 minutes"));
    expect(onChange).toHaveBeenLastCalledWith(true, ["c".repeat(32)]);
    rerender(<RelayTestModeSection status={{ ...base, testMode: true, testModeExpiresAt: Date.now() + 45 * 60000 - 1000, testCoordinators: ["a".repeat(32)] }}
      members={members} busy="" onChange={onChange} />);
    expect(screen.getByText("Actif — 45 min restantes")).toBeTruthy();
    expect(screen.getByText("Coordinateur(s) : Siège")).toBeTruthy();
    fireEvent.click(screen.getByText("Désactiver le mode test"));
    expect(onChange).toHaveBeenLastCalledWith(false, []);
    expect(minutesLeft(1000, 2000)).toBe(0);
    expect(minutesLeft(61000, 1000)).toBe(1);
  });
});
