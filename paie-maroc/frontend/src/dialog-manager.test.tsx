import { afterEach, beforeEach, describe, expect, it } from "vitest";
import { act, fireEvent, render, screen } from "@testing-library/react";
import { useState } from "react";
import { installDialogManager } from "./dialog-manager";

function Harness() {
  const [open, setOpen] = useState(false);
  const [closedBy, setClosedBy] = useState("");
  return (
    <>
      <button onClick={() => setOpen(true)}>Ouvrir</button>
      <span data-testid="closed">{closedBy}</span>
      {open && (
        <div className="backdrop" role="dialog" aria-modal="true">
          <form className="dialog">
            <div className="dialog-head">
              <h2>Titre</h2>
              <button type="button" aria-label="Fermer la fenêtre" data-dialog-close onClick={() => { setOpen(false); setClosedBy("croix"); }}>×</button>
            </div>
            <input aria-label="Nom" />
            <button type="button" onClick={() => { setOpen(false); setClosedBy("annuler"); }}>Annuler</button>
          </form>
        </div>
      )}
    </>
  );
}

const flush = () => act(() => new Promise((resolve) => setTimeout(resolve, 0)));

describe("dialog manager", () => {
  let uninstall: () => void;
  beforeEach(() => { uninstall = installDialogManager(document); });
  afterEach(() => uninstall());

  it("focuses the first field, closes on Escape and returns focus to the opener", async () => {
    render(<Harness />);
    const opener = screen.getByRole("button", { name: "Ouvrir" });
    opener.focus();
    fireEvent.click(opener);
    await flush();
    expect(document.activeElement).toBe(screen.getByLabelText("Nom"));
    fireEvent.keyDown(document.activeElement!, { key: "Escape" });
    await flush();
    expect(screen.queryByRole("dialog")).toBeNull();
    expect(screen.getByTestId("closed")).toHaveTextContent("croix");
    expect(document.activeElement).toBe(opener);
  });

  it("keeps Tab inside the dialog", async () => {
    render(<Harness />);
    fireEvent.click(screen.getByRole("button", { name: "Ouvrir" }));
    await flush();
    const last = screen.getByRole("button", { name: "Annuler" });
    last.focus();
    fireEvent.keyDown(last, { key: "Tab" });
    expect(document.activeElement).toBe(screen.getByRole("button", { name: "Fermer la fenêtre" }));
    fireEvent.keyDown(document.activeElement!, { key: "Tab", shiftKey: true });
    expect(document.activeElement).toBe(last);
  });

  it("lets an open date picker take Escape first", async () => {
    render(<Harness />);
    fireEvent.click(screen.getByRole("button", { name: "Ouvrir" }));
    await flush();
    const calendar = document.createElement("div");
    calendar.className = "pm-calendar";
    document.querySelector(".dialog")!.appendChild(calendar);
    fireEvent.keyDown(document.activeElement!, { key: "Escape" });
    await flush();
    expect(screen.getByRole("dialog")).toBeInTheDocument();
  });
});
