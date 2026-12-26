import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { EmployeeDocuments, documentKind, formatSize, MAX_DOCUMENT_BYTES, type EmployeeDocument } from "./employee-documents";
import type { Employee } from "./employee-validation";
import { resetLocaleForTests } from "./i18n";

const api = vi.hoisted(() => ({
  ListEmployeeDocuments: vi.fn(),
  UploadEmployeeDocument: vi.fn(),
  GetEmployeeDocument: vi.fn(),
  RenameEmployeeDocument: vi.fn(),
  DeleteEmployeeDocument: vi.fn(),
  SaveEmployeeDocumentFile: vi.fn(),
}));
vi.mock("../wailsjs/go/main/App", () => api);
// Desktop pickers and drops go through Go (file-pick.ts, Wails OnFileDrop).
const picks: File[][] = [];
const drops: File[][] = [];
let desktop = true;
let dropCallback: ((x: number, y: number, paths: string[]) => void) | null = null;
vi.mock("./file-pick", async (original) => ({
  ...(await original<typeof import("./file-pick")>()),
  isDesktopApp: () => desktop,
  pickFiles: vi.fn(async () => picks.shift() ?? []),
  takeDroppedFiles: vi.fn(async () => drops.shift() ?? []),
}));
vi.mock("../wailsjs/runtime/runtime", () => ({
  OnFileDrop: vi.fn((callback: (x: number, y: number, paths: string[]) => void) => {
    dropCallback = callback;
  }),
  OnFileDropOff: vi.fn(() => {
    dropCallback = null;
  }),
}));
/** « Ajouter un document » answered with files (Go's dialog in the app). */
const add = (files: File[]) => {
  picks.push(files);
  fireEvent.click(document.querySelector(".edocs-button")!);
};
/** Files dropped on the window, handed over by Go (Wails OnFileDrop). */
const dropOnWindow = (files: File[]) => {
  drops.push(files);
  dropCallback?.(10, 10, files.map((f) => `/dropped/${f.name}`));
};

const confirm = vi.hoisted(() => vi.fn());
vi.mock("./ui-dialogs", () => ({ confirmDialog: confirm }));

const employee = { id: "EMP-0007", firstName: "Salma", lastName: "Tazi" } as Employee;

const stored: EmployeeDocument = {
  id: "doc-1",
  employeeId: "EMP-0007",
  fileName: "contrat.pdf",
  mime: "application/pdf",
  size: 2.5 * 1024 * 1024,
  sha256: "a".repeat(64),
  label: "Contrat CDI",
  uploadedAt: "2026-12-20 09:30:00",
  uploadedBy: "Admin RH",
};

const PDF = [0x25, 0x50, 0x44, 0x46, 0x2d, 0x31, 0x2e, 0x37];
const PNG = [0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a];
const GIF = [0x47, 0x49, 0x46, 0x38, 0x39, 0x61];
const file = (name: string, bytes: number[], size?: number) => {
  const f = new File([new Uint8Array([...bytes, 1, 2, 3])], name, { type: "" }); // Windows: empty type
  if (size !== undefined) Object.defineProperty(f, "size", { value: size });
  return f;
};

beforeEach(() => {
  resetLocaleForTests("fr");
  (window as unknown as { go?: unknown }).go = {};
  Object.values(api).forEach((fn) => fn.mockReset());
  confirm.mockReset();
  api.ListEmployeeDocuments.mockResolvedValue([stored]);
  api.UploadEmployeeDocument.mockResolvedValue({ ...stored, id: "doc-2" });
});

afterEach(() => {
  delete (window as unknown as { go?: unknown }).go;
});

describe("documentKind / formatSize", () => {
  it("reads the format from the bytes, like the server", () => {
    expect(documentKind(new Uint8Array(PDF))).toBe("application/pdf");
    expect(documentKind(new Uint8Array(PNG))).toBe("image/png");
    expect(documentKind(new Uint8Array([0xff, 0xd8, 0xff, 0xe0]))).toBe("image/jpeg");
    const heic = [0, 0, 0, 0x18, ...Array.from("ftypheic", (c) => c.charCodeAt(0))];
    expect(documentKind(new Uint8Array(heic))).toBe("image/heic");
    expect(documentKind(new Uint8Array(GIF))).toBe("");
    expect(formatSize(2.5 * 1024 * 1024)).toBe("2,5 Mo");
    expect(formatSize(300)).toBe("1 Ko");
  });
});

