import { act, fireEvent, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { readdirSync, readFileSync, statSync } from "node:fs";
import { join } from "node:path";
import { describe, expect, it, vi } from "vitest";
import { ENGINE_RULES } from "./engine-values.generated";
import {
  RULE_IDS,
  engineValue,
  formatsKnown,
  legalContent,
  legalFr,
  placeholders,
  ruleForExportFormat,
  ruleForIssue,
  ruleTextKey,
  yearRules,
  setLegalPeriod,
  type LegalKey,
  type RuleId,
} from "./legal-catalog";
import { LegalTip, LegalTips } from "./legal-tip";

const YEARS = Object.keys(ENGINE_RULES.byYear).map(Number);
const textKeys = (Object.keys(legalFr) as LegalKey[]).filter((key) => /\.text(\w*)$/.test(key));
// Format and record names that legitimately contain digits.
const NAMES = /SIMT 500|ISO 20022|pain\.001|Sage 100|i7|n° 65-00|n° 65-99|1-72-184|2\.25\.983/g;

/** Every leaf path of the snapshot; byYear.<y>.* collapses to year.*. */
function leaves(node: unknown, prefix: string, out: Set<string>) {
  if (Array.isArray(node) || node === null || typeof node !== "object") {
    out.add(prefix);
    return;
  }
  for (const [key, value] of Object.entries(node)) {
    if (prefix === "byYear") leaves(value, "year", out);
    else leaves(value, prefix ? `${prefix}.${key}` : key, out);
  }
}

describe("legal catalog", () => {
  it("has a title, a text and a source for every rule", () => {
    for (const id of RULE_IDS) {
      for (const part of ["title", "text", "source"]) {
        expect(legalFr, `${id}.${part}`).toHaveProperty(`legal.${id}.${part}`);
      }
    }
  });

  it("never types a figure: values come from placeholders only", () => {
    for (const key of textKeys) {
      const bare = legalFr[key].replace(/\{[^}]*\}/g, "").replace(NAMES, "");
      expect(bare, key).not.toMatch(/\d/);
    }
  });

  it("resolves every placeholder to an engine value for every year", () => {
    for (const key of [...textKeys, "legal.fmt.bracket", "legal.fmt.seniorityTier"] as LegalKey[]) {
      for (const { path, format } of placeholders(legalFr[key])) {
        if (key.startsWith("legal.fmt.")) continue;
        expect(formatsKnown(format), `${key}: format ${format}`).toBe(true);
        if (path === "year") continue;
        for (const year of YEARS) expect(engineValue(path, year), `${key}: ${path} (${year})`).toBeDefined();
      }
    }
  });

  it("gives every engine value used by the UI a tooltip entry", () => {
    const all = new Set<string>();
    leaves(ENGINE_RULES, "", all);
    const sourceKeys = (Object.keys(legalFr) as LegalKey[]).filter((key) => key.endsWith(".source"));
    const used = new Set([...textKeys, ...sourceKeys].flatMap((key) => placeholders(legalFr[key]).map((p) => p.path)));
    // Used by the tooltip footer and the text variants, not by a placeholder.
    const structural = ["rulesVersion", "rulesFiles", "seniorityExcludedCodes", "year.smigMonthlyCentimes", "firstYear", "lastYear", "year.rulesId", "year.professionalExpense.hasHighIncomeThreshold"];
    const missing = [...all].filter((path) => !used.has(path) && !structural.includes(path));
    expect(missing).toEqual([]);
  });

  it("renders the values the engine applies", () => {
    const year = ENGINE_RULES.lastYear;
    const cnss = legalContent("cnss", year, "fr").text;
    const pct = (bp: number) => `${new Intl.NumberFormat("fr-FR", { maximumFractionDigits: 2 }).format(bp / 100)} %`;
    const mad = (c: number) => `${new Intl.NumberFormat("fr-FR", { maximumFractionDigits: 2 }).format(c / 100)} MAD`;
    expect(cnss).toContain(pct(ENGINE_RULES.cnss.employeeRateBp));
    expect(cnss).toContain(pct(ENGINE_RULES.cnss.employerRateBp));
    expect(cnss).toContain(mad(ENGINE_RULES.cnss.monthlyCeilingCentimes));
    const ir = legalContent("irScale", year, "fr").text;
    for (const bracket of ENGINE_RULES.byYear[String(year) as "2026"].incomeTaxBrackets) expect(ir).toContain(pct(bracket.rateBp));
    expect(legalContent("seniority", year, "fr").text).toContain(pct(ENGINE_RULES.seniority[0].rateBp));
    expect(legalContent("overtime", year, "fr").text).toContain(String(ENGINE_RULES.workTime.standardMonthlyHours));
    for (const id of RULE_IDS) expect(legalContent(id, year, "fr").text, id).not.toMatch(/\{[\w.|]+\}/);
  });

  it("follows the rules of the payroll year", () => {
    const first = ENGINE_RULES.firstYear;
    // 20 % before LF 2023; LF 2023 split rate (35 % / 25 % above 78 000 MAD) until 2026; single 45 % rate from LF 2027.
    expect(ruleTextKey("professionalExpense", first)).toBe("legal.professionalExpense.textFlat");
    expect(ruleTextKey("professionalExpense", 2022)).toBe("legal.professionalExpense.textFlat");
    expect(ruleTextKey("professionalExpense", 2023)).toBe("legal.professionalExpense.text");
    expect(ruleTextKey("professionalExpense", 2026)).toBe("legal.professionalExpense.text");
    expect(ruleTextKey("professionalExpense", 2027)).toBe("legal.professionalExpense.textFlat");
    expect(ruleTextKey("professionalExpense", ENGINE_RULES.lastYear)).toBe("legal.professionalExpense.textFlat");
    const family = (y: number) => legalContent("family", y, "fr").text;
    expect(family(2024)).not.toEqual(family(2026));
    // Outside the snapshot, the nearest regime applies (only the quoted year differs).
    expect(family(2099)).toEqual(family(ENGINE_RULES.lastYear).replaceAll(String(ENGINE_RULES.lastYear), "2099"));
  });

  it("cites the finance law of each year's rules file, per rule", () => {
    const source = (id: "irScale" | "professionalExpense" | "family", y: number) => legalContent(id, y, "fr").source;
    for (const year of YEARS) {
      const { citations } = yearRules(year);
      expect(source("irScale", year)).toContain(citations.incomeTax);
      expect(source("professionalExpense", year)).toContain(citations.professionalExpense);
      expect(source("family", year)).toContain(citations.familyRelief);
      for (const id of ["irScale", "professionalExpense", "family"] as const) expect(source(id, year)).not.toMatch(/[{}]/);
    }
    for (const id of ["irScale", "professionalExpense", "family"] as const) {
      for (const year of [2027, 2028, 2031]) {
        expect(source(id, year)).toContain("60.26");
        expect(source(id, year)).not.toMatch(/2025|2023/);
      }
    }
    expect(source("irScale", 2026)).toContain("LF 2025");
    expect(source("professionalExpense", 2026)).toContain("LF 2023");
    expect(source("family", 2026)).toContain("LF 2026");
    expect(source("professionalExpense", 2022)).toContain("avant la LF 2023");
  });

  it("maps every « Contrôler » field and export format to a rule", () => {
    for (const field of ["id", "cin", "cnss", "rib", "daysWorked", "dependants", "grossCentimes", "exemptCentimes", "advanceCentimes", "hireDate", "birthDate", "cimrRateBp", "overtimeHours50", "items[3]", "targetNetCentimes", "firstName", "mutuelle"]) {
      expect(ruleForIssue(field), field).not.toBeNull();
    }
    expect(ruleForIssue("id", "Ce matricule est utilisé plusieurs fois.")).toBe("checkDuplicateId");
    expect(ruleForIssue("rib", "Ce RIB est aussi utilisé par X.")).toBe("checkDuplicateRib");
    expect(ruleForExportFormat("simt500")).toBe("exportSimt");
    expect(ruleForExportFormat("csv")).toBeNull();
  });

  it("is used in the UI: every rule is reachable from a screen", () => {
    const root = join(__dirname, "..");
    const files: string[] = [];
    const walk = (dir: string) => {
      for (const name of readdirSync(dir)) {
        const path = join(dir, name);
        if (statSync(path).isDirectory()) walk(path);
        else if (/\.tsx$/.test(name) && !/\.test\.tsx$/.test(name) && !path.includes(`${join("rules", "")}`)) files.push(path);
      }
    };
    walk(root);
    const source = files.map((file) => readFileSync(file, "utf8")).join("\n");
    const literal = new Set([...source.matchAll(/rule="(\w+)"/g)].map((m) => m[1]));
    // <LegalTips rules={["a", "b"]} /> groups several rules in one « ? ».
    for (const group of source.matchAll(/rules=\{\[([^\]]*)\]\}/g))
      for (const id of group[1].matchAll(/"(\w+)"/g)) literal.add(id[1]);
    const viaIssue = new Set(["id", "rib", "cin", "cnss", "daysWorked", "dependants", "grossCentimes", "exemptCentimes", "advanceCentimes", "hireDate", "birthDate", "cimrRateBp", "cimrNumber", "mutuelleNumber", "overtimeHours25", "items", "targetNetCentimes", "firstName"].map((f) => ruleForIssue(f)));
    viaIssue.add("checkDuplicateId").add("checkDuplicateRib");
    const viaExport = new Set(["simt500", "iso20022", "cnss-control", "sage100"].map(ruleForExportFormat));
    expect(source.includes("ruleForIssue(")).toBe(true);
    expect(source.includes("ruleForExportFormat(")).toBe(true);
    for (const id of literal) expect(RULE_IDS, `unknown rule "${id}"`).toContain(id);
    const unreachable = RULE_IDS.filter((id) => !literal.has(id) && !viaIssue.has(id) && !viaExport.has(id));
    expect(unreachable).toEqual([]);
  });
});

