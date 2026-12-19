import {
  afterEach,
  beforeAll,
  beforeEach,
  describe,
  expect,
  it,
  vi,
} from "vitest";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";

const api = vi.hoisted(() => ({
  ListDocumentTemplates: vi.fn(),
  SaveDocumentTemplate: vi.fn(),
  DeleteDocumentTemplate: vi.fn(),
  CheckDocumentTemplate: vi.fn(),
  ListDocumentTemplateHistory: vi.fn(),
  ListEmployees: vi.fn(),
  GetCompanySettings: vi.fn(),
  GetLetterhead: vi.fn(),
  PreviewHRDocumentPDF: vi.fn(),
  SaveTemplatePreviewPDF: vi.fn(),
  DefaultDocumentTemplate: vi.fn(),
}));
vi.mock("../../wailsjs/go/main/App", () => api);

import TemplateWorkspace from "./editor";
import { DialogHost } from "../ui-dialogs";
import { DEFAULT_PAGE, toStorageHtml } from "./helpers";
import { Editor } from "@tiptap/react";
import { NodeSelection } from "@tiptap/pm/state";
import Ribbon from "./ribbon";
import { buildExtensions, cellHasAsset } from "./extensions";
import {
  assetHtmlAttrs,
  boxFor,
  resolveAsset,
  signoffLayout,
  type AssetSource,
} from "./asset-attrs";

const PNG =
  "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==";
const page = {
  marginTop: 0,
  marginRight: 0,
  marginBottom: 0,
  marginLeft: 0,
  landscape: false,
  hideHeader: false,
  hideFooter: false,
  fontFamily: "Helvetica",
  fontSize: 11,
  lineHeight: 1.35,
};
const letterhead = {
  logoPng: "",
  logoPosition: "left",
  tagline: "",
  legalForm: "SARL",
  capital: "",
  phone: "",
  email: "",
  website: "",
  footerLine: "",
  hideFooter: false,
  stampPng: PNG,
  signatories: [
    {
      id: "drh",
      name: "Karim Alaoui",
      title: "Le Directeur des RH",
      imagePng: PNG,
    },
    {
      id: "dg",
      name: "Salma Idrissi",
      title: "Directrice générale",
      imagePng: "",
    },
  ],
};
const source: AssetSource = {
  stampPng: letterhead.stampPng,
  signatories: letterhead.signatories,
};

function catalog(body: string) {
  return {
    templates: [
      {
        id: "attestation_travail",
        title: "Attestation de travail",
        body,
        format: "html",
        page,
        needsExitDate: false,
        builtin: true,
        modified: true,
      },
    ],
    placeholders: [],
    fonts: ["Arial", "Helvetica", "Times New Roman", "Georgia", "Courier New"],
  };
}

beforeAll(() => {
  const rect = () =>
    ({
      x: 0,
      y: 0,
      top: 0,
      left: 0,
      bottom: 0,
      right: 0,
      width: 0,
      height: 0,
      toJSON: () => ({}),
    }) as DOMRect;
  Range.prototype.getBoundingClientRect = rect;
  Range.prototype.getClientRects = () =>
    ({
      length: 0,
      item: () => null,
      [Symbol.iterator]: [][Symbol.iterator],
    }) as unknown as DOMRectList;
  document.elementFromPoint = () => null;
  // jsdom does not decode images: report a 200 × 100 image once src is set.
  class FakeImage {
    naturalWidth = 200;
    naturalHeight = 100;
    onload: (() => void) | null = null;
    onerror: (() => void) | null = null;
    set src(_: string) {
      queueMicrotask(() => this.onload?.());
    }
  }
  vi.stubGlobal("Image", FakeImage);
});

beforeEach(() => {
  (window as unknown as { go: unknown }).go = {};
  localStorage.clear();
  Object.values(api).forEach((fn) => fn.mockReset());
  api.ListDocumentTemplates.mockResolvedValue(catalog("<p>Bonjour</p>"));
  api.SaveDocumentTemplate.mockImplementation(async (t) => ({
    ...t,
    modified: true,
  }));
  api.CheckDocumentTemplate.mockResolvedValue([]);
  api.ListEmployees.mockResolvedValue({ items: [], nextCursor: "", total: 0 });
  api.GetCompanySettings.mockResolvedValue({
    name: "Valoris SARL",
    address: "",
    city: "Casablanca",
    ice: "",
    if: "",
    rc: "",
    patente: "",
    affiliateCnss: "",
  });
  api.GetLetterhead.mockResolvedValue(letterhead);
});

afterEach(() => {
  delete (window as unknown as { go?: unknown }).go;
});

async function ready(text = "Bonjour") {
  render(
    <>
      <TemplateWorkspace isAdmin />
      <DialogHost />
    </>,
  );
  await waitFor(() =>
    expect(document.querySelector(".wd-doc")?.textContent).toContain(text),
  );
}

async function savedBody() {
  const save = screen.getByRole("button", { name: "Enregistrer" });
  await waitFor(() => expect(save).toBeEnabled());
  fireEvent.click(save);
  await waitFor(() => expect(api.SaveDocumentTemplate).toHaveBeenCalled());
  return api.SaveDocumentTemplate.mock.calls.at(-1)![0].body as string;
}

