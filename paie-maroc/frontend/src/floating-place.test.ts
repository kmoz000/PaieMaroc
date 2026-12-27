import { describe, expect, it } from "vitest";
import { placeFloating } from "./floating-place";

const view = { width: 1024, height: 640 };
const field = (top: number, left = 100, width = 200) => ({ top, bottom: top + 36, left, right: left + width });

describe("floating layers stay inside the window", () => {
  it("opens below the field when it fits", () => {
    const p = placeFloating(field(100), { width: 272, height: 300 }, view);
    expect(p.up).toBe(false);
    expect(p.top).toBe(142);
  });

  it("flips above a field near the bottom and ends above it", () => {
    const p = placeFloating(field(560), { width: 272, height: 300 }, view);
    expect(p.up).toBe(true);
    expect(p.top + Math.min(300, p.maxHeight)).toBeLessThanOrEqual(560);
    expect(p.top).toBeGreaterThanOrEqual(8);
  });

  it("caps the height to the room left so the list scrolls inside", () => {
    const p = placeFloating(field(300), { width: 272, height: 900 }, view);
    expect(p.top + p.maxHeight).toBeLessThanOrEqual(view.height - 8);
  });

  it("stays inside the window when the anchor is scrolled below it", () => {
    const p = placeFloating(field(671), { width: 360, height: 551 }, view);
    expect(p.top).toBeGreaterThanOrEqual(8);
    expect(p.top + Math.min(551, p.maxHeight)).toBeLessThanOrEqual(view.height - 8);
  });

  it("shifts back inside the window at the inline end, in LTR and RTL", () => {
    expect(placeFloating(field(100, 900, 100), { width: 272, height: 200 }, view).left).toBe(1024 - 272 - 8);
    expect(placeFloating(field(100, 20, 100), { width: 272, height: 200 }, view, { rtl: true }).left).toBe(8);
  });
});

describe("floating layers never cover the title bar and the top bar", () => {
  const app = { width: 1100, height: 560, top: 94 }; // 38 px title bar + 56 px top bar

  it("opens below when the room under the top bar is shorter than below", () => {
    const p = placeFloating({ top: 303, bottom: 335, left: 300, right: 660 }, { width: 360, height: 304 }, app, { gap: 7 });
    expect(p.up).toBe(false);
    expect(p.top).toBe(342);
  });

  it("caps a list opened above at the top bar, still adjacent to the field", () => {
    const p = placeFloating({ top: 453, bottom: 485, left: 300, right: 660 }, { width: 360, height: 400 }, app, { gap: 4 });
    expect(p.up).toBe(true);
    expect(p.top).toBeGreaterThanOrEqual(102);
    expect(p.top + Math.min(400, p.maxHeight)).toBe(449);
  });
});
