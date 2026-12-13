import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";
import { HelpTip } from "./help-tip";
import { HELP_TEXTS } from "./help-texts";

describe("help tip", () => {
  it("toggles with aria-expanded and closes on Escape, focus back on the button", async () => {
    const user = userEvent.setup();
    render(<HelpTip topic="cnss" />);
    const button = screen.getByRole("button", { name: "Aide : Plafonds CNSS et AMO" });
    expect(button).toHaveAttribute("aria-expanded", "false");
    await user.click(button);
    expect(button).toHaveAttribute("aria-expanded", "true");
    const note = screen.getByRole("note", { name: "Plafonds CNSS et AMO" });
    expect(button).toHaveAttribute("aria-controls", note.id);
    expect(note).toHaveTextContent("6 000 MAD");
    await user.keyboard("{Escape}");
    expect(screen.queryByRole("note")).toBeNull();
    expect(button).toHaveAttribute("aria-expanded", "false");
    expect(button).toHaveFocus();
  });

  it("closes on a click outside", async () => {
    const user = userEvent.setup();
    render(
      <div>
        <HelpTip topic="overtime" />
        <p>Ailleurs</p>
      </div>,
    );
    await user.click(screen.getByRole("button", { name: /Heures supplémentaires/ }));
    expect(screen.getByRole("note")).toBeInTheDocument();
    await user.click(screen.getByText("Ailleurs"));
    expect(screen.queryByRole("note")).toBeNull();
  });

  it("quotes the figures of the calculation core", () => {
    // internal/payroll: cnssCap 600_000 centimes, 4.48 % / 8.98 %, AMO 2.26 % / 4.11 %, 191 h, art. 350 brackets.
    const all = Object.values(HELP_TEXTS).map((help) => help.body.join(" ")).join(" ");
    for (const figure of ["4,48 %", "8,98 %", "2,26 %", "4,11 %", "6 000 MAD", "191 h", "40 000 MAD", "37 %", "25 % après 25 ans", "99 999", "96 h"]) {
      expect(all).toContain(figure);
    }
  });
});

describe("help tip inside a modal", () => {
  it("Escape closes the tip only, not the surrounding dialog", async () => {
    const { installDialogManager } = await import("../dialog-manager");
    const uninstall = installDialogManager(document);
    const close = vi.fn();
    const user = userEvent.setup();
    try {
      render(
        <div className="backdrop">
          <form className="dialog">
            <button type="button" data-dialog-close onClick={close}>×</button>
            <input aria-label="Saisie" />
            <HelpTip topic="overtime" />
          </form>
        </div>,
      );
      await user.click(screen.getByRole("button", { name: /Heures supplémentaires/ }));
      await user.keyboard("{Escape}");
      expect(screen.queryByRole("note")).toBeNull();
      expect(close).not.toHaveBeenCalled();
      await user.keyboard("{Escape}");
      expect(close).toHaveBeenCalled();
    } finally {
      uninstall();
    }
  });
});