describe("stamp and signature blocks", () => {
  it("serialises exactly the attributes the Go sanitizer keeps", () => {
    expect(
      toStorageHtml(
        '<div data-doc-asset="signature" data-signatory="drh" data-width-mm="500" data-align="right" data-with-cachet="true" data-caption="true" onclick="x()" class="wd-asset" style="color:red"><img src="x"></div>',
      ),
    ).toBe(
      '<div data-doc-asset="signature" data-width-mm="90" data-align="right" data-signatory="drh" data-with-cachet="true" data-caption="true"></div>',
    );
    expect(
      toStorageHtml(
        '<div data-doc-asset="cachet" data-signatory="drh" data-caption="true" data-width-mm="2"></div>',
      ),
    ).toBe(
      '<div data-doc-asset="cachet" data-width-mm="15" data-align="left"></div>',
    );
    expect(toStorageHtml('<div data-doc-asset="script"></div><p>a</p>')).toBe(
      "<p>a</p>",
    );
    expect(
      toStorageHtml('<table data-borders="none"><tr><td>a</td></tr></table>'),
    ).toBe(
      '<table data-borders="none"><tbody><tr><td>a</td></tr></tbody></table>',
    );
    expect(
      assetHtmlAttrs({
        kind: "signature",
        signatory: "../x",
        widthMm: Number.NaN,
      }),
    ).toEqual({
      "data-doc-asset": "signature",
      "data-width-mm": "50",
      "data-align": "left",
    });
  });

  it("lays out like the PDF: stamp over the right half of the signature", () => {
    const sig = boxFor({ w: 200, h: 100 }, 50); // 50 × 25 mm
    const stamp = boxFor({ w: 100, h: 100 }, 40); // 40 × 40 mm
    const layout = signoffLayout(sig, stamp);
    expect(layout.stamp).toMatchObject({ x: 25, y: 0, w: 40, h: 40 });
    expect(layout.sig).toMatchObject({ x: 0, y: 10, w: 50, h: 25 });
    expect([layout.width, layout.height]).toEqual([65, 40]);
    expect(boxFor({ w: 100, h: 400 }, 40).h).toBeCloseTo(48); // tall image: height capped at 1.2 × width
  });

  it("falls back to text when an asset is missing", () => {
    const base = {
      kind: "signature" as const,
      widthMm: 50,
      align: "left" as const,
      withCachet: true,
      caption: false,
    };
    expect(resolveAsset({ ...base, signatory: "dg" }, source)).toMatchObject({
      signature: "",
      name: "Salma Idrissi",
      title: "Directrice générale",
    });
    expect(resolveAsset({ ...base, signatory: "parti" }, source)).toMatchObject(
      { known: false, fromDocument: true, signature: "" },
    );
    expect(resolveAsset({ ...base, signatory: "" }, source)).toMatchObject({
      signature: PNG,
      stamp: PNG,
      name: "",
    });
    expect(
      resolveAsset(
        { ...base, kind: "cachet", signatory: "" },
        { stampPng: "", signatories: [] },
      ).stamp,
    ).toBe("");
  });

  it("inserts a stamp with Insertion › Cachet", async () => {
    await ready();
    fireEvent.click(screen.getByRole("button", { name: "Cachet" }));
    await waitFor(() =>
      expect(
        document.querySelector(".wd-doc .wd-asset .wd-asset-group img"),
      ).not.toBeNull(),
    );
    expect(await savedBody()).toContain(
      '<div data-doc-asset="cachet" data-width-mm="40" data-align="left"></div>',
    );
  });

  it("inserts a chosen signatory's signature with the stamp overlapping", async () => {
    await ready();
    fireEvent.click(screen.getByRole("button", { name: "Signature" }));
    const menu = await screen.findByRole("menu", {
      name: "Choisir le signataire",
    });
    fireEvent.click(screen.getByRole("button", { name: /^Karim Alaoui/ }));
    expect(menu).not.toBeInTheDocument();
    await waitFor(() =>
      expect(
        document.querySelectorAll(".wd-doc .wd-asset-group img"),
      ).toHaveLength(2),
    );
    expect(
      document.querySelector(".wd-doc .wd-asset-caption"),
    ).toHaveTextContent("Karim AlaouiLe Directeur des RH");
    expect(await savedBody()).toContain(
      '<div data-doc-asset="signature" data-width-mm="50" data-align="left" data-signatory="drh" data-with-cachet="true" data-caption="true"></div>',
    );
  });

  it("closes a toolbar menu on an outside click and on Escape", async () => {
    await ready();
    fireEvent.click(screen.getByRole("button", { name: "Signature" }));
    const menu = await screen.findByRole("menu", { name: "Choisir le signataire" });
    fireEvent.pointerDown(document.querySelector(".wd-doc")!);
    expect(menu).not.toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Signature" }));
    await screen.findByRole("menu", { name: "Choisir le signataire" });
    fireEvent.keyDown(document, { key: "Escape" });
    expect(screen.queryByRole("menu", { name: "Choisir le signataire" })).toBeNull();
  });

  it("shows the text fallback for a signatory without image", async () => {
    api.ListDocumentTemplates.mockResolvedValue(
      catalog(
        '<p>Bonjour</p><div data-doc-asset="signature" data-signatory="dg" data-width-mm="50" data-align="left"></div>',
      ),
    );
    await ready();
    await waitFor(() =>
      expect(
        document.querySelector(".wd-doc .wd-asset-note"),
      ).toHaveTextContent("seul le texte sera imprimé"),
    );
    expect(
      document.querySelector(".wd-doc .wd-asset-caption"),
    ).toHaveTextContent("Salma Idrissi");
    expect(document.querySelector(".wd-doc .wd-asset-group")).toBeNull();
  });

  it("edits the selected block from the contextual ribbon group", async () => {
    const editor = new Editor({
      extensions: buildExtensions({
        context: {
          info: (key) => ({
            label: key,
            example: "",
            block: false,
            known: false,
          }),
          showExamples: () => false,
        },
        logoSrc: () => "",
        assets: () => source,
        pagination: { geometry: () => null, onPages: () => undefined },
      }),
      content:
        '<div data-doc-asset="signature" data-signatory="dg" data-width-mm="50" data-align="left"></div><p>x</p>',
    });
    editor.view.dispatch(
      editor.state.tr.setSelection(NodeSelection.create(editor.state.doc, 0)),
    );
    const noop = () => undefined;
    render(
      <Ribbon
        editor={editor}
        readOnly={false}
        fonts={["Helvetica"]}
        page={DEFAULT_PAGE}
        setPage={noop}
        zoom={1}
        setZoom={noop}
        fitWidth={noop}
        showRuler={false}
        setShowRuler={noop}
        showExamples={false}
        setShowExamples={noop}
        openFields={noop}
        onImage={noop}
        onError={noop}
        assets={source}
      />,
    );
    expect(
      screen.getByRole("group", { name: "Signature sélectionnée" }),
    ).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Centré" }));
    fireEvent.change(
      screen.getByRole("spinbutton", { name: "Largeur en mm" }),
      { target: { value: "65" } },
    );
    fireEvent.click(screen.getByRole("checkbox", { name: "Cachet superposé" }));
    fireEvent.change(
      screen.getByLabelText("Signataire", { selector: "select" }),
      { target: { value: "drh" } },
    );
    expect(toStorageHtml(editor.getHTML())).toContain(
      '<div data-doc-asset="signature" data-width-mm="65" data-align="center" data-signatory="drh" data-with-cachet="true"></div>',
    );
    editor.destroy();
  });

  it("allows one stamp/signature per table cell and no images in cells", () => {
    const editor = new Editor({
      extensions: buildExtensions({
        context: {
          info: (key) => ({
            label: key,
            example: "",
            block: false,
            known: false,
          }),
          showExamples: () => false,
        },
        logoSrc: () => "",
        assets: () => source,
        pagination: { geometry: () => null, onPages: () => undefined },
      }),
      content:
        '<table><tbody><tr><td><p>a</p><div data-doc-asset="cachet"></div></td><td><p>b</p></td></tr></tbody></table>',
    });
    let posA = -1;
    let posB = -1;
    editor.state.doc.descendants((node, pos) => {
      if (node.isText && node.text === "a") posA = pos;
      if (node.isText && node.text === "b") posB = pos;
    });
    editor.commands.setTextSelection(posA);
    expect(cellHasAsset(editor.state)).toBe(true);
    const noop = () => undefined;
    const { unmount } = render(
      <Ribbon
        editor={editor}
        readOnly={false}
        fonts={["Helvetica"]}
        page={DEFAULT_PAGE}
        setPage={noop}
        zoom={1}
        setZoom={noop}
        fitWidth={noop}
        showRuler={false}
        setShowRuler={noop}
        showExamples={false}
        setShowExamples={noop}
        openFields={noop}
        onImage={noop}
        onError={noop}
        assets={source}
      />,
    );
    expect(screen.getByRole("button", { name: "Cachet" })).toBeDisabled();
    expect(screen.getByRole("button", { name: "Image" })).toBeDisabled();
    unmount();
    editor.commands.setTextSelection(posB);
    expect(cellHasAsset(editor.state)).toBe(false);
    editor.destroy();
  });

  it("offers borderless tables and single-row merges only", async () => {
    await ready();
    fireEvent.click(screen.getByRole("button", { name: "Tableau" }));
    fireEvent.click(screen.getByRole("button", { name: "2 × 2" }));
    // Editing commands sit under the grid once the caret is in a table.
    await waitFor(() => expect(document.querySelector(".wd-doc table")).not.toBeNull());
    fireEvent.click(screen.getByRole("button", { name: "Tableau" }));
    const borders = await screen.findByRole("button", {
      name: "Bordures du tableau",
    });
    await waitFor(() => expect(borders).toBeEnabled());
    expect(
      screen.getByRole("button", { name: /Fusionner les cellules/ }),
    ).toBeDisabled();
    fireEvent.click(borders);
    expect(await savedBody()).toMatch(/<table data-borders="none"><tbody>/);
  });
});
