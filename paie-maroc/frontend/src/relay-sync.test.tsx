import { fireEvent, render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { contactURL, describeRelayState, parseSites, RelayMembersSection, sitesLabel, type RelayMember } from "./relay-sync";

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
