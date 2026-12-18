import { describe, expect, it } from "vitest";
import { useState } from "react";
import { fireEvent, render, screen } from "@testing-library/react";
import {
  TransferSliceControl,
  WHOLE_MONTH,
  daysInPeriod,
  sliceDays,
  sliceSpan,
  spanEnd,
  spanStart,
  transferSliceDays,
  withEnd,
  withSpan,
  withStart,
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

  it("ties the end to the start for 15 or 7 days, free days otherwise, in place", () => {
    render(<Harness />);
    const sent = () => screen.getByTestId("sent").textContent;
    const span = screen.getByLabelText("Durée") as HTMLSelectElement;
    const start = screen.getByLabelText("Jour de début");
    const end = screen.getByLabelText("Jour de fin");
    // Reserved and disabled until « Partie du mois ».
    expect(span.disabled).toBe(true);
    fireEvent.click(screen.getByLabelText("Partie du mois"));
    expect(span.value).toBe("15"); // 1–15 by default
    expect(sent()).toBe(JSON.stringify({ startDay: 1, endDay: 15 }));
    // 15 days: the end follows the start; from the 16th it runs to the month end.
    fireEvent.change(start, { target: { value: "5" } });
    expect(sent()).toBe(JSON.stringify({ startDay: 5, endDay: 19 }));
    fireEvent.change(start, { target: { value: "16" } });
    expect(sent()).toBe(JSON.stringify({ startDay: 16, endDay: 28 }));
    // Typing the end moves the start back.
    fireEvent.change(end, { target: { value: "20" } });
    expect(sent()).toBe(JSON.stringify({ startDay: 6, endDay: 20 }));
    // 7 days from the current start, capped at the month end.
    fireEvent.change(span, { target: { value: "7" } });
    expect(sent()).toBe(JSON.stringify({ startDay: 6, endDay: 12 }));
    fireEvent.change(start, { target: { value: "25" } });
    expect(sent()).toBe(JSON.stringify({ startDay: 25, endDay: 28 }));
    // Free days: start and end are independent.
    fireEvent.change(span, { target: { value: "0" } });
    fireEvent.change(start, { target: { value: "3" } });
    fireEvent.change(end, { target: { value: "10" } });
    expect(sent()).toBe(JSON.stringify({ startDay: 3, endDay: 10 }));
    expect(screen.getByTestId("transfer-slice").querySelectorAll("option")).toHaveLength(3);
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
    // 22–31 is neither 15 nor 7 days: shown as free days.
    expect((screen.getByLabelText("Durée") as HTMLSelectElement).value).toBe("0");
    expect((screen.getByLabelText("Partie du mois") as HTMLInputElement).name).toBe("payslip-slice");
    expect(control.querySelector(".transfer-slice-warning")!.textContent).toBe("Bulletin partiel");
  });

  it("knows the length of the pay month", () => {
    expect(daysInPeriod("2026-02")).toBe(28);
    expect(daysInPeriod("2028-02")).toBe(29);
    expect(daysInPeriod("2026-12")).toBe(31);
  });

  it("ends the second quinzaine at the month end, February included", () => {
    expect(spanEnd(16, 15, 28)).toBe(28);
    expect(spanEnd(16, 15, 29)).toBe(29);
    expect(spanEnd(16, 15, 31)).toBe(31);
    expect(spanStart(28, 15, 28)).toBe(16);
    expect(spanStart(29, 15, 29)).toBe(16);
    expect(spanStart(15, 15, 28)).toBe(1);
    // Any other start keeps 15 days, clamped to the month.
    expect(spanEnd(14, 15, 28)).toBe(28);
    expect(spanEnd(3, 15, 31)).toBe(17);
    // Weeks: the fifth one is cut at the month end.
    expect(spanEnd(22, 7, 28)).toBe(28);
    expect(spanEnd(29, 7, 31)).toBe(31);
    expect(spanEnd(29, 7, 29)).toBe(29);
    expect(spanStart(3, 7, 31)).toBe(1);
    expect(spanStart(14, 7, 31)).toBe(8);
  });

  it("follows the start or the end typed, and leaves out-of-month values to the server", () => {
    const feb: TransferSlice = { partial: true, start: "1", end: "15", span: 15 };
    expect(withStart(feb, "16", 28)).toMatchObject({ start: "16", end: "28" });
    expect(withStart({ ...feb, span: 7 }, "8", 29)).toMatchObject({ start: "8", end: "14" });
    expect(withEnd({ ...feb, span: 7 }, "3", 31)).toMatchObject({ start: "1", end: "3" });
    expect(withEnd(feb, "29", 29)).toMatchObject({ start: "16", end: "29" });
    // Start after the last day: kept as typed, the end untouched, the server refuses it.
    const late = withStart(feb, "30", 28);
    expect(late).toMatchObject({ start: "30", end: "15" });
    expect(sliceDays(late)).toEqual({ startDay: 30, endDay: 15 });
    // Free days: nothing follows, an inverted range reaches the server check.
    const free = withStart(withSpan(feb, 0, 31), "16", 31);
    expect(free).toMatchObject({ span: 0, start: "16", end: "15" });
    expect(withEnd(free, "15", 31)).toMatchObject({ start: "16", end: "15" });
  });

  it("never turns an empty or unreadable day into the whole month", () => {
    const part: TransferSlice = { partial: true, start: "1", end: "15", span: 15 };
    const emptyStart = withStart(part, "", 31);
    expect(emptyStart).toMatchObject({ start: "", end: "15" });
    expect(sliceDays(emptyStart).error).toBeTruthy();
    const emptyEnd = withEnd(part, "", 31);
    expect(emptyEnd).toMatchObject({ start: "1", end: "" });
    expect(sliceDays(emptyEnd).error).toBeTruthy();
    expect(sliceDays({ ...part, start: "2.5" }).error).toBeTruthy();
    expect(sliceDays({ ...part, partial: false, start: "" })).toEqual({});
    // A new span with an empty (or out-of-month) start begins on the 1st.
    expect(withSpan({ ...part, start: "" }, 7, 31)).toMatchObject({ span: 7, start: "1", end: "7" });
    expect(withSpan({ ...part, start: "40" }, 15, 28)).toMatchObject({ start: "1", end: "15" });
    expect(withSpan({ ...part, start: "16" }, 15, 28)).toMatchObject({ start: "16", end: "28" });
  });

  it("reads the span from the days when none was chosen", () => {
    expect(sliceSpan({ partial: true, start: "1", end: "15" })).toBe(15);
    expect(sliceSpan({ partial: true, start: "8", end: "14" })).toBe(7);
    expect(sliceSpan({ partial: true, start: "16", end: "31" })).toBe(0);
    expect(sliceSpan({ partial: true, start: "", end: "" })).toBe(0);
  });
});
