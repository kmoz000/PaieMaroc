import { describe, expect, it } from "vitest";
import { convertDocxDom } from "./docx-import";

const inline = (el: Element) => (el as HTMLElement).style; // jsdom: read inline styles only

function fragment(html: string) {
  const root = document.createElement("div");
  root.innerHTML = html; // test fixture only (detached, never rendered)
  return root;
}

describe("convertDocxDom", () => {
  it("drops script/style and keeps inline formatting", () => {
    const { html } = convertDocxDom(
      fragment('<style>p{color:red}</style><script>alert(1)</script><p>Un <b>gras</b> <i>italique</i> <u>souligné</u> <span style="font-weight:bold">aussi</span></p>'),
      inline,
    );
    expect(html).toBe("<p>Un <strong>gras</strong> <em>italique</em> <u>souligné</u> <strong>aussi</strong></p>");
  });

  it("maps alignment and headings", () => {
    const { html } = convertDocxDom(fragment('<p class="docx_heading1" style="text-align:center">Titre</p><p style="text-align: justify">Corps</p><h2>Sous-titre</h2>'), inline);
    expect(html).toBe('<h1 style="text-align:center">Titre</h1><p style="text-align:justify">Corps</p><h2>Sous-titre</h2>');
  });

  it("keeps lists, including docx-preview numbered paragraphs", () => {
    expect(convertDocxDom(fragment("<ul><li>A<ul><li>A1</li></ul></li><li>B</li></ul>"), inline).html).toBe(
      "<ul><li><p>A</p><ul><li><p>A1</p></li></ul></li><li><p>B</p></li></ul>",
    );
    expect(convertDocxDom(fragment('<p class="docx-num-1-0">Un</p><p class="docx-num-1-1">Deux</p><p>Fin</p>'), inline).html).toBe(
      "<ul><li><p>Un</p><ul><li><p>Deux</p></li></ul></li></ul><p>Fin</p>",
    );
  });

  it("keeps tables with colspan and turns {{key}} text into chips", () => {
    const { html, warnings } = convertDocxDom(
      fragment('<table><tbody><tr><td colspan="2" rowspan="2"><p>{{salarie.nom}}</p></td></tr><tr><td>x</td><td>y</td></tr></tbody></table>'),
      inline,
    );
    expect(html).toBe(
      '<table><tbody><tr><td colspan="2"><p><span data-placeholder="salarie.nom">{{salarie.nom}}</span></p></td></tr><tr><td><p>x</p></td><td><p>y</p></td></tr></tbody></table>',
    );
    expect(warnings).toContain("Cellules fusionnées verticalement");
  });

  it("warns about dropped Word features", () => {
    const { html, warnings } = convertDocxDom(
      fragment('<header><p>Entête</p></header><article><p>Texte</p><svg></svg><p><img src="https://x/y.png"></p></article><footer><p>Pied</p></footer>'),
      inline,
    );
    expect(html).toBe("<p>Texte</p><p></p>");
    expect(warnings.join(" ")).toMatch(/En-têtes/);
    expect(warnings.join(" ")).toMatch(/Formes/);
    expect(warnings.join(" ")).toMatch(/Images/);
  });
});
