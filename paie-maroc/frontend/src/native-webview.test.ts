// Guards for the desktop app's system webview (WKWebView on macOS, WebView2
// on Windows). jsdom and Playwright's Chromium accept browser APIs the
// native webviews refuse or handle differently, so these rules are checked
// on the source itself. See system-bridge.ts and pdf-render.ts.
import { readdirSync, readFileSync, statSync } from "node:fs";
import { join, relative } from "node:path";
import { afterEach, describe, expect, it, vi } from "vitest";
import { copyText, externalURL, openExternal, readClipboardText } from "./system-bridge";
import { keyToNavetteCode } from "./navette-grid";

const root = join(process.cwd(), "src");

function sources(dir = root): string[] {
  const out: string[] = [];
  for (const name of readdirSync(dir)) {
    const path = join(dir, name);
    if (statSync(path).isDirectory()) out.push(...sources(path));
    else if (/\.(ts|tsx)$/.test(name) && !/\.test\.(ts|tsx)$/.test(name) && name !== "test-setup.ts") out.push(path);
  }
  return out;
}

function offenders(pattern: RegExp, allowed: string[] = []): string[] {
  const hits: string[] = [];
  for (const file of sources()) {
    const rel = relative(root, file).split("\\").join("/"); // Windows paths use backslashes
    if (allowed.includes(rel)) continue;
    readFileSync(file, "utf8")
      .split("\n")
      .forEach((line, index) => {
        if (pattern.test(line) && !/^\s*(\/\/|\*)/.test(line)) hits.push(`${rel}:${index + 1}: ${line.trim()}`);
      });
  }
  return hits;
}

const WAILS_REFUSED = /[;|`$\\<>*{}[\]()~! \t\n\r]/;

describe("native webview rules", () => {
  it("never uses alert/confirm/prompt (silently no-op in WKWebView: Wails has no UI delegate for them)", () => {
    expect(offenders(/\bwindow\.(alert|confirm|prompt)\(|(^|[^.\w])(alert|prompt)\(/)).toEqual([]);
  });

  it("never uses window.print (does nothing in WKWebView; use the backend printing path)", () => {
    expect(offenders(/\bwindow\.print\(/)).toEqual([]);
  });

  it("opens external links only through openExternal (Wails drops URLs with ( ) ! * ~)", () => {
    expect(offenders(/\bBrowserOpenURL\(/, ["system-bridge.ts"])).toEqual([]);
  });

  it("reaches the clipboard through system-bridge (navigator.clipboard is the browser fallback only)", () => {
    // ribbon.tsx reads rich HTML with navigator.clipboard.read only when hasNativeClipboard() is false.
    expect(offenders(/navigator\.clipboard/, ["system-bridge.ts", "template-editor/ribbon.tsx"])).toEqual([]);
  });

  it("loads pdf.js only through pdf-render.ts, legacy build (the modern one needs built-ins older WebKit lacks)", () => {
    expect(offenders(/["']pdfjs-dist/, ["pdf-render.ts"])).toEqual([]);
    const loader = readFileSync(join(root, "pdf-render.ts"), "utf8");
    expect(loader).toContain('"pdfjs-dist/legacy/build/pdf.mjs"');
    expect(loader).toContain('"pdfjs-dist/legacy/build/pdf.worker.min.mjs?url"');
    expect(loader).not.toMatch(/["']pdfjs-dist["']/);
  });

  it("keeps <a download> to the browser-only branch of the signature page", () => {
    // WKWebView/WebView2 in Wails have no download handler: the desktop app saves through Go dialogs.
    expect(offenders(/\.download\s*=|\sdownload=\{?["']/, ["signature-page.tsx"])).toEqual([]);
  });
});

describe("externalURL / openExternal", () => {
  afterEach(() => {
    delete (window as unknown as { runtime?: unknown }).runtime;
  });

  it("encodes every character Wails BrowserOpenURL refuses", () => {
    const href = `mailto:a@b.ma?subject=${encodeURIComponent("Jeton (site) !")}&body=${encodeURIComponent("3 utilisation(s) * ~ 'x'")}`;
    const url = externalURL(href)!;
    expect(url).not.toMatch(WAILS_REFUSED);
    const parsed = new URL(url);
    expect(parsed.searchParams.get("subject")).toBe("Jeton (site) !");
    expect(parsed.searchParams.get("body")).toBe("3 utilisation(s) * ~ 'x'");
  });

  it("only lets http(s) and mailto through", () => {
    expect(externalURL("https://paie.radex.ma/licences-tiers")).toBe("https://paie.radex.ma/licences-tiers");
    for (const bad of ["javascript:alert(1)", "file:///etc/passwd", "data:text/html,x", "wails://wails/", "ftp://x.ma", "not a url", "https://"]) {
      expect(externalURL(bad), bad).toBeNull();
    }
  });

  it("hands the encoded URL to the Wails runtime", () => {
    const open = vi.fn();
    (window as unknown as { runtime: unknown }).runtime = { BrowserOpenURL: open };
    expect(openExternal("mailto:a@b.ma?body=utilisation(s)")).toBe(true);
    expect(open).toHaveBeenCalledWith("mailto:a@b.ma?body=utilisation%28s%29");
    expect(openExternal("javascript:alert(1)")).toBe(false);
    expect(open).toHaveBeenCalledTimes(1);
  });
});

describe("clipboard bridge", () => {
  const original = Object.getOwnPropertyDescriptor(navigator, "clipboard");
  afterEach(() => {
    delete (window as unknown as { runtime?: unknown }).runtime;
    if (original) Object.defineProperty(navigator, "clipboard", original);
    else delete (navigator as unknown as Record<string, unknown>).clipboard;
  });

  it("prefers the Wails runtime over navigator.clipboard in the desktop app", async () => {
    const ClipboardSetText = vi.fn(async () => true);
    const ClipboardGetText = vi.fn(async () => "P\tR");
    (window as unknown as { runtime: unknown }).runtime = { ClipboardSetText, ClipboardGetText };
    const writeText = vi.fn(async () => undefined);
    const readText = vi.fn(async () => "browser");
    Object.defineProperty(navigator, "clipboard", { value: { writeText, readText }, configurable: true });
    await expect(copyText("P\tR")).resolves.toBe(true);
    await expect(readClipboardText()).resolves.toBe("P\tR");
    expect(ClipboardSetText).toHaveBeenCalledWith("P\tR");
    expect(writeText).not.toHaveBeenCalled();
    expect(readText).not.toHaveBeenCalled();
  });

  it("falls back to navigator.clipboard in a browser", async () => {
    const readText = vi.fn(async () => "browser");
    Object.defineProperty(navigator, "clipboard", { value: { readText }, configurable: true });
    await expect(readClipboardText()).resolves.toBe("browser");
  });
});

describe("keyboard events without a key (WebView2)", () => {
  it("keyToNavetteCode ignores an undefined key instead of throwing", () => {
    expect(keyToNavetteCode(undefined)).toBeNull();
    expect(keyToNavetteCode("p")).toBe("P");
  });
});