describe("EmployeeDocuments", () => {
  it("lists the employee's documents with name, label, size, date and author", async () => {
    render(<EmployeeDocuments employee={employee} />);
    const row = (await screen.findByText("contrat.pdf")).closest("tr")!;
    expect(api.ListEmployeeDocuments).toHaveBeenCalledWith("EMP-0007");
    expect(within(row).getByText("Contrat CDI")).toBeTruthy();
    expect(within(row).getByText(/2,5 Mo/)).toBeTruthy();
    expect(within(row).getByText("20/12/2026")).toBeTruthy();
    expect(within(row).getByText("Admin RH")).toBeTruthy();
    for (const action of ["Aperçu", "Télécharger", "Renommer", "Supprimer"]) {
      expect(within(row).getByRole("button", { name: action })).toBeTruthy();
    }
  });

  it("shows the empty state", async () => {
    api.ListEmployeeDocuments.mockResolvedValue([]);
    render(<EmployeeDocuments employee={employee} />);
    expect(await screen.findByText("Aucun document pour ce collaborateur.")).toBeTruthy();
  });

  it("refuses a file over 5 MB or of another type before sending it, and uploads a PDF", async () => {
    render(<EmployeeDocuments employee={employee} />);
    await screen.findByText("contrat.pdf");

    add([file("scan.pdf", PDF, MAX_DOCUMENT_BYTES + 1)]);
    expect(await screen.findByText("« scan.pdf » dépasse 5 Mo : il n’a pas été ajouté.")).toBeTruthy();
    add([file("photo.pdf", GIF)]);
    expect(await screen.findByText("« photo.pdf » n’est pas un PDF, JPEG, PNG ou HEIC : il n’a pas été ajouté.")).toBeTruthy();
    expect(api.UploadEmployeeDocument).not.toHaveBeenCalled();

    add([file("contrat-2.pdf", PDF)]);
    await waitFor(() => expect(api.UploadEmployeeDocument).toHaveBeenCalledTimes(1));
    const [id, name, label, content] = api.UploadEmployeeDocument.mock.calls[0];
    expect([id, name, label]).toEqual(["EMP-0007", "contrat-2.pdf", ""]);
    expect(String(content)).toMatch(/^data:[^,]*;base64,JVBERi0xLjc/);
    expect(await screen.findByText("« contrat-2.pdf » ajouté.")).toBeTruthy();
    await waitFor(() => expect(api.ListEmployeeDocuments).toHaveBeenCalledTimes(2));
  });

  it("keeps a refusal visible when another file of the same drop is added", async () => {
    render(<EmployeeDocuments employee={employee} />);
    await screen.findByText("contrat.pdf");
    dropOnWindow([file("big.pdf", PDF, MAX_DOCUMENT_BYTES + 1), file("ok.pdf", PDF)]);
    await waitFor(() => expect(api.UploadEmployeeDocument).toHaveBeenCalledTimes(1));
    await waitFor(() => expect(api.ListEmployeeDocuments).toHaveBeenCalledTimes(2));
    expect(screen.getByRole("alert").textContent).toContain("« big.pdf » dépasse 5 Mo");
  });

  it("uploads a file dropped on the drop zone", async () => {
    render(<EmployeeDocuments employee={employee} />);
    await screen.findByText("contrat.pdf");
    dropOnWindow([file("cin.png", PNG)]);
    await waitFor(() => expect(api.UploadEmployeeDocument).toHaveBeenCalledWith("EMP-0007", "cin.png", "", expect.any(String)));
  });

  it("uploads a file dropped in the browser build (no Wails drop)", async () => {
    desktop = false;
    try {
      render(<EmployeeDocuments employee={employee} />);
      await screen.findByText("contrat.pdf");
      fireEvent.drop(screen.getByTestId("edocs-drop"), { dataTransfer: { files: [file("cin.png", PNG)] } });
      await waitFor(() => expect(api.UploadEmployeeDocument).toHaveBeenCalledWith("EMP-0007", "cin.png", "", expect.any(String)));
    } finally {
      desktop = true;
    }
  });

  it("renders no file input in the desktop app", async () => {
    const { container } = render(<EmployeeDocuments employee={employee} />);
    await screen.findByText("contrat.pdf");
    expect(container.querySelector("input[type=file]")).toBeNull();
  });

  it("shows a server refusal in the interface language", async () => {
    resetLocaleForTests("en");
    api.UploadEmployeeDocument.mockRejectedValue(new Error("document trop volumineux : 5 Mo au maximum"));
    render(<EmployeeDocuments employee={employee} />);
    await screen.findByText("contrat.pdf");
    add([file("a.pdf", PDF)]);
    expect(await screen.findByText("document too large: 5 MB at most")).toBeTruthy();
  });

  it("renames with labelled fields and no placeholder", async () => {
    api.RenameEmployeeDocument.mockResolvedValue({ ...stored, fileName: "cdi.pdf", label: "CDI" });
    render(<EmployeeDocuments employee={employee} />);
    fireEvent.click(await screen.findByRole("button", { name: "Renommer" }));
    const dialog = screen.getByRole("dialog", { name: "Renommer le document" });
    const name = within(dialog).getByLabelText("Nom du fichier") as HTMLInputElement;
    const label = within(dialog).getByLabelText("Libellé (facultatif)") as HTMLInputElement;
    expect(name.placeholder).toBe("");
    expect(label.placeholder).toBe("");
    fireEvent.change(name, { target: { value: "  " } });
    fireEvent.click(within(dialog).getByRole("button", { name: "Enregistrer" }));
    expect(await within(dialog).findByText("Indiquez un nom de fichier.")).toBeTruthy();
    fireEvent.change(name, { target: { value: "cdi.pdf" } });
    fireEvent.change(label, { target: { value: "CDI" } });
    fireEvent.click(within(dialog).getByRole("button", { name: "Enregistrer" }));
    await waitFor(() => expect(api.RenameEmployeeDocument).toHaveBeenCalledWith("doc-1", "cdi.pdf", "CDI"));
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
  });

  it("deletes only after confirmation", async () => {
    confirm.mockResolvedValueOnce(false).mockResolvedValueOnce(true);
    render(<EmployeeDocuments employee={employee} />);
    const remove = await screen.findByRole("button", { name: "Supprimer" });
    await act(async () => fireEvent.click(remove));
    expect(api.DeleteEmployeeDocument).not.toHaveBeenCalled();
    await act(async () => fireEvent.click(remove));
    await waitFor(() => expect(api.DeleteEmployeeDocument).toHaveBeenCalledWith("doc-1"));
    expect(confirm.mock.calls[0][0].message).toContain("contrat.pdf");
  });

  it("previews an image and falls back when it cannot be rendered (HEIC)", async () => {
    api.ListEmployeeDocuments.mockResolvedValue([{ ...stored, id: "doc-h", fileName: "cin.heic", mime: "image/heic" }]);
    api.GetEmployeeDocument.mockResolvedValue({ ...stored, id: "doc-h", fileName: "cin.heic", mime: "image/heic", content: "AAAA" });
    render(<EmployeeDocuments employee={employee} />);
    fireEvent.click(await screen.findByRole("button", { name: "Aperçu" }));
    const image = (await screen.findByAltText("cin.heic")) as HTMLImageElement;
    expect(image.src).toBe("data:image/heic;base64,AAAA");
    fireEvent.error(image);
    expect(await screen.findByText("Aperçu indisponible pour ce format : téléchargez le fichier.")).toBeTruthy();
  });

  it("downloads through the native save dialog and stays quiet on cancel", async () => {
    api.SaveEmployeeDocumentFile.mockResolvedValueOnce({ path: "/tmp/contrat.pdf" }).mockRejectedValueOnce(new Error("enregistrement annulé"));
    render(<EmployeeDocuments employee={employee} />);
    const download = await screen.findByRole("button", { name: "Télécharger" });
    fireEvent.click(download);
    expect(await screen.findByText("Document enregistré : /tmp/contrat.pdf")).toBeTruthy();
    fireEvent.click(download);
    await waitFor(() => expect(api.SaveEmployeeDocumentFile).toHaveBeenCalledTimes(2));
    expect(screen.queryByRole("alert")).toBeNull();
  });

  it("renders in Arabic", async () => {
    resetLocaleForTests("ar");
    render(<EmployeeDocuments employee={employee} />);
    expect(await screen.findByRole("button", { name: "إضافة مستند" })).toBeTruthy();
    expect(screen.getByText("الإجراءات")).toBeTruthy();
  });
});
