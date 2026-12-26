// Text cut by an ellipsis or a line clamp shows its full value on hover: on
// pointerover, the nearest truncating box (the target or up to 3 ancestors)
// gets a `title` with its full text when it is cut, and loses the title it
// got from here once it fits again. Explicit titles are never touched.
const AUTO = "data-auto-title";

function truncates(el: Element): boolean {
  const style = getComputedStyle(el);
  const clamp = style.getPropertyValue("-webkit-line-clamp");
  return style.textOverflow === "ellipsis" || (clamp !== "" && clamp !== "none");
}

function isCut(el: HTMLElement): boolean {
  return el.scrollWidth - el.clientWidth > 1 || el.scrollHeight - el.clientHeight > 1;
}

export function syncTruncationTitle(target: EventTarget | null): void {
  let el = target instanceof HTMLElement ? target : null;
  for (let depth = 0; el && depth < 4; depth++, el = el.parentElement) {
    if (!truncates(el)) continue;
    const auto = el.hasAttribute(AUTO);
    if (el.hasAttribute("title") && !auto) return;
    const text = (el.textContent ?? "").replace(/\s+/g, " ").trim();
    if (text && isCut(el)) {
      el.setAttribute("title", text);
      el.setAttribute(AUTO, "");
    } else if (auto) {
      el.removeAttribute("title");
      el.removeAttribute(AUTO);
    }
    return;
  }
}

export function installTruncationTitles(doc: Document = document): () => void {
  const onOver = (event: Event) => syncTruncationTitle(event.target);
  doc.addEventListener("pointerover", onOver, true);
  doc.addEventListener("focusin", onOver, true);
  return () => {
    doc.removeEventListener("pointerover", onOver, true);
    doc.removeEventListener("focusin", onOver, true);
  };
}
