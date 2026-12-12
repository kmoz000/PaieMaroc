import { fireEvent, render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { describeUpdate, formatCheckDate, UpdateBannerView, type UpdateStatus } from "./updates";

const base: UpdateStatus = { enabled: true, currentVersion: "1.0.0", mode: "swap", state: "idle" };

describe("updates", () => {
  it("describes each updater state in French", () => {
    expect(describeUpdate({ ...base, enabled: false, reason: "Version de développement" })).toBe("Version de développement");
    expect(describeUpdate({ ...base, state: "ready", availableVersion: "1.1.0" })).toContain("1.1.0 prête");
    expect(describeUpdate({ ...base, state: "uptodate" })).toBe("PaieMaroc est à jour.");
    expect(describeUpdate({ ...base, state: "stale" })).toContain("périmées");
    expect(describeUpdate({ ...base, state: "error", error: "hors ligne" })).toContain("hors ligne");
    expect(formatCheckDate(undefined)).toBe("jamais");
    expect(formatCheckDate("pas une date")).toBe("jamais");
  });

  it("offers restart or later once an update is ready", () => {
    const onRestart = vi.fn();
    const onLater = vi.fn();
    const { rerender } = render(
      <UpdateBannerView status={{ ...base, state: "downloading" }} busy={false} error="" onRestart={onRestart} onLater={onLater} />,
    );
    expect(screen.queryByText("Mise à jour prête — redémarrer")).toBeNull();
    rerender(
      <UpdateBannerView status={{ ...base, state: "ready", availableVersion: "1.1.0" }} busy={false} error="" onRestart={onRestart} onLater={onLater} />,
    );
    expect(screen.getByText("Mise à jour prête — redémarrer")).toBeTruthy();
    fireEvent.click(screen.getByText("Redémarrer maintenant"));
    fireEvent.click(screen.getByText("Plus tard"));
    expect(onRestart).toHaveBeenCalledOnce();
    expect(onLater).toHaveBeenCalledOnce();
  });

  it("reports an automatic rollback with the backup location", () => {
    render(
      <UpdateBannerView
        status={{ ...base, state: "idle", rolledBackFrom: "1.1.0", backupPath: "/tmp/avant.paiebak" }}
        busy={false} error="" onRestart={() => undefined} onLater={() => undefined}
      />,
    );
    expect(screen.getByText(/1\.1\.0 n’a pas démarré correctement/)).toBeTruthy();
    expect(screen.getByText(/avant\.paiebak/)).toBeTruthy();
  });
});
