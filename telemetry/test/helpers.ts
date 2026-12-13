import { SELF } from "cloudflare:test";

export const OPERATOR = "test-operator-token-0123456789abcdef";
export const app = { version: "1.4.2", os: "windows", arch: "amd64", build: "10.0.22631", installType: "nsis" };
export const today = () => new Date().toISOString().slice(0, 10);
export const uuid = () => crypto.randomUUID();

let ipCounter = 0;
/** A distinct documentation IP per call unless one is given, so the per-IP limit stays out of the way. */
export function post(path: string, body: unknown, opts: { ip?: string; raw?: string; type?: string } = {}) {
  ipCounter++;
  return SELF.fetch(`https://paie-telemetry.radex.ma${path}`, {
    method: "POST",
    headers: { "content-type": opts.type ?? "application/json", "cf-connecting-ip": opts.ip ?? `198.51.100.${ipCounter % 250}` },
    body: opts.raw ?? JSON.stringify(body),
  });
}

export function events(overrides: Record<string, unknown> = {}) {
  return {
    schema: 1,
    installId: uuid(),
    app,
    day: today(),
    sessions: 3,
    sizes: { employees: "10-49", sites: "1-9", users: "1-9" },
    usage: [{ feature: "page:payroll", count: 12 }, { feature: "page:employees", count: 4 }],
    timings: [{ metric: "payroll_calc", p50: 120, p95: 480, n: 9 }],
    ...overrides,
  };
}

export function report(overrides: Record<string, unknown> = {}) {
  return {
    schema: 1,
    installId: uuid(),
    app,
    kind: "go_panic",
    manual: false,
    occurredAt: new Date().toISOString(),
    component: "main.startup",
    errorType: "runtime.Error",
    message: "index out of range [3] with length 3",
    stack: "goroutine 1 [running]:\nmain.(*App).CalculatePayroll(0xc000123, {0x1, 0x2})\n\t/Users/karim/src/paie-maroc/app.go:362 +0x1d",
    frames: ["main.(*App).CalculatePayroll", "main.main"],
    ...overrides,
  };
}

export function operator(method: string, path: string, body?: unknown, token = OPERATOR) {
  return SELF.fetch(`https://paie-telemetry.radex.ma${path}`, {
    method,
    headers: { authorization: `Bearer ${token}`, accept: "application/json", "content-type": "application/json" },
    body: body === undefined ? undefined : JSON.stringify(body),
  });
}
