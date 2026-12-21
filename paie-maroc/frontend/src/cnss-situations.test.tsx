import { beforeEach, describe, expect, it, vi } from "vitest";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";

const api = vi.hoisted(() => ({ SaveCNSSSituation: vi.fn() }));
vi.mock("../wailsjs/go/main/App", () => api);

import { CNSSSituations, situationCodes } from "./cnss-situations";

const lines = [
  { cnss: "168764720", name: "AMINE ALAOUI", reason: "salarié du préétabli absent de la paie", situation: "" },
  { cnss: "170000001", name: "SARA IDRISSI", reason: "salarié du préétabli absent de la paie", situation: "CS" },
];

beforeEach(() => vi.clearAllMocks());

/** The native select behind the design-system trigger. */
const nativeSelect = (label: string) =>
  screen.getAllByLabelText(label).find((element) => element.tagName === "SELECT") as HTMLSelectElement;

// Every préétabli employee without a line gets a situation selector (none by
// default), the Damancom warning counts those still without a code, a choice
// is saved for the period, and a refused save goes back and says why.
describe("CNSS situations of préétabli employees", () => {
  it("lists them, saves a choice and keeps the warning in step", async () => {
    api.SaveCNSSSituation.mockResolvedValue(undefined);
    render(<CNSSSituations period="2026-10" lines={lines} />);
    expect(screen.getByRole("alert")).toHaveTextContent("Fichier probablement refusé par Damancom : 1 salarié(s) du préétabli sans ligne");
    const amine = nativeSelect("Situation de AMINE ALAOUI");
    expect(amine.value).toBe("");
    expect([...amine.options].map((option) => option.value)).toEqual(["", ...situationCodes.map((item) => item.code)]);
    expect(nativeSelect("Situation de SARA IDRISSI").value).toBe("CS");

    fireEvent.change(amine, { target: { value: "SO" } });
    await waitFor(() => expect(api.SaveCNSSSituation).toHaveBeenCalledWith("2026-10", "168764720", "SO"));
    await waitFor(() => expect(screen.queryByRole("alert")).toBeNull());
    expect(screen.getByText("Situation enregistrée : régénérez le BDS pour l’appliquer.")).toBeInTheDocument();
  });

  it("reverts a refused choice and shows the reason", async () => {
    api.SaveCNSSSituation.mockRejectedValue(new Error("situation: code inconnu"));
    render(<CNSSSituations period="2026-10" lines={lines} />);
    const amine = nativeSelect("Situation de AMINE ALAOUI");
    fireEvent.change(amine, { target: { value: "SO" } });
    await waitFor(() => expect(screen.getByText(/code inconnu/)).toBeInTheDocument());
    expect((nativeSelect("Situation de AMINE ALAOUI")).value).toBe("");
    expect(screen.getByRole("alert")).toHaveTextContent("1 salarié(s)");
  });
});
