import { describe, expect, it } from "vitest";
import { useState } from "react";
import { fireEvent, render, screen } from "@testing-library/react";
import {
  TransferSliceControl,
  WHOLE_MONTH,
  daysInPeriod,
  transferSliceDays,
  type TransferSlice,
} from "./transfer-slice";

function Harness({ format = "simt500" }: { format?: string }) {
  const [value, setValue] = useState<TransferSlice>(WHOLE_MONTH);
  return (
    <>
      <TransferSliceControl format={format} period="2026-02" value={value} onChange={setValue} />
      <output data-testid="sent">{JSON.stringify(transferSliceDays(value, format))}</output>
    </>
  );
}

describe("TransferSliceControl", () => {
  it("defaults to the whole month and reveals the days and the warning in place", () => {
    render(<Harness />);
    const control = screen.getByTestId("transfer-slice");
    const whole = screen.getByLabelText("Mois entier") as HTMLInputElement;
    const part = screen.getByLabelText("Partie du mois") as HTMLInputElement;
    const start = screen.getByLabelText("Jour de début") as HTMLInputElement;
    const warning = control.querySelector(".transfer-slice-warning")!;
    expect(whole.checked).toBe(true);
    expect(control.className).not.toContain("is-partial");
    // Always mounted (the space is reserved), just disabled and hidden.
    expect(start.disabled).toBe(true);
    expect(warning.getAttribute("aria-hidden")).toBe("true");
    expect(screen.getByTestId("sent").textContent).toBe("{}");

    fireEvent.click(part);
    expect(part.checked).toBe(true);
    expect(control.className).toContain("is-partial");
    expect(start.disabled).toBe(false);
    expect(start.max).toBe("28");
    expect(warning.getAttribute("aria-hidden")).toBe("false");
    expect(warning.textContent).toMatch(/acompte.*ne l’enregistre pas comme payé.*paiera de nouveau/);
    expect(screen.getByTestId("sent").textContent).toBe(JSON.stringify({ startDay: 1, endDay: 15 }));

    fireEvent.change(screen.getByLabelText("Jour de fin"), { target: { value: "" } });
    expect(screen.getByTestId("sent").textContent).toContain("Jour de fin");

    fireEvent.click(whole);
    expect(control.className).not.toContain("is-partial");
    expect(screen.getByTestId("sent").textContent).toBe("{}");
  });

  it("is hidden and never sent for non bank-transfer formats", () => {
    render(<Harness format="cnss-control" />);
    const control = screen.getByTestId("transfer-slice");
    expect(control.className).toContain("is-unavailable");
    expect(control.getAttribute("aria-hidden")).toBe("true");
    expect(transferSliceDays({ partial: true, start: "1", end: "15" }, "csv")).toEqual({});
    expect(transferSliceDays({ partial: true, start: "1", end: "15" }, "iso20022")).toEqual({ startDay: 1, endDay: 15 });
  });

  it("knows the length of the pay month", () => {
    expect(daysInPeriod("2026-02")).toBe(28);
    expect(daysInPeriod("2028-02")).toBe(29);
    expect(daysInPeriod("2026-12")).toBe(31);
  });
});
