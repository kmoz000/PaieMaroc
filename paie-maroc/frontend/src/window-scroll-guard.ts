// The window frame (.desktop-window) must never scroll: focus or
// scrollIntoView on a box deep in a page could scroll it and push the title
// bar and top bar out of the window. CSS uses overflow: clip; older WebKit
// (before Safari 16) only has hidden, which stays scrollable, so any scroll
// of the frame is put back at 0 here.
export function installWindowScrollGuard(doc: Document = document): () => void {
  const onScroll = (event: Event) => {
    const target = event.target;
    if (!(target instanceof HTMLElement) || !target.classList.contains("desktop-window")) return;
    if (target.scrollTop !== 0) target.scrollTop = 0;
    if (target.scrollLeft !== 0) target.scrollLeft = 0;
  };
  doc.addEventListener("scroll", onScroll, true);
  return () => doc.removeEventListener("scroll", onScroll, true);
}