describe("legal tip", () => {
  it("opens on hover, describes the button and closes when the pointer leaves", async () => {
    vi.useFakeTimers();
    try {
      render(<LegalTip rule="cnss" year={2026} />);
      const button = screen.getByRole("button", { name: "Règle : Cotisations CNSS" });
      const description = document.getElementById(button.getAttribute("aria-describedby")!);
      expect(description).toHaveTextContent("Source");
      expect(description).toHaveTextContent("à confirmer");
      fireEvent.mouseEnter(button.parentElement!);
      expect(screen.getByRole("note", { name: "Cotisations CNSS" })).toBeInTheDocument();
      fireEvent.mouseLeave(button.parentElement!);
      act(() => {
        vi.advanceTimersByTime(300);
      });
      expect(screen.queryByRole("note")).toBeNull();
    } finally {
      vi.useRealTimers();
    }
  });

  it("opens on keyboard focus, pins on click, Escape closes and keeps focus", async () => {
    const user = userEvent.setup();
    render(
      <>
        <input aria-label="Avant" />
        <LegalTip rule="seniority" year={2026} />
      </>,
    );
    await user.click(screen.getByLabelText("Avant"));
    await user.tab();
    const button = screen.getByRole("button", { name: /Prime d’ancienneté/ });
    expect(button).toHaveFocus();
    expect(button).toHaveAttribute("aria-expanded", "true");
    const note = screen.getByRole("note");
    expect(button).toHaveAttribute("aria-controls", note.id);
    expect(note).toHaveTextContent("Code du travail, art. 350");
    expect(note).not.toHaveTextContent("à confirmer");
    await user.keyboard("{Escape}");
    expect(screen.queryByRole("note")).toBeNull();
    expect(button).toHaveFocus();
    await user.click(button);
    expect(button).toHaveAttribute("aria-expanded", "true");
  });

  it("flags sources « à confirmer » and reference-only figures", async () => {
    const user = userEvent.setup();
    render(<LegalTip rule="minimumWage" year={2026} />);
    await user.click(screen.getByRole("button", { name: /SMIG/ }));
    const note = screen.getByRole("note");
    expect(note).toHaveTextContent("à confirmer");
    expect(note).toHaveTextContent("le calcul ne l’applique pas");
  });

  it("quotes the selected period's year by default", async () => {
    const user = userEvent.setup();
    act(() => setLegalPeriod("2024-05"));
    render(<LegalTip rule={"family" as RuleId} />);
    await user.click(screen.getByRole("button", { name: /Charges de famille/ }));
    expect(screen.getByRole("note")).toHaveTextContent("2024");
    act(() => setLegalPeriod(`${ENGINE_RULES.lastYear}-01`));
  });
});

describe("LegalTips", () => {
  it("shows several rules behind one « ? », one section per rule", async () => {
    const user = userEvent.setup();
    render(<LegalTips rules={["cnss", "amo", "irScale"]} year={2026} />);
    const buttons = screen.getAllByRole("button");
    expect(buttons).toHaveLength(1);
    await user.click(buttons[0]);
    const note = screen.getByRole("note");
    expect(note).toHaveTextContent("Cotisations CNSS");
    expect(note).toHaveTextContent("Assurance maladie obligatoire (AMO)");
    expect(note).toHaveTextContent("Barème de l’IR");
    expect(note.querySelectorAll(".info-tip-section")).toHaveLength(3);
  });
});
