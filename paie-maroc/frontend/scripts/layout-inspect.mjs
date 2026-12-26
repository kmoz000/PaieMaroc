// In-page layout checks shared by layout-audit.mjs (browser demo) and the
// e2e layout spec (real backend: login, first-run wizard, template editor).
// `inspect` is serialised into the page with page.evaluate(inspect): it must
// stay self-contained (no closure over module scope).
export function inspect() {
  const PRINT = ".sage-payslip, .payslip-sheet, .tpl-body, .legal-document, .wd-root, .hf-shell, .tpl-page, .letterhead-preview, .pdf-page, canvas";
  // Layers that float over the page (lists, menus, calendars, bubbles, toasts):
  // they must sit wholly inside the window and every box that clips them.
  const FLOATING = "[role=listbox], [role=menu], [role=tooltip], .ds-select-list, .site-picker-list, .employee-picker-list, .pm-combo-list, .pm-calendar, .info-tip-bubble, .notice-panel, .banner.action-toast, .wd-pop, .palette";
  // Modal boxes: inside the window, header and actions always visible.
  const DIALOGS = ".dialog, .palette, .notice-panel, [role=dialog]:not(.pm-calendar):not(.wd-pop):not(.backdrop) > *:first-child";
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
  // The signed-in shell fills the window: only its own panes scroll.
  if (document.querySelector(".app-shell") && root.scrollHeight - root.clientHeight > 1) {
    // Name the box that makes the document taller: the deepest one past the
    // window bottom with no vertical scroller above it.
    let culprit = null;
    for (const el of document.body.querySelectorAll("*")) {
      const r = el.getBoundingClientRect();
      if (r.bottom <= H + 1 || r.height <= 1) continue;
      let inScroller = false;
      for (let a = el.parentElement; a && a !== document.body; a = a.parentElement) {
        const oy = getComputedStyle(a).overflowY;
        if (oy !== "visible") { inScroller = true; break; }
      }
      if (!inScroller && getComputedStyle(el).position !== "fixed") culprit = el;
    }
    issues.push({ kind: "page-vscroll", detail: `document${culprit ? ` (${describe(culprit, false)})` : ""} +${root.scrollHeight - root.clientHeight}px` });
  }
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
  // 3. Dialogs fit the window; their header and actions stay visible whether
  // the body is scrolled to the top or to the bottom (only the body scrolls).
  const inside = (r, b, slack = 1.5) => r.left >= b.left - slack && r.right <= b.right + slack && r.top >= b.top - slack && r.bottom <= b.bottom + slack;
  const where = (r) => `${Math.round(r.left)},${Math.round(r.top)}→${Math.round(r.right)},${Math.round(r.bottom)} in ${W}x${H}`;
  const dialogs = new Set();
  for (const d of document.querySelectorAll(DIALOGS)) {
    if (!visible(d) || dialogs.has(d)) continue;
    dialogs.add(d);
    const r = d.getBoundingClientRect();
    if (!inside(r, { left: 0, top: 0, right: W, bottom: H }, 1))
      issues.push({ kind: "dialog-overflow", detail: `${describe(d)} ${where(r)}` });
    const ends = [...d.querySelectorAll(":scope > .dialog-head, :scope > header, :scope > .dialog-actions, :scope > .dialog-foot, :scope > footer")].filter(visible);
    if (!ends.length) continue;
    // The element that scrolls the dialog's content (the dialog or one child).
    const scrollers = [d, ...d.querySelectorAll(":scope > *")].filter((el) => {
      const oy = getComputedStyle(el).overflowY;
      return (oy === "auto" || oy === "scroll") && el.scrollHeight - el.clientHeight > 1;
    });
    for (const sc of scrollers) {
      const saved = sc.scrollTop;
      for (const top of [0, sc.scrollHeight]) {
        sc.scrollTop = top;
        const box = d.getBoundingClientRect();
        const view = { left: Math.max(0, box.left), top: Math.max(0, box.top + d.clientTop), right: Math.min(W, box.right), bottom: Math.min(H, box.top + d.clientTop + d.clientHeight) };
        for (const end of ends) {
          if (sc !== d && sc.contains(end)) continue;
          if (!inside(end.getBoundingClientRect(), view)) issues.push({ kind: "dialog-scroll", detail: `${describe(end, false)} of ${describe(d, false)} scrolls away (${top ? "bottom" : "top"})` });
        }
      }
      sc.scrollTop = saved;
    }
  }
  // 3b. Floating layers wholly inside the window and every box that clips them.
  const floatSeen = new Set();
  for (const f of document.querySelectorAll(FLOATING)) {
    if (!visible(f) || f.parentElement?.closest(FLOATING) || dialogs.has(f)) continue;
    const pos = getComputedStyle(f).position;
    // A layer placed in the flow (an export result in its panel) scrolls with the page.
    if (pos !== "absolute" && pos !== "fixed") continue;
    const r = f.getBoundingClientRect();
    let bound = { left: 0, top: 0, right: W, bottom: H };
    // An absolute layer is clipped by its containing block and the boxes
    // above it; a fixed one only by the window.
    let a = pos === "fixed" ? null : pos === "absolute" ? f.offsetParent : f.parentElement;
    for (; a && a !== document.body && a !== document.documentElement; a = a.parentElement) {
      const s = getComputedStyle(a);
      if (s.overflowX !== "visible" || s.overflowY !== "visible") {
        const b = a.getBoundingClientRect();
        const inner = { left: b.left + a.clientLeft, top: b.top + a.clientTop, right: b.left + a.clientLeft + a.clientWidth, bottom: b.top + a.clientTop + a.clientHeight };
        if (s.overflowX !== "visible") bound = { ...bound, left: Math.max(bound.left, inner.left), right: Math.min(bound.right, inner.right) };
        if (s.overflowY !== "visible") bound = { ...bound, top: Math.max(bound.top, inner.top), bottom: Math.min(bound.bottom, inner.bottom) };
      }
      if (s.position === "fixed") break;
    }
    if (!inside(r, bound)) {
      const key = describe(f, false);
      if (floatSeen.has(key)) continue;
      floatSeen.add(key);
      issues.push({ kind: "floating-overflow", detail: `${key} ${where(r)}` });
    }
  }
  // 3c. Anything sticking out of the window sideways, or below it where
  // nothing scrolls (no horizontal scroller or clip above it: unreachable).
  const root2 = document.scrollingElement;
  const pageScrollsY = root2.scrollHeight - root2.clientHeight > 1 && getComputedStyle(document.body).overflowY !== "hidden";
  const offSeen = new Set();
  for (const el of document.body.querySelectorAll("*")) {
    const r = el.getBoundingClientRect();
    const outX = r.right > W + 1.5 || r.left < -1.5;
    const outY = r.bottom > H + 1.5 && r.top < H;
    if (!outX && !outY) continue;
    if (r.width <= 1 || r.height <= 1 || !visible(el) || el.closest(PRINT + ", .tour-spotlight, .boot-sequence")) continue;
    let clipX = false;
    let clipY = false;
    // Only the containing-block chain clips: none for a fixed box, from the
    // positioned ancestor up for an absolute one.
    const pos = getComputedStyle(el).position;
    let fixed = pos === "fixed";
    for (let a = fixed ? null : pos === "absolute" ? el.offsetParent : el.parentElement; a && a !== document.body; a = a.parentElement) {
      const s = getComputedStyle(a);
      if (s.overflowX !== "visible") clipX = true;
      if (s.overflowY !== "visible") clipY = true;
      if (s.position === "fixed") { fixed = true; break; }
    }
    const badX = outX && !clipX;
    const badY = outY && !clipY && (fixed || !pageScrollsY);
    if (!badX && !badY) continue;
    // Report the outermost offender only.
    if (el.parentElement && offSeen.has(el.parentElement)) { offSeen.add(el); continue; }
    offSeen.add(el);
    issues.push({ kind: "offscreen", detail: `${describe(el)} ${where(r)}` });
  }
  // 3d. Truncated text (ellipsis, line clamp) must carry its full value:
  // a title on it or an ancestor, an aria-label, or the shared hover title
  // (truncation-title.ts, checked by hovering the element).
  const cutSeen = new Set();
  for (const el of document.body.querySelectorAll("*")) {
    const s = getComputedStyle(el);
    const clamp = s.webkitLineClamp && s.webkitLineClamp !== "none";
    if (s.textOverflow !== "ellipsis" && !clamp) continue;
    if (!visible(el) || el.closest(PRINT) || !el.textContent.trim()) continue;
    const cut = el.scrollWidth - el.clientWidth > 1 || (clamp && el.scrollHeight - el.clientHeight > 1);
    if (!cut) continue;
    const full = () => el.closest("[title]")?.getAttribute("title") || el.getAttribute("aria-label") || el.closest("[aria-label]:is(button, a, [role=button], [role=tab], [role=option])")?.getAttribute("aria-label");
    if (!full()) el.dispatchEvent(new PointerEvent("pointerover", { bubbles: true }));
    if (full()) continue;
    const key = describe(el);
    if (cutSeen.has(key)) continue;
    cutSeen.add(key);
    issues.push({ kind: "truncated", detail: `${key} without its full value` });
  }
  // 3e. A table taller than the box that really scrolls it keeps its header
  // row in view: scroll that box to the middle of the table, the header must
  // still be inside the box's visible rect.
  for (const table of document.querySelectorAll("table")) {
    const th = table.querySelector("thead th");
    if (!th || !visible(table) || table.closest(PRINT + ", .navette-grid")) continue;
    let sc = table.parentElement;
    for (; sc && sc !== document.body; sc = sc.parentElement) {
      const oy = getComputedStyle(sc).overflowY;
      if ((oy === "auto" || oy === "scroll") && sc.scrollHeight - sc.clientHeight > 1) break;
    }
    if (!sc || sc === document.body) continue;
    const tb = table.getBoundingClientRect();
    if (tb.height <= sc.clientHeight + 1) continue;
    const saved = sc.scrollTop;
    const box = sc.getBoundingClientRect();
    sc.scrollTop = saved + (tb.top - box.top) + tb.height / 2;
    // Relative to the scroller itself (it may sit below the window's fold).
    const viewTop = sc.getBoundingClientRect().top + sc.clientTop;
    const viewBottom = viewTop + sc.clientHeight;
    const h = th.getBoundingClientRect();
    const t2 = table.getBoundingClientRect();
    // Only when the table still spans the view after scrolling (not scrolled past).
    if (t2.top < viewTop && t2.bottom > viewTop + h.height && (h.top < viewTop - 1.5 || h.bottom > viewBottom + 1.5))
      issues.push({ kind: "table-header", detail: `${describe(table, false)} header scrolls out of view` });
    sc.scrollTop = saved;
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


/** Window sizes (CSS px = window px at 100 %). `zoom` = OS display scaling
 * (Windows 125 % / 150 %): the CSS viewport shrinks and devicePixelRatio rises.
 * `css` = the same zoom applied as CSS `zoom` on the root (manual checks only).
 * main.go declares MinWidth 1120 / MinHeight 720; 1024x640 and 1100x700 are
 * audited too (a smaller screen, or a zoomed window, gives such viewports). */
export const SIZES = [
  { w: 1024, h: 640 },
  { w: 1100, h: 700 },
  { w: 1120, h: 720 },
  { w: 1280, h: 800 },
  { w: 1366, h: 768 },
  { w: 1440, h: 900 },
  { w: 1920, h: 1080 },
  { w: 1280, h: 800, zoom: 1.25 },
  { w: 1440, h: 900, zoom: 1.25 },
  { w: 1920, h: 1080, zoom: 1.5 },
  { w: 1440, h: 900, zoom: 1.5 },
];
// `{ css: 1.25 }` (CSS `zoom` on the root) is not in the gate: it scales every
// 100vh / vw box past the window (7 700 artefacts, none at the real zoom
// sizes above). WebView2 / WKWebView zoom shrinks the CSS viewport instead,
// which is what `zoom` emulates. Use it by hand: applySize(page, { w, h, css }).
export const sizeKey = (s) => `${s.w}x${s.h}${s.zoom ? `@${s.zoom}` : ""}${s.css ? `~css${s.css}` : ""}`;
/** Viewport for a window size: Windows display scaling / zoom shrinks the CSS viewport. */
export const viewportOf = (s) => ({ width: Math.round(s.w / (s.zoom || 1)), height: Math.round(s.h / (s.zoom || 1)) });
const cdp = new WeakMap();
/** Puts the page at a window size: viewport, devicePixelRatio (CDP) and CSS zoom. */
export async function applySize(page, s) {
  const vp = viewportOf(s);
  await page.setViewportSize(vp);
  if (s.zoom) {
    if (!cdp.has(page)) cdp.set(page, await page.context().newCDPSession(page));
    await cdp.get(page).send("Emulation.setDeviceMetricsOverride", { width: vp.width, height: vp.height, deviceScaleFactor: s.zoom, mobile: false });
  }
  await page.evaluate((z) => { document.documentElement.style.zoom = z ? String(z) : ""; }, s.css || 0);
}
/** Same element across sizes → one line: "<kind> <element>" without the measured px. */
export const issueId = (issue) => `${issue.kind} ${issue.detail.replace(/ (by|text cut) \d+px$| [\d.-]+,[\d.-]+→.*$| \+\d+px$/, "")}`;

/** Popover triggers in the top layer (the open dialog, else the page). */
const TRIGGERS = ".date-trigger, .ds-select-trigger, .site-picker-trigger, .info-tip-button, .pm-combo input, .employee-picker input";
/**
 * Opens the first, the last, the lowest and the inline-end-most popover
 * trigger of the current screen one at a time, runs `inspect` with each open
 * and closes it again. Returns the issues tagged with the trigger.
 */
export async function sweepPopovers(page) {
  const found = [];
  const picks = await page.evaluate((sel) => {
    const top = [...document.querySelectorAll(".backdrop .dialog, .palette")].pop() || document.querySelector(".workspace") || document.body;
    const list = [...top.querySelectorAll(sel)].filter((el) => {
      const r = el.getBoundingClientRect();
      return r.width > 1 && r.height > 1 && r.bottom > 0 && r.top < innerHeight && !el.disabled && !el.closest("[hidden], [inert], [aria-hidden=true]");
    });
    if (!list.length) return [];
    const rtl = document.documentElement.dir === "rtl";
    const by = (f) => list.reduce((a, b) => (f(b) > f(a) ? b : a));
    const picked = new Set([list[0], list[list.length - 1], by((e) => e.getBoundingClientRect().bottom), by((e) => (rtl ? -e.getBoundingClientRect().left : e.getBoundingClientRect().right))]);
    return [...picked].map((el) => { el.setAttribute("data-sweep", String(list.indexOf(el))); return list.indexOf(el); });
  }, TRIGGERS);
  for (const n of picks) {
    const t = page.locator(`[data-sweep="${n}"]`).first();
    const label = await t.evaluate((el) => `${el.tagName.toLowerCase()}.${String(el.className).split(/\s+/)[0]} «${(el.getAttribute("aria-label") || el.closest("label, .field")?.textContent || "").trim().slice(0, 24)}»`).catch(() => "?");
    try {
      await t.click({ timeout: 2000 });
    } catch {
      continue;
    }
    await page.waitForTimeout(150);
    // Kept only when still there 250 ms later: a layer caught while it is
    // being placed (hover of the next trigger, scroll into view) is not a defect.
    const keep = (list) => list.filter((issue) => ["floating-overflow", "offscreen", "clipped", "dialog-overflow"].includes(issue.kind));
    const first = keep(await page.evaluate(inspect));
    if (first.length) {
      await page.waitForTimeout(250);
      const again = new Set(keep(await page.evaluate(inspect)).map(issueId));
      for (const issue of first) if (again.has(issueId(issue))) found.push({ ...issue, detail: `${issue.detail} (open: ${label})` });
    }
    // Close: the trigger toggles; a text field's list closes on a click away.
    const still = await page.locator(".pm-calendar, .ds-select-list, .site-picker-list, .info-tip-bubble, .pm-combo-list, .employee-picker-list").count();
    if (still) {
      if (await t.evaluate((el) => el.tagName === "INPUT")) {
        // A neutral point of the top layer (never the backdrop: it closes the dialog).
        const pt = await page.evaluate(() => {
          const top = [...document.querySelectorAll(".backdrop .dialog, .palette")].pop() || document.querySelector(".workspace") || document.body;
          const r = top.getBoundingClientRect();
          return { x: r.left + 6, y: r.top + 6 };
        });
        await page.mouse.click(pt.x, pt.y);
      }
      else await t.click({ timeout: 2000 }).catch(() => {});
      await page.waitForTimeout(100);
    }
  }
  await page.evaluate(() => document.querySelectorAll("[data-sweep]").forEach((el) => el.removeAttribute("data-sweep")));
  return found;
}
