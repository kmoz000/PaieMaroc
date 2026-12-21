import { describe, expect, it, vi, beforeEach } from "vitest";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { CnssExportOptions, formatCentimes, parseMadToCentimes } from "./cnss-export-options";

const api = vi.hoisted(() => ({
  GetCNSSExportSettings: vi.fn(),
  SaveCNSSExportSettings: vi.fn(),
}));
vi.mock("../wailsjs/go/main/App", () => api);

const base = { forceFullMonth: false, smigFloor: false, smigMonthlyCentimes: 0, legalSmigMonthlyCentimes: 342_272 };

describe("parseMadToCentimes", () => {
  it("reads French and dotted amounts", () => {
    expect(parseMadToCentimes("3 422,72")).toBe(342_272);
    expect(parseMadToCentimes("3422.72 MAD")).toBe(342_272);
    expect(parseMadToCentimes("3500")).toBe(350_000);
  });
  it("refuses garbage, zero and three decimals", () => {
    for (const bad of ["abc", "0", "12,345", "-3000", ""]) expect(parseMadToCentimes(bad)).toBeNull();
  });
  it("formats centimes", () => {
    expect(formatCentimes(342_272).replace(/\s/g, " ")).toMatch(/3.422,72/);
  });
});

describe("CnssExportOptions", () => {
  beforeEach(() => {
    api.GetCNSSExportSettings.mockReset().mockResolvedValue(base);
    api.SaveCNSSExportSettings.mockReset().mockImplementation(async (next) => ({ ...next, legalSmigMonthlyCentimes: 342_272 }));
  });

  it("saves the « Plafonner à 26 jours » switch", async () => {
    render(<CnssExportOptions />);
    fireEvent.click(await screen.findByLabelText(/Plafonner à 26 jours/));
    await waitFor(() => expect(api.SaveCNSSExportSettings).toHaveBeenCalledWith(expect.objectContaining({ forceFullMonth: true })));
    expect(await screen.findByRole("status")).toHaveTextContent("Options enregistrées");
  });

  it("auto-saves a valid SMIG amount, never an invalid one", async () => {
    render(<CnssExportOptions />);
    const input = await screen.findByPlaceholderText(/3.422,72/);
    fireEvent.change(input, { target: { value: "abc" } });
    expect(screen.getByRole("alert")).toHaveTextContent("Montant invalide");
    expect(screen.queryByRole("button", { name: "Enregistrer" })).toBeNull();
    fireEvent.change(input, { target: { value: "3 500,00" } });
    await waitFor(() => expect(api.SaveCNSSExportSettings).toHaveBeenCalledWith(expect.objectContaining({ smigMonthlyCentimes: 350_000 })));
    expect(api.SaveCNSSExportSettings).toHaveBeenCalledTimes(1);
    expect(await screen.findByRole("status")).toHaveTextContent("Options enregistrées");
  });

  it("debounces quick changes, one save in flight, the latest value wins", async () => {
    let release: () => void = () => undefined;
    api.SaveCNSSExportSettings.mockImplementationOnce(
      (next) => new Promise((resolve) => (release = () => resolve({ ...next, legalSmigMonthlyCentimes: 342_272 }))),
    );
    render(<CnssExportOptions />);
    const input = await screen.findByPlaceholderText(/3.422,72/);
    fireEvent.change(input, { target: { value: "3 600" } });
    fireEvent.change(input, { target: { value: "3 700" } });
    await waitFor(() => expect(api.SaveCNSSExportSettings).toHaveBeenCalledTimes(1));
    expect(api.SaveCNSSExportSettings).toHaveBeenLastCalledWith(expect.objectContaining({ smigMonthlyCentimes: 370_000 }));
    fireEvent.change(input, { target: { value: "3 800" } }); // while the first save is in flight
    await new Promise((resolve) => setTimeout(resolve, 600));
    expect(api.SaveCNSSExportSettings).toHaveBeenCalledTimes(1);
    release();
    await waitFor(() => expect(api.SaveCNSSExportSettings).toHaveBeenCalledTimes(2));
    expect(api.SaveCNSSExportSettings).toHaveBeenLastCalledWith(expect.objectContaining({ smigMonthlyCentimes: 380_000 }));
    await waitFor(() => expect(input).toHaveValue("3 800"));
  });

  it("saves the legal SMIG (back to the default) like any other value", async () => {
    api.GetCNSSExportSettings.mockResolvedValue({ ...base, smigMonthlyCentimes: 350_000 });
    render(<CnssExportOptions />);
    fireEvent.click(await screen.findByRole("button", { name: /SMIG légal/i }));
    await waitFor(() => expect(api.SaveCNSSExportSettings).toHaveBeenCalledWith(expect.objectContaining({ smigMonthlyCentimes: 0 })));
  });

  it("shows a backend refusal without losing the form", async () => {
    api.SaveCNSSExportSettings.mockRejectedValueOnce(new Error("smigMonthlyCentimes: montant anormalement bas par rapport au SMIG légal"));
    render(<CnssExportOptions />);
    const input = await screen.findByPlaceholderText(/3.422,72/);
    fireEvent.change(input, { target: { value: "1000" } });
    expect(await screen.findByRole("alert")).toHaveTextContent("montant anormalement bas");
    expect(input).toHaveValue("1000");
  });

  it("stays hidden when the settings cannot be read", async () => {
    api.GetCNSSExportSettings.mockRejectedValueOnce(new Error("accès restreint"));
    const { container } = render(<CnssExportOptions />);
    await waitFor(() => expect(api.GetCNSSExportSettings).toHaveBeenCalled());
    expect(container).toBeEmptyDOMElement();
  });
});
