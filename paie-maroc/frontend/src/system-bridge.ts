// One door to the operating system for the clipboard and external links.
//
// The desktop app runs in the system webview (WKWebView on macOS, WebView2 on
// Windows), where the browser APIs the tests exercise behave differently:
// - navigator.clipboard.readText()/read() shows a native « Coller » callout
//   in WKWebView (a second click) and can be refused; writeText() needs a
//   transient user activation. The Wails runtime (ClipboardGetText/SetText)
//   talks to NSPasteboard / the Win32 clipboard directly, so it comes first;
//   navigator.clipboard is only the browser (demo/tests) fallback.
// - Wails v2.15 BrowserOpenURL (internal/frontend/utils/urlValidator.go)
//   silently drops any URL containing ; | ` $ \ < > * { } [ ] ( ) ~ ! or a
//   space. encodeURIComponent leaves ! ' ( ) * ~ as they are, so an e-mail
//   whose body has « (s) » never opened. openExternal percent-encodes them
//   and only lets http(s) and mailto through.
// native-webview.test.ts keeps every caller on these helpers.

type WailsRuntime = {
  ClipboardSetText?: (text: string) => Promise<boolean>;
  ClipboardGetText?: () => Promise<string>;
  BrowserOpenURL?: (url: string) => void;
};

function wailsRuntime(): WailsRuntime | undefined {
  return typeof window !== "undefined" ? (window as unknown as { runtime?: WailsRuntime }).runtime : undefined;
}

/** Copies text to the system clipboard; false when every route failed. */
export async function copyText(text: string): Promise<boolean> {
  const runtime = wailsRuntime();
  if (runtime?.ClipboardSetText) {
    try {
      if (await runtime.ClipboardSetText(text)) return true;
    } catch {
      // fall through to the browser routes
    }
  }
  try {
    if (typeof navigator !== "undefined" && navigator.clipboard?.writeText) {
      await navigator.clipboard.writeText(text);
      return true;
    }
  } catch {
    // fall through to the textarea fallback
  }
  if (typeof document === "undefined" || !document.body) return false;
  const area = document.createElement("textarea");
  area.value = text;
  area.setAttribute("readonly", "");
  area.setAttribute("aria-hidden", "true");
  area.style.position = "fixed";
  area.style.top = "-1000px";
  area.style.opacity = "0";
  document.body.appendChild(area);
  try {
    area.select();
    return typeof document.execCommand === "function" && document.execCommand("copy");
  } catch {
    return false;
  } finally {
    area.value = "";
    area.remove();
  }
}

/** True inside the desktop app (Wails runtime present). */
export function hasNativeClipboard(): boolean {
  return Boolean(wailsRuntime()?.ClipboardGetText);
}

/** Reads plain text from the system clipboard; throws when it is refused. */
export async function readClipboardText(): Promise<string> {
  const runtime = wailsRuntime();
  if (runtime?.ClipboardGetText) return (await runtime.ClipboardGetText()) ?? "";
  if (typeof navigator !== "undefined" && navigator.clipboard?.readText) return navigator.clipboard.readText();
  throw new Error("clipboard unavailable");
}

const EXTERNAL_SCHEMES = new Set(["http:", "https:", "mailto:"]);
// Characters the Wails URL validator refuses that may legally appear,
// unencoded, in a URL. A space is always encoded first.
const WAILS_REFUSED: Record<string, string> = { "!": "%21", "'": "%27", "(": "%28", ")": "%29", "*": "%2A", "~": "%7E", " ": "%20" };

/** The URL as BrowserOpenURL accepts it, or null when it is not an allowed external link. */
export function externalURL(href: string): string | null {
  const value = href.trim();
  let parsed: URL;
  try {
    parsed = new URL(value);
  } catch {
    return null;
  }
  if (!EXTERNAL_SCHEMES.has(parsed.protocol)) return null;
  if (parsed.protocol !== "mailto:" && !parsed.hostname) return null;
  const encoded = value.replace(/[!'()*~ ]/g, (c) => WAILS_REFUSED[c]);
  // Anything still refused (control characters, ; | ` $ \ < > { } [ ]) is
  // percent-encoded the standard way.
  const safe = encoded.replace(/[;|`$\\<>{}[\]\u0000-\u001f\u007f]/g, (c) => encodeURIComponent(c));
  return safe;
}

/** Opens an http(s)/mailto link with the system (browser, mail app). False when refused. */
export function openExternal(href: string): boolean {
  const url = externalURL(href);
  if (!url) return false;
  const runtime = wailsRuntime();
  if (runtime?.BrowserOpenURL) {
    runtime.BrowserOpenURL(url);
    return true;
  }
  if (url.startsWith("mailto:")) window.location.href = url;
  else window.open(url, "_blank", "noopener");
  return true;
}
