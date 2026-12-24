import { render, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { PayslipSheet, employerAmoShare, payslipLines, payslipName, periodBounds, type PayslipRow } from "./payslip";

const row: PayslipRow = {
  employee: {
    id: "00085", firstName: "Majda", lastName: "Mrhaimimi", cin: "JM53498", cnss: "123453128",
    rib: "123456789012345678901234", daysWorked: 26, dependants: 0, grossCentimes: 167_788,
    exemptCentimes: 14_500, advanceCentimes: 0, gender: "F",
  },
  taxableGross: 153_288, employeeCnss: 6_867, employeeAmo: 3_464, incomeTax: 4_901, netPay: 152_556,
  employerCnss: 13_765, employerAmo: 6_300, familyAllowance: 9_810, trainingTax: 2_453,
  employerCost: 167_788 + 32_328, netTaxable: 104_635,
};

describe("payslip", () => {
  it("computes the period bounds like the Sage bulletin", () => {
    expect(periodBounds("2026-11")).toEqual({ from: "01/11/26", to: "30/11/26", label: "Novembre 2026" });
    expect(periodBounds("2026-02").to).toBe("28/02/26");
  });

  it("builds Sage-style rubric lines with the exempt transport indemnity", () => {
    const lines = payslipLines(row);
    expect(lines[0]).toMatchObject({ code: "30", label: "Salaire de Base", gain: 153_288 });
    expect(lines.find((l) => l.code === "5010")?.gain).toBe(14_500);
    expect(lines.find((l) => l.code === "7010")).toMatchObject({ base: 153_288, deduction: 6_867, employer: 13_765 });
    expect(lines.find((l) => l.label === "Total Brut")?.gain).toBe(167_788);
  });

  it("renders the company, employee and net to pay", () => {
    render(<PayslipSheet row={row} period="2026-11" company={{ name: "RSC_MAROC", affiliateCnss: "6389401" }} />);
    expect(screen.getByText("RSC_MAROC")).toBeInTheDocument();
    expect(screen.getByText(/MRHAIMIMI Majda/)).toBeInTheDocument();
    expect(screen.getByText(/1[\s.\u202f]?525,56 MAD/)).toBeInTheDocument();
    expect(screen.getAllByText("Année")).toHaveLength(1);
  });

  it("leaves out CIN, birth date, sex, marital status and the full RIB", () => {
    const e = { ...row.employee, birthDate: "1988-07-23", maritalStatus: "Marié(e)", childrenCount: 2, bankName: "CIH Bank", paymentMethod: "Virement", mutuelleNumber: "0" };
    const { container } = render(<PayslipSheet row={{ ...row, employee: e }} period="2026-11" company={{ name: "RSC_MAROC" }} />);
    const text = container.textContent ?? "";
    for (const banned of ["JM53498", "23/07/88", "1988", "123456789012345678901234", "12345678901234567890", "Marié", "Féminin", "Sexe", "CIN", "Nb Enf", "N° Mutuelle", "N° CIMR", "—"]) {
      expect(text).not.toContain(banned);
    }
    expect(text).toContain("CIH Bank •••• 1234");
    expect(text).toContain("Mme MRHAIMIMI Majda");
    expect(text).not.toContain("N° CNSS :");
  });

  it("prints no civility when the sex is not set, and no account for cash", () => {
    const e = { ...row.employee, lastName: "Faraj", firstName: "Latifa", gender: "", paymentMethod: "Espèces", bankName: "CIH Bank" };
    expect(payslipName(e)).toBe("FARAJ Latifa");
    const { container } = render(<PayslipSheet row={{ ...row, employee: e }} period="2026-11" company={{ name: "RSC_MAROC", affiliateCnss: "6389401" }} />);
    const text = container.textContent ?? "";
    expect(text).not.toMatch(/M\. FARAJ|Mme FARAJ/);
    expect(text).not.toContain("CIH");
    expect(text).toContain("N° CNSS : 6389401");
  });

  it("renders a part-month bulletin from the backend view, without a year row", () => {
    const month = { gross: 167_788, netTaxable: 104_635, employeeSocial: 10_331, cnssBase: 153_288, incomeTax: 4_901, familyRelief: 0, daysWorked: 26, netPay: 152_556 };
    const part = { ...month, gross: 81_188, daysWorked: 12, netPay: 73_818 };
    render(
      <PayslipSheet
        row={row}
        period="2026-12"
        company={{ name: "RSC_MAROC" }}
        view={{
          from: "01/12/26", to: "15/12/26", monthLabel: "Décembre 2026", partial: true, netPay: 73_818,
          lines: [{ code: "30", label: "Salaire de Base", number: "12,58", gain: 81_188 }],
          cumuls: [{ label: "Du 01 au 15", cumuls: part, days: 12.58 }, { label: "Mois entier", cumuls: month, days: 26 }],
          note: "Bulletin partiel du 01/12/26 au 15/12/26",
        }}
      />,
    );
    expect(screen.getByText("01/12/26")).toBeInTheDocument();
    expect(screen.getByText("15/12/26")).toBeInTheDocument();
    expect(screen.getByText("Mois entier")).toBeInTheDocument();
    expect(screen.queryByText("Année")).toBeNull();
    expect(screen.getAllByText("12,58")).toHaveLength(2); // the base line and the « Du 01 au 15 » row
    expect(screen.getByText(/738,18 MAD/)).toBeInTheDocument();
    expect(screen.getByText(/Bulletin partiel/)).toBeInTheDocument();
  });

  // Reference bulletin from another package (engine figures, see hrdocs payslip_reference_test.go).
  const reference: PayslipRow = {
    employee: {
      id: "00007", firstName: "Sara", lastName: "Alami", cin: "AB123456", cnss: "123456789",
      rib: "011780000012345678901234", daysWorked: 26, dependants: 0, grossCentimes: 343_127, exemptCentimes: 0, advanceCentimes: 0,
    },
    taxableGross: 343_127, employeeCnss: 15_372, employeeAmo: 7_755, incomeTax: 0, netPay: 320_000, professionalExpense: 120_094,
    employerCnss: 30_813, employerAmo: 14_103, familyAllowance: 21_960, trainingTax: 5_490, employerCost: 343_127 + 72_366,
    netTaxable: 199_906, familyRelief: 0, baseProrated: 343_127,
  };

  it("hides zero lines (IR at 0, no CIMR, mutuelle, overtime or bonus)", () => {
    const lines = payslipLines(reference);
    for (const code of ["8010", "7030", "7040", "100", "110", "200", "9000"]) expect(lines.find((l) => l.code === code)).toBeUndefined();
    for (const l of lines) expect(l.total || l.code === "7950" || Boolean(l.gain || l.deduction || l.employer)).toBe(true);
  });

  it("prints only CNSS and AMO 2,26 % on the employer side, totalled 385,68", () => {
    const lines = payslipLines({ ...reference, employeeCimr: 10_000, employerCimr: 13_000, mutuelleEmployee: 5_000, mutuelleEmployer: 5_000 });
    const employer = lines.filter((l) => !l.total && (l.employer || l.employerRate));
    expect(employer.map((l) => l.code)).toEqual(["7010", "7020"]);
    expect(lines.find((l) => l.code === "7020")).toMatchObject({ employerRate: "2,260", employer: 7_755, deduction: 7_755 });
    expect(employerAmoShare(343_127)).toBe(7_755);
    expect(lines.find((l) => l.label === "Total Cotisations")?.employer).toBe(38_568);
    expect(lines.some((l) => /Allocations|formation/.test(l.label))).toBe(false);
  });

  it("renders the reference layout: 3-decimal bases, Période and Année cumuls, one net box", () => {
    const year = { gross: 686_254, netTaxable: 399_812, employeeSocial: 46_254, cnssBase: 686_254, incomeTax: 0, familyRelief: 0, daysWorked: 52, netPay: 640_000 };
    const { container } = render(<PayslipSheet row={reference} period="2026-11" company={{ name: "RSC_MAROC" }} cumuls={year} />);
    expect(screen.getAllByText(/^3[\s.\u00a0\u202f]?431,270$/).length).toBeGreaterThan(0);
    expect(screen.getByText("Nbre jours travaillé")).toBeInTheDocument();
    expect(screen.getByText("Déd. Charges Familiales")).toBeInTheDocument();
    const rows = [...container.querySelectorAll(".sp-cumuls tbody tr")].map((tr) => tr.textContent ?? "");
    expect(rows).toHaveLength(2);
    expect(rows[0]).toMatch(/^Période3[\s\u00a0\u202f]?431,271[\s\u00a0\u202f]?999,06231,273[\s\u00a0\u202f]?431,270,000,0026,00/);
    expect(rows[1]).toMatch(/^Année6[\s\u00a0\u202f]?862,543[\s\u00a0\u202f]?998,12462,546[\s\u00a0\u202f]?862,540,000,0052,00/);
    expect(container.querySelectorAll(".sp-net")).toHaveLength(1);
    expect(screen.getByText(/3[\s.\u202f\u00a0]?200,00 MAD/)).toBeInTheDocument();
    expect(screen.getByText("Pour vous aider à faire valoir vos droits, conservez ce bulletin de paie sans limitation de durée.")).toBeInTheDocument();
  });
});
