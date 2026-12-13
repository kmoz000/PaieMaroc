// Interface side of the opt-in diagnostics. Errors and counters go to the Go
// backend (ReportFrontendError / TrackFeature / TrackTiming), which scrubs,
// writes the local crash log and sends only what the administrator allowed:
// this module never talks to the network itself.
import { ReportFrontendError, TrackFeature, TrackTiming } from "../wailsjs/go/main/App";
import { EventsOn } from "../wailsjs/runtime/runtime";
import { REDACTED, reduceStack, safeJSErrorType, safeMessage } from "./telemetry-allowlist";

export type FrontendErrorKind = "js_error" | "react_render" | "updater";

const isNative = () => Boolean((window as unknown as { go?: unknown }).go);
const MAX_PER_SESSION = 20;
const seen = new Set<string>();

function describe(error: unknown): { errorType: string; message: string; stack: string } {
  if (error instanceof Error) {
    let stack = error.stack ?? "";
    // V8 starts the stack with « Name: message »: never parse the message as frames.
    const header = error.message ? `${error.name}: ${error.message}` : error.name;
    if (header && stack.startsWith(header)) stack = stack.slice(header.length);
    else if (error.message && stack.includes(error.message)) stack = stack.split(error.message).join("");
    return { errorType: safeJSErrorType(error.name || "Error"), message: safeMessage(error.message), stack };
  }
  if (typeof error === "string") return { errorType: "string", message: safeMessage(error), stack: "" };
  return { errorType: safeJSErrorType(typeof error), message: REDACTED, stack: "" };
}

/**
 * Records an interface error once per session (same kind + type + message +
 * top frame). Only the error type, reduced stack frames and an allowlisted
 * message (else « [texte retiré] ») are passed on: see telemetry-allowlist.ts.
 */
export function reportError(kind: FrontendErrorKind, error: unknown, component = "frontend", extraStack = ""): void {
  if (!isNative()) return;
  const info = describe(error);
  const stack = reduceStack([info.stack, extraStack].filter(Boolean).join("\n"));
  const key = `${kind}|${info.errorType}|${info.message}|${stack.split("\n")[0] ?? ""}`;
  if (seen.has(key) || seen.size >= MAX_PER_SESSION) return;
  seen.add(key);
  void ReportFrontendError({ kind, component, ...info, stack } as never).catch(() => {});
}

/** Counts a page or feature use; the backend drops it unless usage statistics are on. */
export function trackFeature(name: string): void {
  if (isNative()) void TrackFeature(name).catch(() => {});
}

/** Records a duration measured in the interface. */
export function trackTiming(metric: string, milliseconds: number): void {
  if (isNative()) void TrackTiming(metric, milliseconds).catch(() => {});
}

type UpdateStatusLike = { state?: string; error?: string; errorCode?: string; rolledBackFrom?: string; rollbackCode?: string };

/** Reports an updater failure or an automatic rollback (once each), by code only. */
export function reportUpdaterStatus(status: UpdateStatusLike): void {
  if (status.state === "error" && status.error) reportError("updater", new UpdaterError(safeMessage("", status.errorCode || "UPDATE_FAILED")), "updater");
  if (status.rolledBackFrom) reportError("updater", new UpdaterError(safeMessage("", "UPDATE_ROLLBACK", status.rollbackCode ?? "")), "updater");
}

class UpdaterError extends Error {
  constructor(message: string) {
    super(message);
    this.name = "UpdaterError";
  }
}

/** window.onerror, unhandled rejections and updater failures. Returns an uninstaller. */
export function installErrorReporting(): () => void {
  const onError = (event: ErrorEvent) => reportError("js_error", event.error ?? event.message, "window");
  const onRejection = (event: PromiseRejectionEvent) => {
    // Rejected backend calls are user-facing errors (already shown), not crashes.
    if (typeof event.reason === "string") return;
    reportError("js_error", event.reason, "promise");
  };
  window.addEventListener("error", onError);
  window.addEventListener("unhandledrejection", onRejection);
  let offUpdates = () => {};
  if (isNative()) {
    try {
      offUpdates = EventsOn("update:status", (status: UpdateStatusLike) => reportUpdaterStatus(status));
    } catch {
      // runtime not ready: updater failures are then only in the updater panel
    }
  }
  return () => {
    window.removeEventListener("error", onError);
    window.removeEventListener("unhandledrejection", onRejection);
    offUpdates();
  };
}

/** Test hook: forget the per-session de-duplication. */
export function resetErrorReporting(): void {
  seen.clear();
}
