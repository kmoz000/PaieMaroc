import { describe, expect, it } from "vitest";
import { loadAllPages } from "./period-employees";

describe("loadAllPages", () => {
  it("follows cursors past the 200-row page cap", async () => {
    const rows = Array.from({ length: 450 }, (_, i) => `E${i}`);
    const calls: string[] = [];
    const all = await loadAllPages(async (cursor) => {
      calls.push(cursor);
      const start = cursor ? Number(cursor) : 0;
      const items = rows.slice(start, start + 200);
      const next = start + 200 < rows.length ? String(start + 200) : "";
      return { items, nextCursor: next };
    });
    expect(all).toHaveLength(450);
    expect(calls).toEqual(["", "200", "400"]);
  });

  it("tolerates null items and a stuck cursor", async () => {
    const all = await loadAllPages(async () => ({ items: null, nextCursor: "" }));
    expect(all).toEqual([]);
    let n = 0;
    const stuck = await loadAllPages(async () => ({ items: [n++], nextCursor: "same" }));
    expect(stuck).toEqual([0, 1]);
  });
});
