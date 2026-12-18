import { useCallback, useState } from "react";
import type { ReactNode } from "react";

/**
 * One small, reusable click-to-sort primitive for the app's data tables.
 *
 * - `useSort()` holds the active column + direction (unsorted until a header
 *   is clicked; clicking the active column toggles ascending/descending).
 * - `useSortedRows()` returns a stably-sorted copy of the rows for the active
 *   column, or the original array untouched while unsorted.
 * - `<SortableTh>` is a header cell with a keyboard-accessible button and a
 *   small ▲/▼ indicator; non-data columns keep a plain `<th>`.
 *
 * Accessors must return RAW comparable values (centimes, minutes, ISO date or
 * period strings, timestamps) — never formatted/localised text. ISO dates and
 * `AAAA-MM` periods sort correctly as strings. Empty values sort last.
 */

export type SortDir = "asc" | "desc";
/** `key` is null while unsorted (original row order is preserved). */
export type SortState = { key: string | null; dir: SortDir };
export type SortValue = string | number | null | undefined;
export type Accessor<T> = (row: T) => SortValue;

/** One shared French collator (accents folded, digit runs compared numerically). */
const collator = new Intl.Collator("fr", { numeric: true, sensitivity: "base" });

/**
 * Compare two column values. Numbers compare numerically; everything else via
 * French locale collation (accents folded, digit runs compared numerically).
 * Empty values (null/undefined/"") always sort last, both directions.
 */
export function compareValues(a: SortValue, b: SortValue, dir: SortDir): number {
  const aEmpty = a === null || a === undefined || a === "";
  const bEmpty = b === null || b === undefined || b === "";
  if (aEmpty && bEmpty) return 0;
  if (aEmpty) return 1;
  if (bEmpty) return -1;
  let cmp: number;
  if (typeof a === "number" && typeof b === "number") {
    cmp = a < b ? -1 : a > b ? 1 : 0;
  } else {
    cmp = collator.compare(String(a), String(b));
  }
  return dir === "asc" ? cmp : -cmp;
}

/** Sort state + a toggle: new column → ascending; same column → flip direction. */
export function useSort(): { sort: SortState; onSort: (key: string) => void } {
  const [sort, setSort] = useState<SortState>({ key: null, dir: "asc" });
  const onSort = useCallback((key: string) => {
    setSort((cur) => (cur.key === key ? { key, dir: cur.dir === "asc" ? "desc" : "asc" } : { key, dir: "asc" }));
  }, []);
  return { sort, onSort };
}

/** Stable sort of `rows` for the active column; the input array while unsorted. */
export function useSortedRows<T>(rows: T[], sort: SortState, accessors: Record<string, Accessor<T>>): T[] {
  if (!sort.key) return rows;
  const accessor = accessors[sort.key];
  if (!accessor) return rows;
  const dir = sort.dir;
  // Each key computed once per row (not twice per comparison): 2,000 rows = 2,000
  // accessor calls instead of ~44,000. Same comparator, same stable order.
  return rows
    .map((row, i) => ({ row, i, key: accessor(row) }))
    .sort((x, y) => {
      const c = compareValues(x.key, y.key, dir);
      return c !== 0 ? c : x.i - y.i;
    })
    .map((d) => d.row);
}

/** Sortable header cell. `after` holds non-clickable siblings (e.g. rule tips). */
export function SortableTh({
  sortKey,
  sort,
  onSort,
  children,
  className,
  title,
  after,
}: {
  sortKey: string;
  sort: SortState;
  onSort: (key: string) => void;
  children: ReactNode;
  className?: string;
  title?: string;
  after?: ReactNode;
}) {
  const active = sort.key === sortKey;
  const ariaSort = active ? (sort.dir === "asc" ? "ascending" : "descending") : "none";
  return (
    <th className={className} aria-sort={ariaSort}>
      <button type="button" className="th-sort" onClick={() => onSort(sortKey)} title={title}>
        <span>{children}</span>
        <span className="th-sort-ind" aria-hidden="true">{active ? (sort.dir === "asc" ? "▲" : "▼") : ""}</span>
      </button>
      {after}
    </th>
  );
}
