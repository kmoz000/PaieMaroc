import { beforeEach, describe, expect, it } from "vitest";
import { fitZoom, readStoredZoom } from "./editor";

describe("template editor zoom", () => {
  beforeEach(() => localStorage.clear());

  it("defaults to fit page width", () => {
    expect(readStoredZoom()).toBe("fit");
  });

  it("restores a remembered manual zoom and ignores junk", () => {
    localStorage.setItem("paiemaroc.templateEditor.zoom", "1.3");
    expect(readStoredZoom()).toBe(1.3);
    localStorage.setItem("paiemaroc.templateEditor.zoom", "9");
    expect(readStoredZoom()).toBe("fit");
    localStorage.setItem("paiemaroc.templateEditor.zoom", "fit");
    expect(readStoredZoom()).toBe("fit");
  });

  it("fits an A4 page in narrow and wide canvases", () => {
    const a4 = 210 * (96 / 25.4);
    expect(fitZoom(600, a4)).toBeLessThan(1);
    expect(fitZoom(600, a4) * a4).toBeLessThanOrEqual(600 - 48);
    expect(fitZoom(5000, a4)).toBe(2);
    expect(fitZoom(100, a4)).toBe(0.5);
  });
});
