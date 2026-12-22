// In-page layout checks shared by layout-audit.mjs (browser demo) and the
// e2e layout spec (real backend: login, first-run wizard, template editor).
// `inspect` is serialised into the page with page.evaluate(inspect): it must
// stay self-contained (no closure over module scope).
export function inspect() {
  const PRINT = ".sage-payslip, .payslip-sheet, .tpl-body, .legal-document, .wd-root, .hf-shell, .tpl-page, .letterhead-preview, .pdf-page, canvas";
  const visible = (el) => {
    if (!el.isConnected || el.closest(".visually-hidden, [aria-hidden='true'], [hidden], [inert]")) return false;
    const s = getComputedStyle(el);
    if (s.visibility === "hidden" || s.display === "none" || Number(s.opacity) === 0) return false;
    const r = el.getBoundingClientRect();
    return r.width > 1 && r.height > 1;
  };
  const describe = (el, withText = true) => {
    const cls = typeof el.className === "string" && el.className.trim() ? "." + el.className.trim().split(/\s+/).slice(0, 2).join(".") : "";
    const text = !withText ? "" : (el.getAttribute("aria-label") || el.textContent || el.getAttribute("placeholder") || "").trim().replace(/\s+/g, " ").slice(0, 28);
    const host = el.closest("[role=dialog], .dialog, section.panel, aside, header, main");
    const hostCls = host && typeof host.className === "string" ? host.className.trim().split(/\s+/)[0] : host?.tagName.toLowerCase() ?? "";
    return `${el.tagName.toLowerCase()}${cls}${text ? ` «${text}»` : ""}${hostCls ? ` in ${hostCls}` : ""}`;
  };
  const W = innerWidth;
  const H = innerHeight;
  const issues = [];
  // 1. Horizontal page scroll: the document, the shell or the workspace.
  const root = document.scrollingElement;
  if (root.scrollWidth - root.clientWidth > 1) issues.push({ kind: "page-hscroll", detail: `document +${root.scrollWidth - root.clientWidth}px` });
  for (const el of document.querySelectorAll(".app-shell, .workspace, .workspace > *, main")) {
    if (!visible(el)) continue;
    const over = el.scrollWidth - el.clientWidth;
    if (over > 1) issues.push({ kind: "page-hscroll", detail: `${describe(el)} +${over}px` });
  }
  // Tables fit from the minimum window (1120 CSS px) up; below that (zoomed
  // Windows displays) they may scroll sideways under the sticky actions column.
  if (W >= 1120)
    for (const el of document.querySelectorAll(".table-scroll")) {
      if (!visible(el) || el.closest(".navette-grid, .livre-table, .sage-payslip")) continue;
      const over = el.scrollWidth - el.clientWidth;
      if (over > 1) issues.push({ kind: "table-hscroll", detail: `${describe(el, false)} +${over}px` });
    }
  // 2. Clipped controls.
  // Visible rect of an element's clipping ancestors. Horizontally every
  // non-visible overflow clips (sideways scrolling to reach a control is a
  // defect); vertically only hidden/clip does, since a vertical scroller (or
  // the window when nothing scrolls) just needs the user to scroll.
  const clipRect = (el) => {
    let rect = { left: 0, top: -Infinity, right: W, bottom: Infinity };
    let scrollsY = false;
    for (let a = el.parentElement; a && a !== document.documentElement; a = a.parentElement) {
      const s = getComputedStyle(a);
      const ox = s.overflowX;
      const oy = s.overflowY;
      if (ox !== "visible" || oy !== "visible") {
        const r = a.getBoundingClientRect();
        const inner = { left: r.left + a.clientLeft, top: r.top + a.clientTop, right: r.left + a.clientLeft + a.clientWidth, bottom: r.top + a.clientTop + a.clientHeight };
        if (ox !== "visible") rect = { ...rect, left: Math.max(rect.left, inner.left), right: Math.min(rect.right, inner.right) };
        // Above the nearest vertical scroller, clips no longer matter
        // vertically: the content scrolls under them.
        if (!scrollsY && (oy === "hidden" || oy === "clip")) rect = { ...rect, top: Math.max(rect.top, inner.top), bottom: Math.min(rect.bottom, inner.bottom) };
        else if (oy !== "visible" && oy !== "hidden" && oy !== "clip") scrollsY = true;
      }
      if (s.position === "fixed") break;
    }
    if (!scrollsY) rect = { ...rect, top: Math.max(rect.top, 0), bottom: Math.min(rect.bottom, H) };
    return rect;
  };
  const controls = document.querySelectorAll("button, a[href], input:not([type=hidden]), select, textarea, [role=tab], [role=button], .badge");
  const seen = new Set();
  for (const el of controls) {
    if (!visible(el) || el.closest(".tour-spotlight, .boot-sequence")) continue;
    if (el.matches("input[type=checkbox], input[type=radio]") && el.closest("label")) continue;
    const r = el.getBoundingClientRect();
    const c = clipRect(el);
    const dx = Math.max(c.left - r.left, r.right - c.right);
    const dy = Math.max(c.top - r.top, r.bottom - c.bottom);
    // Fully scrolled out of view (vertical lists, virtual rows) is not clipping.
    if (r.bottom <= c.top || r.top >= c.bottom) continue;
    if (dx > 1.5 || dy > 1.5) {
      const key = describe(el);
      if (seen.has(key)) continue;
      seen.add(key);
      issues.push({ kind: "clipped", detail: `${key} ${dx > 1.5 ? "sideways" : "vertically"} by ${Math.round(Math.max(dx, dy))}px` });
    }
  }
  // Controls sticking out of their panel / card / fieldset when nothing clips
  // them (the box just overflows visibly, e.g. a wide table widening a grid
  // column past its panel). Every box ancestor is compared (a fieldset widens
  // with its content, so its panel is the one that shows the spill), up to the
  // first ancestor that clips or scrolls sideways (the clipped check owns it).
  // Floating lists (select, combobox, date picker) overlap boxes on purpose.
  const BOX = "section.panel, .panel, fieldset, .card, .dialog, [role=dialog] > *:first-child";
  const FLOATING = "[role=listbox], [role=menu], [role=tooltip], .ds-select-list, .popover";
  const spilled = new Set();
  for (const el of document.querySelectorAll("button, input:not([type=hidden]), select, textarea, table, fieldset, .control-shell")) {
    if (!visible(el) || el.closest(".tour-spotlight, .boot-sequence, " + FLOATING + ", " + PRINT)) continue;
    const r = el.getBoundingClientRect();
    for (let box = el.parentElement; box && box !== document.body; box = box.parentElement) {
      const ox = getComputedStyle(box).overflowX;
      if (box.matches(BOX) && ox === "visible" && visible(box)) {
        const b = box.getBoundingClientRect();
        const over = Math.max(b.left + box.clientLeft - r.left, r.right - (b.left + box.clientLeft + box.clientWidth));
        if (over > 1.5) {
          const key = `${describe(el)} outside ${describe(box, false)}`;
          if (!spilled.has(key)) {
            spilled.add(key);
            issues.push({ kind: "overflow-box", detail: `${key} by ${Math.round(over)}px` });
          }
          break;
        }
      }
      if (ox !== "visible" || getComputedStyle(box).position === "fixed") break;
    }
  }
  // Text cut inside its own box (no ellipsis on purpose).
  for (const el of document.querySelectorAll("button, .badge, th, label, .control-label, h1, h2, h3")) {
    if (!visible(el)) continue;
    const s = getComputedStyle(el);
    if (s.textOverflow === "ellipsis" || s.overflowX === "visible") continue;
    if (el.scrollWidth - el.clientWidth > 2) issues.push({ kind: "clipped", detail: `${describe(el)} text cut ${el.scrollWidth - el.clientWidth}px` });
  }
  // 3. Dialogs fit the window.
  for (const d of document.querySelectorAll(".dialog, [role=dialog] > *:first-child, .cmdk, .notice-panel")) {
    if (!visible(d)) continue;
    const r = d.getBoundingClientRect();
    if (r.left < -1 || r.right > W + 1 || r.top < -1 || r.bottom > H + 1)
      issues.push({ kind: "dialog-overflow", detail: `${describe(d)} ${Math.round(r.left)},${Math.round(r.top)}→${Math.round(r.right)},${Math.round(r.bottom)} in ${W}x${H}` });
  }
  // 4. Text below 12 px (interface only).
  const small = new Map();
  const walker = document.createTreeWalker(document.body, NodeFilter.SHOW_TEXT);
  while (walker.nextNode()) {
    const node = walker.currentNode;
    const el = node.parentElement;
    if (!el || !node.textContent.trim() || el.closest(PRINT) || !visible(el)) continue;
    const size = parseFloat(getComputedStyle(el).fontSize);
    if (size < 11.95) {
      const key = `${describe(el, false)} ${size}px`;
      small.set(key, (small.get(key) || 0) + 1);
    }
  }
  for (const [key] of small) issues.push({ kind: "small-text", detail: key });
  return issues;
}


/** Window sizes (CSS px = window px at 100 %); zoom cases shrink the CSS viewport. */
export const SIZES = [
  { w: 1120, h: 700 },
  { w: 1280, h: 720 },
  { w: 1366, h: 768 },
  { w: 1366, h: 700 },
  { w: 1440, h: 900 },
  { w: 1920, h: 1080 },
  { w: 1366, h: 768, zoom: 1.25 },
  { w: 1920, h: 1080, zoom: 1.5 },
  { w: 1440, h: 900, zoom: 1.5 },
];
export const sizeKey = (s) => `${s.w}x${s.h}${s.zoom ? `@${s.zoom}` : ""}`;
/** Viewport for a window size: Windows display scaling / zoom shrinks the CSS viewport. */
export const viewportOf = (s) => ({ width: Math.round(s.w / (s.zoom || 1)), height: Math.round(s.h / (s.zoom || 1)) });
/** Same element across sizes → one line: "<kind> <element>" without the measured px. */
export const issueId = (issue) => `${issue.kind} ${issue.detail.replace(/ (by|text cut) \d+px$| [\d.-]+,[\d.-]+→.*$| \+\d+px$/, "")}`;
