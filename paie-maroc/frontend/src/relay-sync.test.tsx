import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

const relayJoin = vi.hoisted(() => vi.fn());
const issueToken = vi.hoisted(() => vi.fn());
vi.mock("../wailsjs/go/main/App", async (importOriginal) => ({
  ...(await importOriginal<Record<string, unknown>>()),
  RelayJoin: relayJoin,
  RelayIssueJoinToken: issueToken,
}));

const {
  canManageBackups, contactURL, describeRelayState, formatBytes, parseSites, RelayAdmissionSection, RelayBackupSectionView,
  RelayInviteSection, RelayMembersSection, RelayResetSection, RelaySetupSection, sitesLabel,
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
    fireEvent.change(area, { target: { value: "paie2.abcdef" } });
    fireEvent.click(screen.getByText("Rejoindre"));
    expect(screen.getByRole("alert")).toHaveTextContent("commencer par « paie1. »");
    expect(run).not.toHaveBeenCalled();
    expect(relayJoin).not.toHaveBeenCalled();

    fireEvent.change(area, { target: { value: validJoinToken } });
    expect(screen.queryByRole("alert")).toBeNull();
    fireEvent.click(screen.getByText("Rejoindre"));
    await waitFor(() => expect(relayJoin).toHaveBeenCalledWith({ token: validJoinToken, instanceLabel: "" }));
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
