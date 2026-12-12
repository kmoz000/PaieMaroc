import { fireEvent, render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import {
  canManageBackups, contactURL, describeRelayState, formatBytes, parseSites, RelayAdmissionSection, RelayBackupSectionView,
  RelayMembersSection, RelayResetSection, sitesLabel, type RelayMember, type RelayStatusInfo,
} from "./relay-sync";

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
