import { render, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { PayslipSheet, payslipLines, periodBounds, type PayslipRow } from "./payslip";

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
          lines: [{ code: "30", label: "Salaire de Base", number: "12.58", gain: 81_188 }],
          cumuls: [{ label: "Du 01 au 15", cumuls: part, days: 12.58 }, { label: "Mois entier", cumuls: month, days: 26 }],
          note: "Bulletin partiel du 01/12/26 au 15/12/26",
        }}
      />,
    );
    expect(screen.getByText("01/12/26")).toBeInTheDocument();
    expect(screen.getByText("15/12/26")).toBeInTheDocument();
    expect(screen.getByText("Mois entier")).toBeInTheDocument();
    expect(screen.queryByText("Année")).toBeNull();
    expect(screen.getAllByText("12.58")).toHaveLength(2); // the base line and the « Du 01 au 15 » row
    expect(screen.getByText(/738,18 MAD/)).toBeInTheDocument();
    expect(screen.getByText(/Bulletin partiel/)).toBeInTheDocument();
  });
});
