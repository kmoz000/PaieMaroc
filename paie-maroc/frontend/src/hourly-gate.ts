import { useEffect, useState } from "react";
import { HourlyPayStatus } from "../wailsjs/go/main/App";

/**
 * Whether « Payé à l'heure » may be chosen (app_hourly_gate.go): blocked while
 * a poste of the sync group runs a version that does not know hourly pay.
 */
export type HourlyGate = {
  blocked: boolean;
  postes: string[];
  unread?: boolean;
  /** Daily pay and the prime d'ancienneté off wait for these postes (model v4, app_daily_gate.go). */
  dailyBlocked?: boolean;
  dailyPostes?: string[];
};

export const OPEN_HOURLY_GATE: HourlyGate = { blocked: false, postes: [] };

let demoGate: HourlyGate = OPEN_HOURLY_GATE;

/** Browser demo only (never in a sync group): lets a screenshot show the blocked state. */
export function setDemoHourlyGate(gate: HourlyGate) {
  demoGate = gate;
}

const isNative = () => Boolean((window as unknown as { go?: unknown }).go);

/**
 * Reads the gate (a local read); an unreadable status leaves it open (the
 * server still refuses). fromFiche: a fiche just opened; while blocked, the
 * poste rereads the group's member list from the relay (throttled there).
 */
export async function loadHourlyGate(fromFiche = false): Promise<HourlyGate> {
  if (!isNative()) return demoGate;
  try {
    const status = (await HourlyPayStatus(fromFiche)) as unknown as HourlyGate;
    return {
      blocked: Boolean(status.blocked),
      postes: status.postes ?? [],
      unread: status.unread,
      dailyBlocked: Boolean(status.dailyBlocked),
      dailyPostes: status.dailyPostes ?? [],
    };
  } catch {
    return OPEN_HOURLY_GATE;
  }
}

let cached: HourlyGate = OPEN_HOURLY_GATE;
let inFlight: Promise<HourlyGate> | null = null;
const listeners = new Set<(gate: HourlyGate) => void>();

/** Refreshes the shared gate (one request in flight). */
export function refreshHourlyGate(fromFiche = false): Promise<HourlyGate> {
  inFlight ??= loadHourlyGate(fromFiche).then((gate) => {
    cached = gate;
    inFlight = null;
    listeners.forEach((listener) => listener(gate));
    return gate;
  });
  return inFlight;
}

/**
 * The gate for a fiche, read when the app starts and every minute
 * (useHourlyGatePolling), so the fiche opens with it known (no line appearing
 * after the open). Opening a fiche while blocked asks for a member reread.
 */
export function useHourlyGate(): HourlyGate {
  const [gate, setGate] = useState(cached);
  useEffect(() => {
    listeners.add(setGate);
    if (cached.blocked || cached.dailyBlocked) void refreshHourlyGate(true);
    return () => {
      listeners.delete(setGate);
    };
  }, []);
  return gate;
}

/** Keeps the shared gate fresh while signed in (local read, every 60 s, no relay request). */
export function useHourlyGatePolling(active: boolean) {
  useEffect(() => {
    if (!active) return;
    void refreshHourlyGate();
    const timer = window.setInterval(() => void refreshHourlyGate(), 60_000);
    return () => window.clearInterval(timer);
  }, [active]);
}
