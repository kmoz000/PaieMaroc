import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";
import { HelpTip } from "./help-tip";

describe("help tip", () => {
  it("toggles with aria-expanded and closes on Escape, focus back on the button", async () => {
    const user = userEvent.setup();
    render(<HelpTip topic="navette" />);
    const button = screen.getByRole("button", { name: "Aide : Codes de la navette" });
    expect(button).toHaveAttribute("aria-expanded", "false");
    await user.click(button);
    expect(button).toHaveAttribute("aria-expanded", "true");
    const note = screen.getByRole("note", { name: "Codes de la navette" });
    expect(button).toHaveAttribute("aria-controls", note.id);
    expect(note).toHaveTextContent("REPO repos hebdomadaire");
    await user.keyboard("{Escape}");
    expect(screen.queryByRole("note")).toBeNull();
    expect(button).toHaveAttribute("aria-expanded", "false");
    expect(button).toHaveFocus();
  });

  it("closes on a click outside", async () => {
    const user = userEvent.setup();
    render(
      <div>
        <HelpTip topic="relaySync" />
        <p>Ailleurs</p>
      </div>,
    );
    await user.click(screen.getByRole("button", { name: /Rejoindre par identifiant de poste/ }));
    expect(screen.getByRole("note")).toBeInTheDocument();
    await user.click(screen.getByText("Ailleurs"));
    expect(screen.queryByRole("note")).toBeNull();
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
            <HelpTip topic="navette" />
          </form>
        </div>,
      );
      await user.click(screen.getByRole("button", { name: /Codes de la navette/ }));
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
