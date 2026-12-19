import { useCallback, useEffect, useLayoutEffect, useState } from "react";
import { flushSync } from "react-dom";
import type { ReactElement, ReactNode } from "react";

/** Rows kept in the DOM around the visible window (each side). */
export const NAVETTE_OVERSCAN = 12;
/** Most extra rows mounted ahead of a fast scroll (see `lead`). */
export const MAX_LEAD_ROWS = 60;
/** Tables with more data rows than this are virtualised; smaller ones render every row. */
export const VIRTUAL_ROW_THRESHOLD = 200;

/**
 * Visible row window of a virtualised grid: [start, end) row indexes for a
 * body scrolled by `scrollTop` (header excluded) in a viewport `height` px tall.
 * `lead` is the last scroll step in px (positive = down): as many extra rows
 * are mounted on that side, so a fast scroll that runs ahead of the main
 * thread (WKWebView scrolls on its own thread) still lands on rendered rows.
 */
export function navetteWindow(count: number, rowHeight: number, scrollTop: number, height: number, overscan = NAVETTE_OVERSCAN, lead = 0) {
  if (count <= 0 || rowHeight <= 0) return { start: 0, end: 0 };
  const first = Math.floor(Math.max(scrollTop, 0) / rowHeight);
  const visible = Math.ceil(Math.max(height, rowHeight) / rowHeight) + 1;
  const ahead = Math.min(Math.ceil(Math.abs(lead) / rowHeight), MAX_LEAD_ROWS);
  const start = Math.max(0, first - overscan - (lead < 0 ? ahead : 0));
  const end = Math.min(count, first + visible + overscan + (lead > 0 ? ahead : 0));
  return { start, end: Math.max(end, Math.min(count, start + 1)) };
}

type VirtualOptions = { estimate?: number; threshold?: number; overscan?: number };

/**
 * Row window for a table inside a scroll box. Attach `ref` to the scroll box;
 * below `threshold` rows every row is rendered (start 0, end count).
 */
export function useVirtualRows(count: number, { estimate = 48, threshold = VIRTUAL_ROW_THRESHOLD, overscan = NAVETTE_OVERSCAN }: VirtualOptions = {}) {
  const virtual = count > threshold;
  const [el, setEl] = useState<HTMLElement | null>(null);
  const [viewport, setViewport] = useState({ top: 0, height: 600, lead: 0 });
  const [rowHeight, setRowHeight] = useState(estimate);

  const read = useCallback(() => {
    if (!el) return;
    // The scroll box is position:relative while virtualised, so offsetTop is
    // the table's position inside its content (rows start below the thead).
    const table = el.querySelector("table");
    const offset = table ? table.offsetTop + (table.tHead?.offsetHeight ?? 0) : 0;
    const top = Math.max(el.scrollTop - offset, 0);
    const height = el.clientHeight;
    setViewport((v) => (v.top === top && v.height === height ? v : { top, height, lead: top - v.top }));
  }, [el]);
  // Scroll commits the new window before the frame is painted (a deferred
  // update left a blank band under the header while scrolling fast).
  const onScroll = useCallback(() => flushSync(read), [read]);

  useEffect(() => {
    if (!el || !virtual) return;
    read();
    el.addEventListener("scroll", onScroll, { passive: true });
    const observer = typeof ResizeObserver === "undefined" ? null : new ResizeObserver(read);
    observer?.observe(el);
    return () => {
      el.removeEventListener("scroll", onScroll);
      observer?.disconnect();
    };
  }, [el, virtual, read, onScroll]);

  // Filtering can shrink the content (and clamp scrollTop) without a scroll event.
  useLayoutEffect(() => {
    if (virtual) read();
  }, [count, virtual, read]);

  // Measured when the rows change, not after every scroll render (each read
  // forced a second layout per frame).
  useEffect(() => {
    if (!virtual || !el) return;
    const first = el.querySelector("tbody tr[aria-rowindex]");
    const measured = first?.getBoundingClientRect().height;
    if (measured && Math.abs(measured - rowHeight) > 0.5) setRowHeight(measured);
  }, [virtual, el, count, rowHeight]);

  if (!virtual) return { ref: setEl, virtual, start: 0, end: count, padTop: 0, padBottom: 0 };
  // Clamp so a filter that shrinks the list while scrolled deep still shows its tail.
  const top = Math.min(viewport.top, Math.max(0, count * rowHeight - viewport.height));
  const { start, end } = navetteWindow(count, rowHeight, top, viewport.height, overscan, viewport.lead);
  return { ref: setEl, virtual, start, end, padTop: start * rowHeight, padBottom: (count - end) * rowHeight };
}

/** Placeholder row standing in for rows outside the window; never a data row. */
export function VirtualSpacer({ height, colSpan }: { height: number; colSpan: number }) {
  if (height <= 0) return null;
  return (
    <tr className="virtual-spacer" aria-hidden="true">
      <td colSpan={colSpan} style={{ height, padding: 0, border: 0 }} />
    </tr>
  );
}

type VirtualTableProps = {
  count: number;
  colSpan: number;
  head: ReactNode;
  /** Render data row `index`; spread `rowProps` (aria-rowindex) on the <tr>. */
  renderRow: (index: number, rowProps: { "aria-rowindex": number }) => ReactElement;
  scrollClassName?: string;
  tableClassName?: string;
  /** Optional wrapper inside the scroll box around before/table/after. */
  innerClassName?: string;
  before?: ReactNode;
  after?: ReactNode;
  estimate?: number;
  threshold?: number;
};

/**
 * Table in a scroll box that only mounts the visible rows once it holds more
 * than `threshold` rows. The table always carries the full row count in
 * `data-total-rows` / `aria-rowcount`; each data row has `aria-rowindex`.
 */
export function VirtualTable({
  count,
  colSpan,
  head,
  renderRow,
  scrollClassName = "table-scroll",
  tableClassName,
  innerClassName,
  before,
  after,
  estimate,
  threshold,
}: VirtualTableProps) {
  const win = useVirtualRows(count, { estimate, threshold });
  const rows: ReactElement[] = [];
  for (let i = win.start; i < win.end; i++) rows.push(renderRow(i, { "aria-rowindex": i + 1 }));
  const table = (
    <table className={tableClassName} aria-rowcount={count} data-total-rows={count}>
      {head}
      <tbody>
        <VirtualSpacer height={win.padTop} colSpan={colSpan} />
        {rows}
        <VirtualSpacer height={win.padBottom} colSpan={colSpan} />
      </tbody>
    </table>
  );
  const body = (
    <>
      {before}
      {table}
      {after}
    </>
  );
  const scrollClass = win.virtual
    ? `${scrollClassName}${/\btall\b/.test(scrollClassName) ? "" : " tall"} virtual-scroll`
    : scrollClassName;
  return (
    <div className={scrollClass} ref={win.ref}>
      {innerClassName ? <div className={innerClassName}>{body}</div> : body}
    </div>
  );
}
