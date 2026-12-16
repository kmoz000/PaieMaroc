import { renderHook } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { compareValues, useSortedRows, type SortState } from "./sortable-table";

describe("compareValues", () => {
  it("compares numbers numerically, not as strings", () => {
    expect(compareValues(9, 10, "asc")).toBeLessThan(0);
    expect(compareValues(10, 9, "asc")).toBeGreaterThan(0);
  });

  it("folds French accents and respects digit runs (locale-aware)", () => {
    expect(compareValues("élodie", "elodie", "asc")).toBe(0);
    expect(compareValues("Item 2", "Item 10", "asc")).toBeLessThan(0);
  });

  it("flips direction for descending", () => {
    expect(compareValues("a", "b", "desc")).toBeGreaterThan(0);
    expect(compareValues(1, 2, "desc")).toBeGreaterThan(0);
  });

  it("sorts empty values last, both directions", () => {
    expect(compareValues(null, 5, "asc")).toBeGreaterThan(0);
    expect(compareValues(null, 5, "desc")).toBeGreaterThan(0);
    expect(compareValues("", "x", "desc")).toBeGreaterThan(0);
    expect(compareValues(undefined, undefined, "asc")).toBe(0);
  });
});

describe("useSortedRows", () => {
  type Row = { id: number; name: string };
  const rows: Row[] = [
    { id: 1, name: "Zébulon" },
    { id: 2, name: "amandine" },
    { id: 3, name: "Amandine" },
  ];
  const accessors = { name: (r: Row) => r.name };

  it("returns the original array untouched while unsorted", () => {
    const unsorted: SortState = { key: null, dir: "asc" };
    const { result } = renderHook(() => useSortedRows(rows, unsorted, accessors));
    expect(result.current).toBe(rows);
  });

  it("sorts ascending and keeps equal keys in original order (stable)", () => {
    const sort: SortState = { key: "name", dir: "asc" };
    const { result } = renderHook(() => useSortedRows(rows, sort, accessors));
    expect(result.current.map((r) => r.id)).toEqual([2, 3, 1]);
  });

  it("sorts descending", () => {
    const sort: SortState = { key: "name", dir: "desc" };
    const { result } = renderHook(() => useSortedRows(rows, sort, accessors));
    expect(result.current[0].id).toBe(1);
  });
});
