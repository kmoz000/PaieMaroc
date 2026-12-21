import { beforeAll, beforeEach, describe, expect, it, vi } from "vitest";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";

const api = vi.hoisted(() => ({
  GetLetterheadDesigner: vi.fn(),
  NormalizeLetterheadImage: vi.fn(),
  PreviewLetterheadPDF: vi.fn(),
  SaveLetterheadEdit: vi.fn(),
}));
vi.mock("../../wailsjs/go/main/App", () => api);
vi.mock("./pdf-preview", () => ({ default: ({ pdfBase64 }: { pdfBase64: string }) => <div data-testid="pdf">{pdfBase64}</div> }));

import HeaderFooterEditor, { staticHtml } from "./header-footer-editor";
import { freeze, imageRatio, newItem, normalizeFrames, parseMM, placed, pngSize, resized, restack, type FrameItem } from "./frames";

// 4×2 PNG (IHDR only matters for the ratio helpers).
const PNG_4x2 = "iVBORw0KGgoAAAANSUhEUgAAAAQAAAACCAYAAAB/qH1jAAAAEElEQVR4nGNgaHD4j4LRBQDipg354Tt8DwAAAABJRU5ErkJggg==";

const company = { name: "Atlas Conseil SARL", address: "12 bd Zerktouni", city: "Casablanca", ice: "001525698000084", if: "40187652", rc: "412345", patente: "", affiliateCnss: "6389408" };
const letterhead = { logoPng: "", logoPosition: "left", tagline: "Conseil RH", legalForm: "SARL", capital: "100000", phone: "0522000000", email: "rh@atlas.ma", website: "", footerLine: "", hideFooter: false, onPayslips: false, layout: null };
const defaults = {
  enabled: true,
  firstPageDifferent: false,
  header: {
    heightMm: 30,
    items: [
      { id: "societe", kind: "text", anchor: "free", x: 20, y: 6, w: 120, h: 14, z: 1, html: '<p><strong><span data-placeholder="societe.nom">{{societe.nom}}</span></strong> ICE <span data-placeholder="societe.ice">x</span></p>' },
      { id: "filet", kind: "line", anchor: "full", x: 0, y: 28, w: 0, h: 0, z: 2, thickness: 0.4, color: "#02522a" },
    ],
  },
  footer: { heightMm: 15, items: [] },
  firstHeader: { heightMm: 30, items: [] },
  firstFooter: { heightMm: 15, items: [] },
};

beforeAll(() => {
  const rect = () => ({ x: 0, y: 0, top: 0, left: 0, bottom: 0, right: 0, width: 0, height: 0, toJSON: () => ({}) }) as DOMRect;
  Range.prototype.getBoundingClientRect = rect;
  Range.prototype.getClientRects = () => ({ length: 0, item: () => null, [Symbol.iterator]: [][Symbol.iterator] }) as unknown as DOMRectList;
  document.elementFromPoint = () => null;
});

beforeEach(() => {
  Object.values(api).forEach((fn) => fn.mockReset());
  api.GetLetterheadDesigner.mockResolvedValue({
    fields: [
      { key: "societe.nom", label: "Raison sociale", example: "Atlas" },
      { key: "societe.ice", label: "ICE", example: "001525698000084" },
      { key: "page", label: "N° de page", example: "1" },
    ],
    default: defaults,
  });
  api.PreviewLetterheadPDF.mockResolvedValue({ pdfBase64: "JVBERi0=", pages: 2, name: "x.pdf", title: "x" });
  api.SaveLetterheadEdit.mockImplementation(async (_base, l) => l);
});

