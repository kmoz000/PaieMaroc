import { readFileSync } from "node:fs";
import { join } from "node:path";
import { describe, expect, it } from "vitest";
import { installWindowScrollGuard } from "./window-scroll-guard";

describe("window frame never scrolls (title bar stays in view)", () => {
  it("puts a scrolled frame back at 0, leaves page scrollers alone", () => {
    const frame = document.createElement("div");
    frame.className = "desktop-window";
    const page = document.createElement("div");
    frame.appendChild(page);
    document.body.appendChild(frame);
    const remove = installWindowScrollGuard();
    frame.scrollTop = 60;
    frame.dispatchEvent(new Event("scroll"));
    expect(frame.scrollTop).toBe(0);
    page.scrollTop = 40;
    page.dispatchEvent(new Event("scroll"));
    expect(page.scrollTop).toBe(40);
    remove();
    frame.remove();
  });

  it("the frame clips instead of hiding (a hidden box can be scrolled)", () => {
    const css = readFileSync(join(process.cwd(), "src", "App.css"), "utf8");
    const rule = css.slice(css.indexOf(".desktop-window {"), css.indexOf("}", css.indexOf(".desktop-window {")));
    expect(rule).toMatch(/overflow:\s*clip/);
  });
});
