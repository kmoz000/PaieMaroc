import { readdirSync, readFileSync, statSync } from "node:fs";
import { join, relative } from "node:path";
import { afterEach, describe, expect, it, vi } from "vitest";
import { pickFile, pickFiles, pickedToFile, takeDroppedFiles } from "./file-pick";

const root = join(process.cwd(), "src");
function sources(dir = root): string[] {
  const out: string[] = [];
  for (const name of readdirSync(dir)) {
    const path = join(dir, name);
    if (statSync(path).isDirectory()) out.push(...sources(path));
    else if (/\.(ts|tsx)$/.test(name) && !/\.test\.(ts|tsx)$/.test(name)) out.push(path);
  }
  return out;
}

const PNG = "iVBORw0KGgo="; // 89 50 4E 47 0D 0A 1A 0A

function desktop(api: Record<string, unknown>) {
  (window as unknown as { go?: unknown }).go = { main: { App: api } };
}

afterEach(() => {
  delete (window as unknown as { go?: unknown }).go;
  vi.restoreAllMocks();
});

describe("file-pick", () => {
  it("no screen renders an <input type=file>: every picker asks file-pick (Go dialog in the app)", () => {
    // WKWebView hands a file input to Wails' runOpenPanel, which never answers
    // when the panel cannot open: the picker silently did nothing (0.5.34).
    const offenders = sources()
      .filter((path) => !path.endsWith("file-pick.ts"))
      .filter((path) => /type=["{]?["']?file["']?|type:\s*["']file["']|\.type\s*=\s*["']file["']/.test(readFileSync(path, "utf8")))
      .map((path) => relative(root, path));
    expect(offenders).toEqual([]);
  });

  it("desktop: Go opens the dialog and returns the files; cancel is an empty list", async () => {
    const PickFiles = vi
      .fn()
      .mockResolvedValueOnce([{ name: "logo.jpg", size: 8, mime: "image/png", content: PNG, tooLarge: false, head: "" }])
      .mockResolvedValueOnce([]);
    desktop({ PickFiles });
    const click = vi.spyOn(HTMLInputElement.prototype, "click");
    const file = await pickFile("image");
    expect(PickFiles).toHaveBeenCalledWith("image", false);
    expect(file?.name).toBe("logo.jpg");
    expect(file?.type).toBe("image/png");
    expect(file?.size).toBe(8);
    expect(await pickFile("image")).toBeNull();
    expect(click).not.toHaveBeenCalled();
  });

  it("desktop: several documents, and a dialog error reaches the caller", async () => {
    const PickFiles = vi
      .fn()
      .mockResolvedValueOnce([
        { name: "a.pdf", size: 5, mime: "application/pdf", content: btoa("%PDF-"), tooLarge: false, head: "" },
        { name: "b.png", size: 8, mime: "image/png", content: PNG, tooLarge: false, head: "" },
      ])
      .mockRejectedValueOnce(new Error("le sélecteur de fichiers n’a pas pu s’ouvrir"));
    desktop({ PickFiles });
    expect((await pickFiles("document", { multiple: true })).map((f) => f.name)).toEqual(["a.pdf", "b.png"]);
    expect(PickFiles).toHaveBeenCalledWith("document", true);
    await expect(pickFiles("document")).rejects.toThrow("sélecteur");
  });

  it("a file above Go's limit keeps its real size and first bytes for the caller's checks", () => {
    const file = pickedToFile({ name: "scan.png", size: 30 * 1024 * 1024, mime: "image/png", content: "", tooLarge: true, head: PNG });
    expect(file.size).toBe(30 * 1024 * 1024);
    expect(file.type).toBe("image/png");
  });

  it("refuses a file above the limit for screens without their own size check", async () => {
    const big = { name: "scan.jpg", size: 26 * 1024 * 1024, mime: "image/jpeg", content: "", tooLarge: true, head: "/9j/" };
    desktop({ PickFiles: vi.fn().mockResolvedValue([big]) });
    await expect(pickFile("photo")).rejects.toThrow(/scan\.jpg.*25 Mo/);
    // Screens with their own check (logo, documents) get the file and name it themselves.
    desktop({ PickFiles: vi.fn().mockResolvedValue([big]) });
    expect((await pickFile("image"))?.size).toBe(26 * 1024 * 1024);
  });

  it("desktop drops: files read by Go; the browser build has none", async () => {
    expect(await takeDroppedFiles("document", ["/a.pdf"])).toEqual([]);
    const TakeDroppedFiles = vi.fn().mockResolvedValue([{ name: "cin.png", size: 8, mime: "image/png", content: PNG, tooLarge: false, head: "" }]);
    desktop({ TakeDroppedFiles });
    expect((await takeDroppedFiles("document", ["/Users/x/cin.png"]))[0].name).toBe("cin.png");
    expect(TakeDroppedFiles).toHaveBeenCalledWith("document", ["/Users/x/cin.png"]);
  });

  it("browser: a detached input with the extensions first, multiple when asked", async () => {
    let seen: HTMLInputElement | null = null;
    vi.spyOn(HTMLInputElement.prototype, "click").mockImplementation(function (this: HTMLInputElement) {
      seen = this;
      Object.defineProperty(this, "files", { value: [new File(["x"], "a.pdf")] });
      this.dispatchEvent(new Event("change"));
    });
    const files = await pickFiles("document", { multiple: true });
    expect(files.map((f) => f.name)).toEqual(["a.pdf"]);
    expect(seen!.accept.startsWith(".pdf,")).toBe(true);
    expect(seen!.multiple).toBe(true);
    expect(seen!.isConnected).toBe(false);
  });
});
