// Title-bar double-click (maximise / restore, "fit screen").
//
// The Wails runtime starts the native window drag on the FIRST mousedown in a
// `--wails-draggable: drag` area (Windows and macOS). The native drag loop
// swallows the mouse-up, so the second click is counted as a new first click
// and `dblclick` never reaches the page. Wails only defers the drag to the
// first mouse move on Linux; this turns the same flag on everywhere: a click
// without movement stays a click, so a double-click maximises, and pressing
// then moving still drags the window.

type WailsFlags = { deferDragToMouseMove?: boolean };

/** Sets the Wails runtime flag; a no-op outside the desktop app. */
export function enableTitleBarDoubleClick(win: Window = window): void {
  const flags = (win as unknown as { wails?: { flags?: WailsFlags } }).wails?.flags;
  if (flags) flags.deferDragToMouseMove = true;
}
