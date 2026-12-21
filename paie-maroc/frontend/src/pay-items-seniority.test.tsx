import { fireEvent, render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { validateEmployee, type Employee, type PayItem } from "./employee-validation";
import { ENGINE_RULES } from "./rules/engine-values.generated";
import { PAY_ITEM_PRESETS, PayItemsEditor, defaultSeniority, inSeniorityBase } from "./pay-items-editor";

const gain = (code: string, taxable: boolean, seniority?: boolean): PayItem => ({ code, label: code, kind: "gain", amountCentimes: 100, taxable, seniority });

describe("« soumis ancienneté » (Code du travail art. 351)", () => {
  it("defaults from the item type: taxable salary gains in, exempt gains, exclusions and deductions out", () => {
    expect(defaultSeniority(gain("3010", true))).toBe(true);
    expect(defaultSeniority(gain("", true))).toBe(true);
    expect(defaultSeniority(gain("5010", false))).toBe(false);
    for (const code of ["3040", "3060", "3065", "3070", "3080", "3090", "3095"]) expect(defaultSeniority(gain(code, true)), code).toBe(false);
    expect(defaultSeniority({ code: "9100", kind: "deduction", taxable: false })).toBe(false);
  });

  // Parity with the Go engine: the codes come from payroll.SeniorityExcludedCodes
  // (engine-values.generated.ts, stale-file test in internal/rulesref) and the
  // item-type table is the one of TestSeniorityEveryItemTypeAgainstFlag (Go).
  it("matches the Go engine: excluded codes and item-type defaults", () => {
    expect([...ENGINE_RULES.seniorityExcludedCodes]).toEqual(["3040", "3060", "3065", "3070", "3080", "3090", "3095"]);
    const table: [string, PayItem["kind"], boolean, boolean][] = [
      ["3010", "gain", true, true], ["3020", "gain", true, true], ["3030", "gain", true, true], ["3050", "gain", true, true], ["", "gain", true, true],
      ["3040", "gain", true, false], ["3060", "gain", true, false], ["3065", "gain", true, false], ["3070", "gain", true, false],
      ["3080", "gain", true, false], ["3090", "gain", true, false], ["3095", "gain", true, false], [" 3040 ", "gain", true, false],
      ["5010", "gain", false, false], ["5020", "gain", false, false], ["5030", "gain", false, false], ["3010", "gain", false, false],
      ["9100", "deduction", false, false], ["9110", "deduction", false, false], ["9120", "deduction", true, false],
    ];
    for (const [code, kind, taxable, want] of table) {
      expect(defaultSeniority({ code, kind, taxable }), `${code} ${kind} ${taxable}`).toBe(want);
      for (const flag of [true, false]) {
        const item: PayItem = { code, label: code, kind, amountCentimes: 1, taxable, seniority: flag };
        expect(inSeniorityBase(item), `${code} ${kind} flag ${flag}`).toBe(kind === "gain" && flag);
      }
    }
  });

  it("follows the flag when set, never for a deduction", () => {
    expect(inSeniorityBase(gain("3010", true, false))).toBe(false);
    expect(inSeniorityBase(gain("3040", true, true))).toBe(true);
    expect(inSeniorityBase({ ...gain("9100", false, true), kind: "deduction" })).toBe(false);
    expect(inSeniorityBase(gain("3020", true))).toBe(true);
  });

  it("presets carry their default", () => {
    for (const preset of PAY_ITEM_PRESETS) expect(preset.seniority, preset.code).toBe(defaultSeniority(preset));
  });

  it("is editable per item in the editor", () => {
    const onChange = vi.fn();
    const employee = { id: "E1", items: [gain("3010", true), gain("3040", true)], baseSalaryCentimes: 400_000 } as unknown as Employee;
    render(<PayItemsEditor employee={employee} onChange={onChange} />);
    const boxes = screen.getAllByRole("checkbox", { name: /Soumis ancienneté/ }) as HTMLInputElement[];
    expect(boxes.map((box) => box.checked)).toEqual([true, false]);
    fireEvent.click(boxes[0]);
    expect((onChange.mock.calls[0][0] as Employee).items?.[0].seniority).toBe(false);
  });

  it("resets to the type default when « imposable » or the code changes", () => {
    const onChange = vi.fn();
    const employee = { id: "E1", items: [gain("", true, true)], baseSalaryCentimes: 400_000 } as unknown as Employee;
    render(<PayItemsEditor employee={employee} onChange={onChange} />);
    fireEvent.click(screen.getByRole("checkbox", { name: /Imposable/ }));
    expect((onChange.mock.calls.at(-1)![0] as Employee).items?.[0]).toMatchObject({ taxable: false, seniority: false });
    fireEvent.change(screen.getByRole("textbox", { name: "Code" }), { target: { value: "3040" } });
    expect((onChange.mock.calls.at(-1)![0] as Employee).items?.[0]).toMatchObject({ code: "3040", seniority: false });
  });
});

describe("SMIG warning in base-salary mode", () => {
  const smig = ENGINE_RULES.minimumWage.smigMonthlyCentimes;
  const employee = (base: number) =>
    ({ id: "E1", firstName: "A", lastName: "B", cin: "", cnss: "", rib: "", daysWorked: 10, dependants: 0, grossCentimes: 0, exemptCentimes: 0, advanceCentimes: 0, baseSalaryCentimes: base }) as Employee;
  it("warns (never blocks) when the contractual base is under the SMIG", () => {
    const issues = validateEmployee(employee(smig - 1)).filter((issue) => issue.field === "baseSalaryCentimes");
    expect(issues).toEqual([expect.objectContaining({ severity: "warning" })]);
    expect(validateEmployee(employee(smig)).some((issue) => issue.field === "baseSalaryCentimes")).toBe(false);
  });
});

describe("SMIG warning (verified values only)", () => {
  it("skips years without a verified SMIG and follows the period's year", () => {
    const at = (period: string, grossCentimes: number) =>
      validateEmployee({ id: "S1", firstName: "A", lastName: "B", cin: "AB123456", cnss: "", rib: "", daysWorked: 26, dependants: 0, grossCentimes, exemptCentimes: 0, advanceCentimes: 0, period } as Employee)
        .filter((issue) => issue.message.includes("SMIG"));
    expect(at("2025-06", 326_610)).toEqual([]);
    expect(at("2026-06", 326_610).length).toBe(1);
    expect(at("2027-06", 342_272)).toEqual([]);
  });
});
