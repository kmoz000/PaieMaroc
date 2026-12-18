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

  it("fills the days from a preset and recognises typed presets, in place", () => {
    render(<Harness />);
    const control = screen.getByTestId("transfer-slice");
    const preset = screen.getByLabelText("Préréglage") as HTMLSelectElement;
    // Reserved and disabled until « Partie du mois ».
    expect(preset.disabled).toBe(true);
    fireEvent.click(screen.getByLabelText("Partie du mois"));
    expect(preset.value).toBe("q1"); // 1–15 by default
    fireEvent.change(preset, { target: { value: "q2" } });
    expect(screen.getByTestId("sent").textContent).toBe(JSON.stringify({ startDay: 16, endDay: 28 }));
    fireEvent.change(preset, { target: { value: "w4" } });
    expect(screen.getByTestId("sent").textContent).toBe(JSON.stringify({ startDay: 22, endDay: 28 }));
    fireEvent.change(preset, { target: { value: "w2" } });
    expect(screen.getByTestId("sent").textContent).toBe(JSON.stringify({ startDay: 8, endDay: 14 }));
    // Free inputs stay: a typed range that is no preset shows « Personnalisé ».
    fireEvent.change(screen.getByLabelText("Jour de fin"), { target: { value: "12" } });
    expect(preset.value).toBe("");
    expect(screen.getByTestId("sent").textContent).toBe(JSON.stringify({ startDay: 8, endDay: 12 }));
    fireEvent.change(screen.getByLabelText("Jour de début"), { target: { value: "15" } });
    fireEvent.change(screen.getByLabelText("Jour de fin"), { target: { value: "21" } });
    expect(preset.value).toBe("w3");
    expect(control.querySelectorAll("option")).toHaveLength(7);
  });

  it("can be offered for another document (payslip) whatever the format", () => {
    render(
      <TransferSliceControl
        format=""
        available
        name="payslip-slice"
        title="Période du bulletin"
        warning="Bulletin partiel"
        period="2026-12"
        value={{ partial: true, start: "22", end: "31" }}
        onChange={() => undefined}
      />,
    );
    const control = screen.getByTestId("transfer-slice");
    expect(control.className).not.toContain("is-unavailable");
    expect(screen.getByText("Période du bulletin")).toBeTruthy();
    expect((screen.getByLabelText("Préréglage") as HTMLSelectElement).value).toBe("w4");
    expect((screen.getByLabelText("Partie du mois") as HTMLInputElement).name).toBe("payslip-slice");
    expect(control.querySelector(".transfer-slice-warning")!.textContent).toBe("Bulletin partiel");
  });

  it("knows the length of the pay month", () => {
    expect(daysInPeriod("2026-02")).toBe(28);
    expect(daysInPeriod("2028-02")).toBe(29);
    expect(daysInPeriod("2026-12")).toBe(31);
  });
});
