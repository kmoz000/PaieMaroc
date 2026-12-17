import { describe, expect, it } from "vitest";
import { enableTitleBarDoubleClick } from "./titlebar";

describe("title-bar double-click", () => {
  it("defers the native drag to the first mouse move so dblclick reaches the page", () => {
    const win = { wails: { flags: { deferDragToMouseMove: false } } } as unknown as Window;
    enableTitleBarDoubleClick(win);
    expect((win as unknown as { wails: { flags: { deferDragToMouseMove: boolean } } }).wails.flags.deferDragToMouseMove).toBe(true);
  });

  it("does nothing outside the desktop app", () => {
    expect(() => enableTitleBarDoubleClick({} as Window)).not.toThrow();
  });
});