describe("frames helpers", () => {
  it("place anchored items like the PDF writer", () => {
    expect(placed({ anchor: "center", x: 0, w: 50 })).toEqual({ x: 80, w: 50 });
    expect(placed({ anchor: "right", x: 0, w: 30 })).toEqual({ x: 160, w: 30 });
    expect(placed({ anchor: "full", x: 3, w: 1 })).toEqual({ x: 20, w: 170 });
    const frozen = freeze({ id: "a", kind: "text", anchor: "center", x: 0, y: 0, w: 50, h: 5, z: 1 });
    expect(frozen).toMatchObject({ anchor: "free", x: 80, w: 50 });
  });

  it("keep the (cropped) image ratio and parse French millimetres", () => {
    expect(pngSize(PNG_4x2)).toEqual({ width: 4, height: 2 });
    const image: FrameItem = { id: "i", kind: "image", anchor: "free", x: 0, y: 0, w: 20, h: 10, z: 1, image: PNG_4x2, keepRatio: true };
    expect(resized(image, 40, 99, "w")).toMatchObject({ w: 40, h: 20 });
    expect(resized(image, 1, 5, "h")).toMatchObject({ w: 10, h: 5 });
    expect(imageRatio({ ...image, cropLeft: 25, cropRight: 25 })).toBeCloseTo(1);
    expect(resized({ ...image, keepRatio: false }, 40, 7, "w")).toMatchObject({ w: 40, h: 7 });
    expect(parseMM("12,5")).toBe(12.5);
    expect(parseMM("abc")).toBeNull();
  });

  it("restack items and create sensible defaults", () => {
    const band = { heightMm: 30, items: [] as FrameItem[] };
    const a = newItem("text", band);
    const b = { ...newItem("line", { ...band, items: [a] }) };
    expect(b.z).toBe(a.z + 1);
    const back = restack([a, b], b.id, "back");
    expect(back.find((i) => i.id === b.id)!.z).toBeLessThan(back.find((i) => i.id === a.id)!.z);
    expect(normalizeFrames(null)).toBeNull();
    expect(normalizeFrames({ header: { heightMm: 25, items: [{ id: "x", kind: "text" }] } })!.header.items[0].anchor).toBe("free");
  });

  it("sanitize text boxes on render and show field values", () => {
    const html = staticHtml('<p onclick="x()">ICE <span data-placeholder="societe.ice">{{societe.ice}}</span><script>alert(1)</script><img src="http://x/y.png"></p>', { "societe.ice": "001525698000084" });
    expect(html).toContain("001525698000084");
    expect(html).not.toMatch(/script|onclick|alert|http:/);
    // Like the PDF: a line of empty fields disappears, an empty paragraph keeps its line.
    const lines = staticHtml('<p><span data-placeholder="societe.slogan">x</span></p><p></p><p>Tél. <span data-placeholder="societe.telephone">x</span></p>', { "societe.slogan": "", "societe.telephone": "0522000000" });
    expect(lines).toBe('<p><br></p><p>Tél. <span data-placeholder="societe.telephone" class="hf-field">0522000000</span></p>');
  });
});

describe("HeaderFooterEditor", () => {
  it("starts from the classic layout, edits position in mm, previews and saves the structured layout", async () => {
    const saved = vi.fn();
    render(<HeaderFooterEditor letterhead={letterhead as never} company={company} legalLine="Atlas · RC 412345" close={() => {}} saved={saved} />);
    // Fields show the company values, the backend renders the live PDF preview.
    await waitFor(() => expect(screen.getByRole("dialog", { name: /En-tête et pied de page/ }).textContent).toContain("001525698000084"));
    await waitFor(() => expect(api.PreviewLetterheadPDF).toHaveBeenCalled(), { timeout: 2000 });
    await waitFor(() => expect(screen.getByTestId("pdf").textContent).toBe("JVBERi0="));

    // Select the text box and type its X position (French decimal).
    fireEvent.pointerDown(screen.getByRole("button", { name: "Zone de texte (En-tête)" }), { clientX: 10, clientY: 10, pointerId: 1 });
    fireEvent.pointerUp(window);
    const x = screen.getByLabelText("X (mm)");
    fireEvent.change(x, { target: { value: "32,5" } });
    fireEvent.blur(x);
    for (const [label, value] of [["X (mm)", "120"], ["Y (mm)", "20"], ["L (mm)", "48"], ["H (mm)", "6"]]) {
      const input = screen.getByLabelText(label);
      fireEvent.focus(input);
      fireEvent.change(input, { target: { value } });
      fireEvent.keyDown(input, { key: "Enter" });
      fireEvent.blur(input);
    }
    expect((screen.getByLabelText("X (mm)") as HTMLInputElement).value).toBe("120");
    fireEvent.click(screen.getByRole("button", { name: "Centré" }));
    fireEvent.click(screen.getByRole("button", { name: "Arrière-plan" }));

    // Insert a horizontal rule and a 3-column block, set the header height.
    fireEvent.click(screen.getByRole("button", { name: "Ligne horizontale" }));
    const height = screen.getByLabelText("En-tête (mm)");
    fireEvent.change(height, { target: { value: "36" } });
    fireEvent.blur(height);
    fireEvent.click(screen.getByLabelText("Première page différente"));

    fireEvent.click(screen.getByRole("button", { name: "Enregistrer" }));
    await waitFor(() => expect(api.SaveLetterheadEdit).toHaveBeenCalled());
    const layout = api.SaveLetterheadEdit.mock.calls[0][1].layout;
    expect(layout.header.heightMm).toBe(36);
    const text = layout.header.items.find((i: FrameItem) => i.id === "societe");
    expect(text).toMatchObject({ anchor: "center", z: 1 });
    expect(layout.header.items.filter((i: FrameItem) => i.kind === "line")).toHaveLength(2);
    expect(layout.firstPageDifferent).toBe(true);
    expect(layout.firstHeader.items.length).toBeGreaterThan(0); // first page starts from the current bands
    expect(saved).toHaveBeenCalled();
  });
});
