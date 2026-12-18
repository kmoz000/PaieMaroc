import { describe, expect, it } from "vitest";
import { printerDisplayName } from "./printer-name";

describe("printerDisplayName", () => {
  it("turns a mangled IP queue name into the address", () => {
    expect(printerDisplayName("_192_168_1_133")).toBe("192.168.1.133");
    expect(printerDisplayName("10_0_0_5")).toBe("10.0.0.5");
  });
  it("strips leading underscores and spaces the rest", () => {
    expect(printerDisplayName("_HP_LaserJet_Pro_M428")).toBe("HP LaserJet Pro M428");
  });
  it("keeps a readable name unchanged", () => {
    expect(printerDisplayName("Brother HL-L2350DW")).toBe("Brother HL-L2350DW");
    expect(printerDisplayName("___")).toBe("___");
  });
});
