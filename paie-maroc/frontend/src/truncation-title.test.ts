import { afterEach, describe, expect, it } from "vitest";
import { installTruncationTitles } from "./truncation-title";

function cell(text: string, cut: boolean) {
  const el = document.createElement("span");
  el.textContent = text;
  el.style.textOverflow = "ellipsis";
  Object.defineProperty(el, "scrollWidth", { configurable: true, get: () => (cut ? 300 : 100) });
  Object.defineProperty(el, "clientWidth", { configurable: true, get: () => 100 });
  document.body.append(el);
  return el;
}

describe("truncated text carries its full value", () => {
  let uninstall = () => {};
  afterEach(() => {
    uninstall();
    document.body.innerHTML = "";
  });

  it("adds the full text as title on hover when the ellipsis cuts it", () => {
    uninstall = installTruncationTitles();
    const el = cell("RIB 011 780 0000123456789012 34", true);
    el.dispatchEvent(new Event("pointerover", { bubbles: true }));
    expect(el.getAttribute("title")).toBe("RIB 011 780 0000123456789012 34");
  });

  it("adds no title when the text fits, and keeps an explicit title", () => {
    uninstall = installTruncationTitles();
    const fits = cell("Court", false);
    fits.dispatchEvent(new Event("pointerover", { bubbles: true }));
    expect(fits.hasAttribute("title")).toBe(false);
    const own = cell("Nom très long", true);
    own.setAttribute("title", "Nom complet");
    own.dispatchEvent(new Event("pointerover", { bubbles: true }));
    expect(own.getAttribute("title")).toBe("Nom complet");
  });

  it("finds the cut box from a child target", () => {
    uninstall = installTruncationTitles();
    const el = cell("", true);
    const inner = document.createElement("b");
    inner.textContent = "مؤسسة الفندقة الكبرى أكادير";
    el.append(inner);
    inner.dispatchEvent(new Event("pointerover", { bubbles: true }));
    expect(el.getAttribute("title")).toBe("مؤسسة الفندقة الكبرى أكادير");
  });
});
