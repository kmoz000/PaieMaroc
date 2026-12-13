// Rot guard: every step of every tour must point at an element that exists on
// its page. The full App is rendered in browser-preview mode (demo admin, demo
// period) and each page is opened from the sidebar, as App.test.tsx does.
import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it } from "vitest";
import App from "../App";
import { GUIDE_PAGES, TOURS } from "./tours";
import type { GuidePage } from "./tours";

const navLabels: Record<GuidePage, RegExp> = {
  overview: /Vue d’ensemble/,
  employees: /Collaborateurs/,
  payroll: /Préparer la paie/,
  periods: /Mois & clôtures/,
  cnss: /Déclaration CNSS/,
  exports: /Exports bancaires/,
  attendance: /Journal de pointage/,
  devices: /Pointeuses ZKTeco/,
  signature: /Signer un document/,
  hrdocs: /Documents RH/,
  settings: /Paramètres société/,
  sites: /Multi-Sites/,
  access: /Accès & utilisateurs/,
};

async function waitForSelector(selector: string, timeout = 3000) {
  const start = Date.now();
  while (Date.now() - start < timeout) {
    if (document.querySelector(selector)) return true;
    await new Promise((resolve) => setTimeout(resolve, 50));
  }
  return false;
}

describe("page tours", () => {
  it("has a tour with at least one step for every page", () => {
    expect(GUIDE_PAGES.sort()).toEqual(Object.keys(navLabels).sort());
    for (const page of GUIDE_PAGES) expect(TOURS[page].steps.length, page).toBeGreaterThan(0);
  });

  it("points every step at an element rendered on its page", async () => {
    const user = userEvent.setup();
    render(<App />);
    const nav = await screen.findByRole("navigation", { name: "Navigation principale" }, { timeout: 3000 });
    const missing: string[] = [];
    for (const page of GUIDE_PAGES) {
      const button = [...nav.querySelectorAll("button")].find((item) => navLabels[page].test(item.textContent ?? ""));
      expect(button, `menu ${page}`).toBeTruthy();
      await user.click(button!);
      for (const step of TOURS[page].steps) {
        if (!(await waitForSelector(step.target))) missing.push(`${page}: ${step.target}`);
      }
      // A printer prompt on the signature page must not hide the next page.
      const later = screen.queryByRole("button", { name: "Plus tard" });
      if (later) await user.click(later);
    }
    expect(missing).toEqual([]);
  }, 60000);
});
