import { describe, expect, it } from "vitest";
import { REDACTED, safeErrorType, safeMessage } from "../src/allowlist";

// User-typed data no scrubber can recognise (lowercase name), plus the
// payroll identifiers the old scrubber targeted.
const CANARIES = [
  "karim.benali",
  "karim.benali@atlas.ma",
  "BE152487",
  "1234567890",
  "011780000012345678901234",
  "12 345,67 MAD",
  "le salarié a refusé la prime de fin d'année",
];

describe("crash message allowlist", () => {
  it("never lets free text through", () => {
    for (const canary of CANARIES) {
      for (const text of [canary, `pq: duplicate key ${canary}`, `index out of range [3] ${canary}`, `PG_START_FAILED ${canary}`]) {
        const out = safeMessage(text);
        expect(out).not.toContain(canary);
        expect(out).not.toMatch(/karim|benali|atlas|BE152487|\d{6,}|345|MAD|salarié|prime|année/i);
      }
    }
    expect(safeMessage("karim.benali")).toBe(REDACTED);
    expect(safeMessage("UPDATE_FAILED · karim.benali")).toBe(REDACTED);
    expect(safeMessage("SQLSTATE BENAL")).toBe(REDACTED);
  });

  it("keeps app-generated codes, runtime classes and SQLSTATE codes only", () => {
    expect(safeMessage("PG_INITDB_FAILED · SQLSTATE 57P03")).toBe("PG_INITDB_FAILED · SQLSTATE 57P03");
    expect(safeMessage("runtime error: index out of range [3] with length 3")).toBe("runtime error: index out of range");
    expect(safeMessage(`ERROR: duplicate key value violates "karim.benali" (SQLSTATE 23505)`)).toBe("SQLSTATE 23505");
    expect(safeMessage("Cannot read properties of undefined (reading 'karim')")).toBe("Cannot read properties of undefined");
    expect(safeMessage("UPDATE_ROLLBACK · UPDATE_ROLLBACK_NO_DATABASE")).toBe("UPDATE_ROLLBACK · UPDATE_ROLLBACK_NO_DATABASE");
  });

  it("accepts only type-name shaped error types", () => {
    expect(safeErrorType("*fs.PathError")).toBe("*fs.PathError");
    expect(safeErrorType("fatal error")).toBe("fatal error");
    expect(safeErrorType("karim benali")).toBe(REDACTED);
    expect(safeErrorType("a@b.ma")).toBe(REDACTED);
  });
});

describe("interface error types", () => {
  it("accept only JavaScript error names", async () => {
    const { safeErrorTypeFor } = await import("../src/allowlist");
    expect(safeErrorTypeFor("js_error", "karim.benali")).toBe(REDACTED);
    expect(safeErrorTypeFor("react_render", "TypeError")).toBe("TypeError");
    expect(safeErrorTypeFor("go_panic", "runtime.boundsError")).toBe("runtime.boundsError");
  });
});
