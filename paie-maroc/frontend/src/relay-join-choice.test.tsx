import { render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { RelayJoinChoice, RelayJoinProgress, emptyJoinChoice, type RelayJoinPreviewInfo } from "./relay-join-choice";
import { subscribeDataReload } from "./relay-data-reload";

const preview: RelayJoinPreviewInfo = {
  employees: 4, periods: 1, payrollEntries: 4, navette: 20, leaves: 0, punches: 7, talents: 0, hasData: true, needsChoice: true,
  kind: "branch", relayHost: "relay.radex.ma", sites: [{ id: "SITE-01", name: "Siège", employees: 4 }],
};

describe("relay join choice", () => {
  it("preselects nothing and keeps the site fields disabled until « Migrer »", () => {
    const { rerender } = render(<RelayJoinChoice preview={preview} value={emptyJoinChoice} onChange={() => undefined} />);
    expect(screen.getAllByRole("radio").every((radio) => !(radio as HTMLInputElement).checked)).toBe(true);
    expect(screen.getByLabelText("Nom du site")).toBeDisabled();
    expect(screen.getByText("Pointages").nextElementSibling).toHaveTextContent("7");
    rerender(<RelayJoinChoice preview={preview} value={{ ...emptyJoinChoice, mode: "migrate" }} onChange={() => undefined} />);
    expect(screen.getByLabelText("Nom du site")).toBeEnabled();
    // A branch invitation fixes the site id.
    expect(screen.getByLabelText("Identifiant du site")).toBeDisabled();
    expect(screen.getByText("Le site est fixé par l'invitation.")).toBeTruthy();
  });

  it("shows the outcome: site map, collisions, snapshot to restore after leaving", () => {
    render(<RelayJoinProgress lastSeq={9} headSeq={9} join={{
      mode: "migrate", phase: "done", safetySnapshot: "snapshot-a.paiebak", parkedSnapshot: "snapshot-b.paiebak", unpublished: 2, error: "",
      report: { sites: [{ from: "SITE-01", to: "SITE-03", name: "Tanger", existing: false }], counts: {}, employees: ["EMP-0001"],
        collisions: [{ kind: "employee", id: "EMP-0003", name: "Salma Tazi" }] },
    }} />);
    expect(screen.getByText("Migration terminée : 1 salariés migrés.")).toBeTruthy();
    expect(screen.getByText("SITE-01 devient SITE-03")).toBeTruthy();
    expect(screen.getByText("EMP-0003 · Salma Tazi")).toBeTruthy();
    expect(screen.getByText(/snapshot-b\.paiebak.*quittez d'abord le groupe/)).toBeTruthy();
  });

  it("shows the catch-up progress while the group's data arrives", () => {
    render(<RelayJoinProgress lastSeq={3} headSeq={10} join={{ mode: "replace", phase: "cleared", safetySnapshot: "s", parkedSnapshot: "", report: null, unpublished: 0, error: "" }} />);
    expect(screen.getByText("Réception des données du groupe : événement 3 / 10.")).toBeTruthy();
  });
});

describe("data reload after a join", () => {
  it("collapses a burst into one reload in flight plus one trailing reload, and stops on unsubscribe", async () => {
    vi.useFakeTimers();
    let fire: () => void = () => undefined;
    const unsubscribe = vi.fn();
    const subscribe = vi.fn((_name: string, handler: () => void) => { fire = handler; return unsubscribe; });
    let release: () => void = () => undefined;
    const reload = vi.fn(() => new Promise<void>((resolve) => { release = resolve; }));
    const stop = subscribeDataReload(reload, { subscribe, minIntervalMs: 1000 });
    expect(subscribe).toHaveBeenCalledWith("relay:data-reload", expect.any(Function));
    fire();
    fire();
    fire();
    expect(reload).toHaveBeenCalledTimes(1);
    release();
    await vi.advanceTimersByTimeAsync(0);
    expect(reload).toHaveBeenCalledTimes(1); // trailing one waits for the interval
    await vi.advanceTimersByTimeAsync(1000);
    expect(reload).toHaveBeenCalledTimes(2);
    release();
    await vi.advanceTimersByTimeAsync(0);
    fire();
    stop();
    await vi.advanceTimersByTimeAsync(5000);
    expect(reload).toHaveBeenCalledTimes(2);
    expect(unsubscribe).toHaveBeenCalled();
    vi.useRealTimers();
  });
});
