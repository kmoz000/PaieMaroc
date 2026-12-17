import { fireEvent, render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import {
  describeUpdate, formatCheckDate, isManagedByWindows, UpdateBannerView, UpdateJournalView, UpdatesPanelView, UpgradeBackupNoticeView, type UpdateStatus,
} from "./updates";

const base: UpdateStatus = { enabled: true, currentVersion: "1.0.0", mode: "swap", state: "idle" };

describe("updates", () => {
  it("describes each updater state in French", () => {
    expect(describeUpdate({ ...base, enabled: false, reason: "Version de développement" })).toBe("Version de développement");
    expect(describeUpdate({ ...base, state: "ready", availableVersion: "1.1.0" })).toContain("1.1.0 prête");
    expect(describeUpdate({ ...base, state: "uptodate" })).toBe("Radex Paie & RH est à jour.");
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

describe("silent updates and MSIX", () => {
  const noop = () => undefined;

  it("hides the restart banner when updates install silently, but keeps the rollback notice", () => {
    const ready: UpdateStatus = { ...base, state: "ready", availableVersion: "1.1.0", silentUpdates: true };
    const { rerender } = render(<UpdateBannerView status={ready} busy={false} error="" onRestart={noop} onLater={noop} />);
    expect(screen.queryByText("Mise à jour prête — redémarrer")).toBeNull();
    expect(describeUpdate(ready)).toContain("automatiquement au prochain démarrage");
    rerender(
      <UpdateBannerView status={{ ...base, silentUpdates: true, rolledBackFrom: "1.1.0" }} busy={false} error="" onRestart={noop} onLater={noop} />,
    );
    expect(screen.getByText(/n’a pas démarré correctement/)).toBeTruthy();
  });

  it("shows the proprietary copyright and opens third-party licences in the browser", () => {
    const open = vi.fn();
    (window as unknown as { runtime: { BrowserOpenURL: typeof open } }).runtime = { BrowserOpenURL: open };
    render(<UpdatesPanelView status={base} busy={false} message="" onCheck={noop} onSilent={noop} onRestart={noop} />);
    expect(screen.getByText(/© 2026 Radex\. Tous droits réservés\./)).toBeInTheDocument();
    const link = screen.getByRole("link", { name: "Licences tierces" });
    expect(link).toHaveAttribute("href", "https://paie.radex.ma/licences-tiers");
    fireEvent.click(link);
    expect(open).toHaveBeenCalledWith("https://paie.radex.ma/licences-tiers");
  });

  it("toggles the user setting", () => {
    const onSilent = vi.fn();
    render(<UpdatesPanelView status={base} busy={false} message="" onCheck={noop} onSilent={onSilent} onRestart={noop} />);
    const box = screen.getByLabelText("Installer les mises à jour automatiquement") as HTMLInputElement;
    expect(box.checked).toBe(false);
    fireEvent.click(box);
    expect(onSilent).toHaveBeenCalledWith(true);
  });

  it("shows when an IT policy controls the setting", () => {
    render(
      <UpdatesPanelView status={{ ...base, silentUpdates: true, silentUpdatesPolicy: "stratégie machine (HKLM)" }}
        busy={false} message="" onCheck={noop} onSilent={noop} onRestart={noop} />,
    );
    const box = screen.getByLabelText("Installer les mises à jour automatiquement") as HTMLInputElement;
    expect(box.checked).toBe(true);
    expect(box.disabled).toBe(true);
    expect(screen.getByText(/imposé par votre service informatique \(stratégie machine \(HKLM\)\)/)).toBeTruthy();
  });

  it("leaves MSIX updates to Windows", () => {
    const managed: UpdateStatus = {
      ...base, enabled: false, mode: "managed", state: "disabled", currentVersion: "1.2.3",
      reason: "Mises à jour gérées par Windows (App Installer) : Radex Paie & RH est installé en paquet MSIX.",
    };
    expect(isManagedByWindows(managed)).toBe(true);
    render(<UpdatesPanelView status={managed} busy={false} message="" onCheck={noop} onSilent={noop} onRestart={noop} />);
    expect(screen.getByText(/gérées par Windows/)).toBeTruthy();
    expect(screen.getByText("1.2.3")).toBeTruthy();
    // The check button stays: a double-clicked .msix has no App Installer
    // source, so the user must be able to find and trigger the update.
    expect(screen.getByText("Rechercher maintenant")).toBeTruthy();
    expect(screen.queryByText("Installer avec Windows")).toBeNull();
    expect(screen.queryByLabelText("Installer les mises à jour automatiquement")).toBeNull();
  });

  it("offers App Installer when a newer MSIX version exists", () => {
    const onInstallWindows = vi.fn();
    const available: UpdateStatus = { ...base, enabled: true, mode: "managed", state: "available", availableVersion: "1.3.0", currentVersion: "1.2.3" };
    render(<UpdatesPanelView status={available} busy={false} message="" onCheck={noop} onSilent={noop} onRestart={noop} onInstallWindows={onInstallWindows} />);
    expect(screen.getByText(/Version 1.3.0 disponible/)).toBeTruthy();
    fireEvent.click(screen.getByText("Installer avec Windows"));
    expect(onInstallWindows).toHaveBeenCalled();
  });
});

describe("upgrade backup notice", () => {
  it("shows the backup path once and closes", () => {
    const onClose = vi.fn();
    render(<UpgradeBackupNoticeView notice={{ version: "1.5.0", fromVersion: "1.4.0", path: "C:\\data\\b.paiebak" }} onClose={onClose} />);
    expect(screen.getByText(/version précédente 1.4.0/)).toBeTruthy();
    expect(screen.getByText(/b\.paiebak/)).toBeTruthy();
    fireEvent.click(screen.getByText("Fermer"));
    expect(onClose).toHaveBeenCalled();
  });

  const noop = () => undefined;

  it("ends every state in a clear French message, with download progress and apply failures", () => {
    expect(describeUpdate({ ...base, state: "downloading", availableVersion: "1.1.0", progress: 42, downloaded: 25_000_000, total: 60_000_000 }))
      .toMatch(/Téléchargement de la version 1\.1\.0 : 42 %.*25 Mo sur 60 Mo/);
    expect(describeUpdate({ ...base, state: "available", availableVersion: "1.1.0" })).toContain("Nouvelle version 1.1.0 disponible");
    expect(describeUpdate({ ...base, state: "ready", availableVersion: "1.1.0" })).toContain("prête au redémarrage");
    expect(describeUpdate({ ...base, state: "ready", availableVersion: "1.1.0", applyError: "fichier verrouillé" }))
      .toContain("Le dernier essai d’installation a échoué (fichier verrouillé)");
    expect(describeUpdate({ ...base, state: "error", error: "page web au lieu des informations" })).toMatch(/^Échec de la recherche : page web/);
    expect(describeUpdate(base)).toContain("Aucune recherche effectuée");
  });

  it("never leaves « Rechercher maintenant » disabled by a background state", () => {
    for (const state of ["checking", "downloading", "error", "stale", "ready"]) {
      const { unmount } = render(<UpdatesPanelView status={{ ...base, state, availableVersion: "1.1.0" }} busy={false} message="" onCheck={noop} onSilent={noop} onRestart={noop} />);
      expect(screen.getByRole("button", { name: "Rechercher maintenant" })).toBeEnabled();
      unmount();
    }
    render(<UpdatesPanelView status={{ ...base, state: "downloading", availableVersion: "1.1.0", progress: 30 }} busy={false} message="" onCheck={noop} onSilent={noop} onRestart={noop} />);
    expect(screen.getByRole("progressbar", { name: "Téléchargement de la mise à jour" })).toHaveAttribute("value", "30");
    expect(screen.getByText("Journal des mises à jour")).toBeInTheDocument();
  });

  it("shows why an update was rolled back", () => {
    render(<UpdateBannerView status={{ ...base, rolledBackFrom: "1.1.0", rolledBackTo: "1.0.0", rollbackReason: "sauvegarde avant mise à jour impossible" }}
      busy={false} error="" onRestart={noop} onLater={noop} />);
    expect(screen.getByText(/Cause : sauvegarde avant mise à jour impossible/)).toBeTruthy();
  });

  it("lists the update journal, errors highlighted", () => {
    render(<UpdateJournalView entries={[
      { at: "2026-12-13T09:00:00Z", level: "erreur", event: "installation", message: "Installation de la version 1.1.0 impossible", count: 2 },
      { at: "2026-12-13T08:00:00Z", level: "info", event: "recherche", message: "À jour." },
    ]} />);
    expect(screen.getByText(/Installation de la version 1\.1\.0 impossible/).closest("li")).toHaveClass("update-journal-error");
    expect(screen.getByText(/×2/)).toBeTruthy();
    render(<UpdateJournalView entries={[]} />);
    expect(screen.getByText("Aucun événement enregistré.")).toBeTruthy();
  });
});
