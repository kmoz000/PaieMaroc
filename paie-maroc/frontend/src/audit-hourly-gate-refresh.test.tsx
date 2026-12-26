import { act, render } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";

const api = vi.hoisted(() => ({ HourlyPayStatus: vi.fn() }));
vi.mock("../wailsjs/go/main/App", async (importOriginal) => ({ ...(await importOriginal<object>()), ...api }));

import { refreshHourlyGate, useHourlyGate } from "./hourly-gate";

function Probe() {
  useHourlyGate();
  return null;
}

// A fiche opened while only the model-v4 gate (daily pay, prime d'ancienneté,
// « Aucun ») is blocked asks for a member reread too (HourlyPayStatus(true)).
describe("hourly gate on fiche open", () => {
  afterEach(() => {
    delete (window as unknown as { go?: unknown }).go;
    vi.clearAllMocks();
  });
  it("rereads members when only the daily gate is blocked", async () => {
    (window as unknown as { go?: unknown }).go = {};
    api.HourlyPayStatus.mockResolvedValue({ blocked: false, postes: [], dailyBlocked: true, dailyPostes: ["Agadir"] });
    await refreshHourlyGate();
    api.HourlyPayStatus.mockClear();
    render(<Probe />);
    await act(async () => {
      await Promise.resolve();
    });
    expect(api.HourlyPayStatus).toHaveBeenCalledWith(true);
    api.HourlyPayStatus.mockResolvedValue({ blocked: false, postes: [] });
    await refreshHourlyGate();
  });
});
