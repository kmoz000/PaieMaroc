import { describe, expect, it } from "vitest";
import { legacyToHtml, normalizeColor, paginate, textToChips, toStorageHtml, unknownPlaceholders } from "./helpers";

const known = [{ key: "salarie.nom", label: "Nom", example: "X" }];

describe("toStorageHtml", () => {
  it("keeps the placeholder chip in its exact storage form", () => {
    expect(toStorageHtml('<p>Nom : <span data-placeholder="salarie.nom" class="x" contenteditable="false">Nom (majuscules)</span></p>')).toBe(
      '<p>Nom : <span data-placeholder="salarie.nom">{{salarie.nom}}</span></p>',
    );
  });

  it("strips TipTap table extras (colgroup, rowspan, min-width) and keeps colspan", () => {
    const html =
      '<table style="min-width: 50px"><colgroup><col style="min-width:25px"></colgroup><tbody><tr>' +
      '<th colspan="1" rowspan="1"><p>A</p></th><td colspan="2" rowspan="1" colwidth="40"><p>B</p></td></tr></tbody></table>';
    expect(toStorageHtml(html)).toBe('<table><tbody><tr><th><p>A</p></th><td colspan="2"><p>B</p></td></tr></tbody></table>');
  });

  it("normalises colours, fonts and highlight", () => {
    expect(toStorageHtml('<p><span style="color: rgb(192, 0, 0); font-family: &quot;Times New Roman&quot;, serif">x</span></p>')).toBe(
      "<p><span style=\"color:#c00000;font-family:'Times New Roman'\">x</span></p>",
    );
    expect(toStorageHtml("<p><mark>y</mark></p>")).toBe('<p><span style="background-color:#fff176">y</span></p>');
    expect(toStorageHtml('<p><span style="font-family: Comic Sans MS; position: absolute">z</span></p>')).toBe("<p>z</p>");
  });

  it("keeps block styles only on blocks", () => {
    expect(toStorageHtml('<p style="text-align: center; line-height: 1.5; margin-left: 48px; float: left">a</p>')).toBe(
      '<p style="text-align:center;line-height:1.5;margin-left:48px">a</p>',
    );
    expect(toStorageHtml('<p><span style="text-align:center;line-height:2">a</span></p>')).toBe("<p>a</p>");
  });

  it("sanitises images and drops dangerous content", () => {
    expect(toStorageHtml('<p><img src="https://evil/x.png" width="20"><img data-logo="company" src="data:x" style="width: 120px" alt="l"></p>')).toBe(
      '<p><img data-logo="company" style="width:120px"></p>',
    );
    expect(toStorageHtml('<p><img src="data:image/png;base64,iVBORw0KGgo=" height="10"></p>')).toBe('<p><img src="data:image/png;base64,iVBORw0KGgo="></p>');
    expect(toStorageHtml('<p onclick="x()">a<script>alert(1)</script><style>p{}</style><b>b</b></p><div data-page-break="true"></div>')).toBe(
      '<p>a<strong>b</strong></p><div data-page-break="true"></div>',
    );
  });
});

describe("placeholders", () => {
  it("flags unknown keys in HTML and legacy text, deduplicated", () => {
    expect(unknownPlaceholders("{{salarie.nom}} {{ salarie.nom }} {{secret}}", known)).toEqual(["secret"]);
    expect(unknownPlaceholders('<span data-placeholder="secret">{{secret}}</span><span data-placeholder="salarie.nom">{{salarie.nom}}</span>', known)).toEqual(["secret"]);
  });

  it("turns {{key}} text into chips", () => {
    expect(textToChips("<p>Bonjour {{ salarie.nom }} !</p>")).toBe('<p>Bonjour <span data-placeholder="salarie.nom">{{salarie.nom}}</span> !</p>');
  });

  it("converts the legacy plain-text format", () => {
    expect(legacyToHtml("A **gras** {{salarie.nom}}\n\nB")).toBe(
      '<p style="text-align:justify">A <strong>gras</strong> <span data-placeholder="salarie.nom">{{salarie.nom}}</span></p><p style="text-align:justify">B</p>',
    );
  });

  it("normalises colours like the server", () => {
    expect(normalizeColor("#ABC")).toBe("#aabbcc");
    expect(normalizeColor("rgba(0, 0, 0, 0)")).toBe("");
    expect(normalizeColor("red")).toBe("");
  });
});

describe("paginate", () => {
  const g = { contentHeight: 100, firstContentHeight: 80, gap: 50 };

  it("pushes a block crossing the page end to the next page", () => {
    const r = paginate([{ top: 0, height: 60 }, { top: 60, height: 30 }], g);
    expect(r.pages).toBe(2);
    expect(r.spacers).toEqual([0, 70]); // page 2 starts at 80 + 50 = 130
    expect(r.pageOf).toEqual([0, 1]);
  });

  it("starts a new page after a forced break", () => {
    const r = paginate([{ top: 0, height: 10, breakAfter: true }, { top: 10, height: 10 }], g);
    expect(r.spacers[1]).toBe(120);
    expect(r.pages).toBe(2);
  });

  it("lets an oversized block overflow", () => {
    const r = paginate([{ top: 0, height: 250 }], g);
    expect(r.spacers).toEqual([0]);
    expect(r.pages).toBe(3);
  });
});
