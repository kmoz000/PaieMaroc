// One way to ask the user for files, in the desktop app and in the browser.
//
// Desktop (Wails, window.go present): Go opens the OS dialog with extension
// filters (App.PickFiles: NSOpenPanel on macOS, the common item dialog on
// Windows), reads the chosen files and returns them; dropped files come the
// same way (App.TakeDroppedFiles). The app never renders an
// <input type="file"> there: WKWebView hands such an input to Wails'
// runOpenPanel, which never answers when the panel cannot open (the picker
// silently does nothing, or the app aborts), and WebView2 filters on the
// registry's MIME types (image-file.ts).
//
// Browser (demo, tests): a detached <input type="file"> with the same
// extensions, clicked within the user's gesture.
//
// Either way the caller gets File objects and keeps its own checks (bytes,
// size) and messages. A file above the Go limit arrives with its real size and
// only its first bytes, so the caller's size check names it.
import { IMAGE_ACCEPT, IMAGE_ACCEPT_SVG } from "./image-file";
import { t } from "./i18n";

export type PickKind = "image" | "image-svg" | "photo" | "document" | "docx" | "sign-document";

/** Extensions first (Windows filters on them), then MIME types. Twin of app_filepick.go pickKinds. */
export const PICK_ACCEPT: Record<PickKind, string> = {
  image: IMAGE_ACCEPT,
  "image-svg": IMAGE_ACCEPT_SVG,
  photo: `${IMAGE_ACCEPT},.webp,.gif,.bmp,image/webp,image/gif,image/bmp`,
  document: ".pdf,.jpg,.jpeg,.jpe,.jfif,.png,.heic,.heif,application/pdf,image/jpeg,image/png,image/heic,image/heif",
  docx: ".docx,application/vnd.openxmlformats-officedocument.wordprocessingml.document",
  "sign-document": `.pdf,.docx,${IMAGE_ACCEPT},.webp,.gif,.bmp,application/pdf,image/webp,image/gif,image/bmp`,
};

/**
 * Ceiling of the kinds whose screens have no size check of their own (twin of
 * app_filepick.go maxBytes): above it Go sends only the first bytes, so the
 * file is refused here with a message instead of reaching a parser cut short.
 */
const UNCHECKED_LIMIT_MB: Partial<Record<PickKind, number>> = { photo: 25, docx: 25, "sign-document": 50 };

function checkSize(kind: PickKind, files: File[]): File[] {
  const mb = UNCHECKED_LIMIT_MB[kind];
  const big = mb ? files.find((file) => file.size > mb * 1024 * 1024) : undefined;
  if (big) throw new Error(t("pick.tooLarge", { name: big.name, max: String(mb) }));
  return files;
}

type PickedFile = { name: string; size: number; mime: string; content: string; tooLarge: boolean; head: string };
type PickBindings = {
  PickFiles: (kind: string, multiple: boolean) => Promise<PickedFile[] | null>;
  TakeDroppedFiles: (kind: string, dropped: string[]) => Promise<PickedFile[] | null>;
};

/** True inside the desktop app (Wails bindings present). */
export function isDesktopApp(): boolean {
  return typeof window !== "undefined" && Boolean((window as unknown as { go?: { main?: { App?: unknown } } }).go?.main?.App);
}

function bindings(): PickBindings {
  return (window as unknown as { go: { main: { App: PickBindings } } }).go.main.App;
}

function base64Bytes(text: string): Uint8Array<ArrayBuffer> {
  const binary = atob(text);
  const out = new Uint8Array(binary.length);
  for (let i = 0; i < binary.length; i++) out[i] = binary.charCodeAt(i);
  return out;
}

/** The File the window would have got from an <input type="file">. */
export function pickedToFile(picked: PickedFile): File {
  const bytes = base64Bytes(picked.tooLarge ? picked.head : picked.content);
  const file = new File([bytes], picked.name || "fichier", { type: picked.mime || "" });
  // Only the first bytes were read: keep the real size for the caller's limit check.
  if (picked.tooLarge) Object.defineProperty(file, "size", { value: picked.size });
  return file;
}

/**
 * Asks for files of one kind. Resolves [] on cancel; rejects with the
 * server's (translatable) error when the dialog could not open or a file could
 * not be read.
 */
export async function pickFiles(kind: PickKind, options: { multiple?: boolean } = {}): Promise<File[]> {
  const multiple = Boolean(options.multiple);
  if (isDesktopApp()) {
    const picked = (await bindings().PickFiles(kind, multiple)) ?? [];
    return checkSize(kind, picked.map(pickedToFile));
  }
  return checkSize(kind, await browserPick(PICK_ACCEPT[kind], multiple));
}

/** The first file of pickFiles, or null on cancel. */
export async function pickFile(kind: PickKind): Promise<File | null> {
  return (await pickFiles(kind))[0] ?? null;
}

/**
 * Desktop: the files just dropped on the window, read by Go. `dropped` are
 * the paths Wails' OnFileDrop callback received; Go serves them only if they
 * are the drop it recorded itself.
 */
export async function takeDroppedFiles(kind: PickKind, dropped: string[]): Promise<File[]> {
  if (!isDesktopApp() || dropped.length === 0) return [];
  const picked = (await bindings().TakeDroppedFiles(kind, dropped)) ?? [];
  return picked.map(pickedToFile);
}

/** Browser only: a detached file input, clicked inside the caller's gesture. */
function browserPick(accept: string, multiple: boolean): Promise<File[]> {
  return new Promise((resolve) => {
    const input = document.createElement("input");
    input.type = "file";
    input.accept = accept;
    input.multiple = multiple;
    let done = false;
    const finish = (files: File[]) => {
      if (done) return;
      done = true;
      resolve(files);
    };
    input.addEventListener("change", () => finish(Array.from(input.files ?? [])));
    input.addEventListener("cancel", () => finish([]));
    input.click();
  });
}
