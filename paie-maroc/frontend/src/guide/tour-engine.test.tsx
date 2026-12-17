import { act, fireEvent, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { useState } from "react";
import { describe, expect, it, vi } from "vitest";
import { TourOverlay } from "./tour-engine";
import type { TourEnd, TourStep } from "./tour-engine";
import { GuideButton, GuideProvider } from "./guide-context";
import { seenKey } from "./guide-storage";

const steps: TourStep[] = [
  { target: "#one", title: "Premier", body: "Texte 1" },
  { target: "#missing", title: "Absent", body: "Jamais affiché" },
  { target: "#two", title: "Deuxième", body: "Texte 2" },
];

function Page({ onEnd }: { onEnd: (result: TourEnd) => void }) {
  const [open, setOpen] = useState(false);
  return (
    <>
      <button id="opener" onClick={() => setOpen(true)}>Lancer</button>
      <div id="one">Zone 1</div>
      <div id="two">Zone 2</div>
      {open && (
        <TourOverlay
          title="Test"
          steps={steps}
          waitMs={0}
          onEnd={(result) => {
            setOpen(false);
            onEnd(result);
          }}
        />
      )}
    </>
  );
}

describe("tour engine", () => {
  it("navigates, skips a missing target and finishes", async () => {
    const user = userEvent.setup();
    const onEnd = vi.fn();
    render(<Page onEnd={onEnd} />);
    await user.click(screen.getByRole("button", { name: "Lancer" }));
    const dialog = await screen.findByRole("dialog", { name: "Premier" });
    expect(dialog).toHaveTextContent("Étape 1 sur 3");
    expect(screen.getByRole("button", { name: "Précédent" })).toBeDisabled();
    expect(screen.getByRole("button", { name: "Suivant" })).toHaveFocus();

    await user.click(screen.getByRole("button", { name: "Suivant" }));
    // #missing is skipped: the last step is shown directly.
    expect(await screen.findByRole("dialog", { name: "Deuxième" })).toBeInTheDocument();
    expect(screen.queryByText("Jamais affiché")).toBeNull();

    await user.click(screen.getByRole("button", { name: "Précédent" }));
    expect(await screen.findByRole("dialog", { name: "Premier" })).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Suivant" }));
    await user.click(await screen.findByRole("button", { name: "Terminer" }));
    expect(onEnd).toHaveBeenCalledWith({ completed: true, shown: 2 });
    expect(screen.queryByRole("dialog")).toBeNull();
  });

  it("closes on Escape and restores focus to the opener", async () => {
    const user = userEvent.setup();
    const onEnd = vi.fn();
    render(<Page onEnd={onEnd} />);
    const opener = screen.getByRole("button", { name: "Lancer" });
    await user.click(opener);
    await screen.findByRole("dialog", { name: "Premier" });
    await user.keyboard("{Escape}");
    expect(screen.queryByRole("dialog")).toBeNull();
    expect(onEnd).toHaveBeenCalledWith({ completed: false, shown: 1 });
    expect(opener).toHaveFocus();
  });

  it("keeps Tab inside the popover", async () => {
    const user = userEvent.setup();
    render(<Page onEnd={() => {}} />);
    await user.click(screen.getByRole("button", { name: "Lancer" }));
    const dialog = await screen.findByRole("dialog", { name: "Premier" });
    for (let i = 0; i < 5; i++) {
      await user.tab();
      expect(dialog.contains(document.activeElement)).toBe(true);
    }
  });

  it("ends without showing anything when no target exists", async () => {
    const onEnd = vi.fn();
    render(<TourOverlay title="Vide" steps={[{ target: "#nope", title: "x", body: "y" }]} waitMs={0} onEnd={onEnd} />);
    await act(async () => {});
    expect(onEnd).toHaveBeenCalledWith({ completed: false, shown: 0 });
    expect(screen.queryByRole("dialog")).toBeNull();
  });
});

describe("guide provider", () => {
  function Shell({ page }: { page: string }) {
    return (
      <GuideProvider page={page} username="karim" navigate={() => {}}>
        <div className="sites-mock">
          <div className="site-row">Site</div>
          <form className="pm-side-form">Formulaire</form>
        </div>
        <GuideButton />
      </GuideProvider>
    );
  }

  it("starts the first-visit tour once when auto tours are on", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    try {
      localStorage.removeItem("radex.guide.autoTours");
      localStorage.removeItem(seenKey("karim", "sites"));
      render(<Shell page="sites" />);
      await act(async () => {
        vi.advanceTimersByTime(800);
      });
      expect(await screen.findByRole("dialog", { name: "Établissements" })).toBeInTheDocument();
      fireEvent.keyDown(screen.getByRole("dialog"), { key: "Escape" });
      expect(screen.queryByRole("dialog")).toBeNull();
      expect(localStorage.getItem(seenKey("karim", "sites"))).toBe("1");
    } finally {
      vi.useRealTimers();
    }
  });

  it("never starts by itself when radex.guide.autoTours is off, but the Guide button does", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    try {
      localStorage.setItem("radex.guide.autoTours", "off");
      localStorage.removeItem(seenKey("karim", "sites"));
      render(<Shell page="sites" />);
      await act(async () => {
        vi.advanceTimersByTime(2000);
      });
      expect(screen.queryByRole("dialog")).toBeNull();
      // The word sits in its own span: narrow top bars hide it (display: none),
      // never shrink it to font-size 0 (layout audit: zero-size visible text).
      const guideButton = screen.getByRole("button", { name: "Guide de cet écran" });
      expect(guideButton.querySelector(".guide-button-text")?.textContent).toBe("Guide");
      fireEvent.click(guideButton);
      expect(await screen.findByRole("dialog", { name: "Établissements" })).toBeInTheDocument();
    } finally {
      vi.useRealTimers();
    }
  });
});
