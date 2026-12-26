import { afterEach, describe, expect, it, vi } from "vitest";
import { render, screen } from "@testing-library/react";
import { AI_CUTOUT_ENABLED, ImportCleaner } from "./signature-page";

describe("signature picture import", () => {
  afterEach(() => {
    delete (window as unknown as { go?: unknown }).go;
  });

  it("offers only the classic cutout in the desktop app (no AI model download)", () => {
    (window as unknown as { go?: unknown }).go = { main: { App: { PickFiles: vi.fn(async () => []) } } };
    const { container } = render(<ImportCleaner onUse={vi.fn()} notify={vi.fn()} />);
    expect(AI_CUTOUT_ENABLED).toBe(false);
    expect(screen.getByRole("button", { name: "Choisir une photo / un scan" })).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /détourage IA/i })).toBeNull();
    // Pickers go through Go's dialog: no file input in the desktop webview.
    expect(container.querySelector("input[type=file]")).toBeNull();
  });

  it("hides it in the browser build too (the CSP refuses the model download)", () => {
    render(<ImportCleaner onUse={vi.fn()} notify={vi.fn()} />);
    expect(screen.queryByRole("button", { name: /détourage IA/i })).toBeNull();
  });
});
