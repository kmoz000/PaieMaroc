import { useEffect, useLayoutEffect, useRef, useState, type ReactNode } from "react";
import { useEditorState, type Editor } from "@tiptap/react";
import { FONTS, MAX_IMAGE_BYTES, marginMM, type PageSetup } from "./helpers";
import { Select } from "../ds-select";
import { canMergeInRow, cellHasAsset } from "./extensions";
import { ASSET_MAX_MM, ASSET_MIN_MM, ASSET_SIZES, normalizeAttrs, type AssetSource, type DocAssetAttrs } from "./asset-attrs";

export const FONT_SIZES = [8, 9, 10, 10.5, 11, 12, 14, 16, 18, 20, 22, 24, 26, 28];
export const LINE_HEIGHTS = [1, 1.15, 1.35, 1.5, 2];
const TEXT_COLORS = ["#111827", "#1b2a4a", "#4b5563", "#c00000", "#e36c09", "#b45309", "#00a651", "#0070c0", "#7030a0"];
const HIGHLIGHTS = ["#fff176", "#c6efce", "#bdd7ee", "#fce4d6", "#e2d0f2", "#d9d9d9"];
export const MARGIN_PRESETS: { label: string; mm: number }[] = [
  { label: "Normale (20 mm)", mm: 20 },
  { label: "Étroite (12,7 mm)", mm: 12.7 },
  { label: "Large (25,4 mm)", mm: 25.4 },
];

export type RibbonTab = "accueil" | "insertion" | "page" | "affichage";

export type RibbonProps = {
  editor: Editor;
  readOnly: boolean;
  fonts: string[];
  page: PageSetup;
  setPage: (patch: Partial<PageSetup>) => void;
  zoom: number;
  setZoom: (z: number) => void;
  fitWidth: () => void;
  showRuler: boolean;
  setShowRuler: (v: boolean) => void;
  showExamples: boolean;
  setShowExamples: (v: boolean) => void;
  openFields: () => void;
  onImage: (file: File) => void;
  onError: (text: string) => void;
  /** Letterhead stamp and signatories (Insertion › Cachet / Signature). */
  assets?: AssetSource;
};

export function Group({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="wd-group" role="group" aria-label={label}>
      <div className="wd-group-body">{children}</div>
      <div className="wd-group-label">{label}</div>
    </div>
  );
}

export function Btn({
  label,
  icon,
  onClick,
  active,
  disabled,
  wide,
}: {
  label: string;
  icon: ReactNode;
  onClick: () => void;
  active?: boolean;
  disabled?: boolean;
  wide?: boolean;
}) {
  return (
    <button
      type="button"
      className={`wd-btn${active ? " active" : ""}${wide ? " wide" : ""}`}
      title={label}
      aria-label={label}
      aria-pressed={active ?? undefined}
      disabled={disabled}
      onMouseDown={(e) => e.preventDefault()}
      onClick={onClick}
    >
      {icon}
      {wide && <span className="wd-btn-text">{label}</span>}
    </button>
  );
}

export function Popover({
  label,
  icon,
  disabled,
  align = "start",
  className = "",
  children,
}: {
  label: string;
  icon: ReactNode;
  disabled?: boolean;
  /** "end": the panel opens leftwards from the button's right edge. */
  align?: "start" | "end";
  className?: string;
  children: (close: () => void) => ReactNode;
}) {
  const [open, setOpen] = useState(false);
  const wrap = useRef<HTMLDivElement>(null);
  const panel = useRef<HTMLDivElement>(null);
  const [flip, setFlip] = useState(false);
  // Open leftwards when the panel would pass the editor's (or window's) right edge.
  useLayoutEffect(() => {
    if (!open) return setFlip(false);
    const box = panel.current?.getBoundingClientRect();
    const bound = wrap.current?.closest(".wd-root")?.getBoundingClientRect();
    const right = Math.min(bound?.right ?? Infinity, window.innerWidth);
    if (box && align === "start" && box.right > right - 4) setFlip(true);
  }, [open, align]);
  // The trigger never takes focus (it keeps the editor selection), so blur
  // alone cannot close the panel: an outside click or Escape does.
  useEffect(() => {
    if (!open) return;
    // A select's list is portalled to <body>: picking in it stays "inside".
    const outside = (e: PointerEvent) => {
      const target = e.target as Element;
      if (!wrap.current?.contains(target) && !target.closest?.(".ds-select-list")) setOpen(false);
    };
    const escape = (e: KeyboardEvent) => e.key === "Escape" && setOpen(false);
    document.addEventListener("pointerdown", outside, true);
    document.addEventListener("keydown", escape);
    return () => {
      document.removeEventListener("pointerdown", outside, true);
      document.removeEventListener("keydown", escape);
    };
  }, [open]);
  return (
    <div ref={wrap} className="wd-pop-wrap" onBlur={(e) => !e.currentTarget.contains(e.relatedTarget) && setOpen(false)}>
      <button
        type="button"
        className={`wd-btn ${className}${open ? " active" : ""}`.trim()}
        title={label}
        aria-label={label}
        aria-expanded={open}
        disabled={disabled}
        onMouseDown={(e) => e.preventDefault()}
        onClick={() => setOpen((o) => !o)}
      >
        {icon}
        <Chevron />
      </button>
      {open && (
        <div ref={panel} className={`wd-pop${align === "end" || flip ? " end" : ""}`} role="dialog" aria-label={label} tabIndex={-1}>
          {children(() => setOpen(false))}
        </div>
      )}
    </div>
  );
}

export function Swatches({ colors, onPick, none }: { colors: string[]; onPick: (c: string | null) => void; none: string }) {
  return (
    <div className="wd-swatches">
      {colors.map((c) => (
        <button key={c} type="button" className="wd-swatch" style={{ background: c }} title={c} aria-label={c} onMouseDown={(e) => e.preventDefault()} onClick={() => onPick(c)} />
      ))}
      <button type="button" className="wd-swatch-none" onMouseDown={(e) => e.preventDefault()} onClick={() => onPick(null)}>
        {none}
      </button>
    </div>
  );
}

/** Vertical menu of a ribbon popover. `on` marks the current choice. */
function MenuItem({ label, onClick, disabled, on, icon }: { label: string; onClick: () => void; disabled?: boolean; on?: boolean; icon?: ReactNode }) {
  return (
    <button
      type="button"
      className={`wd-menu-item${on ? " on" : ""}`}
      aria-pressed={on ?? undefined}
      disabled={disabled}
      onMouseDown={(e) => e.preventDefault()}
      onClick={onClick}
    >
      {icon && <span className="wd-menu-icon">{icon}</span>}
      {label}
    </button>
  );
}

const ALIGN_LABELS = { left: "À gauche", center: "Centré", right: "À droite" } as const;

function TableGrid({ onPick }: { onPick: (rows: number, cols: number) => void }) {
  const [hover, setHover] = useState({ r: 0, c: 0 });
  return (
    <div className="wd-grid-picker">
      <div className="wd-grid" onMouseLeave={() => setHover({ r: 0, c: 0 })}>
        {Array.from({ length: 64 }, (_, i) => {
          const r = Math.floor(i / 8) + 1;
          const c = (i % 8) + 1;
          return (
            <button
              key={i}
              type="button"
              aria-label={`${r} × ${c}`}
              className={r <= hover.r && c <= hover.c ? "on" : ""}
              onMouseEnter={() => setHover({ r, c })}
              onFocus={() => setHover({ r, c })}
              onMouseDown={(e) => e.preventDefault()}
              onClick={() => onPick(r, c)}
            />
          );
        })}
      </div>
      <div className="wd-grid-label">{hover.r ? `${hover.c} colonne(s) × ${hover.r} ligne(s)` : "Insérer un tableau"}</div>
    </div>
  );
}

export const I = {
  bold: <b>G</b>,
  italic: <i>I</i>,
  underline: <u>S</u>,
  strike: <s>ab</s>,
  left: "⯇",
};

export function AlignIcon({ kind }: { kind: "left" | "center" | "right" | "justify" }) {
  const lines = { left: [14, 10, 14, 8], center: [14, 10, 14, 8], right: [14, 10, 14, 8], justify: [14, 14, 14, 14] }[kind];
  return (
    <svg width="16" height="14" viewBox="0 0 16 14" aria-hidden="true">
      {lines.map((w, i) => {
        const x = kind === "center" ? (16 - w) / 2 : kind === "right" ? 16 - w : 1;
        return <rect key={i} x={x} y={1 + i * 3.4} width={w} height="1.6" rx="0.6" fill="currentColor" />;
      })}
    </svg>
  );
}
export default function Ribbon(p: RibbonProps) {
  const { editor, readOnly } = p;
  const [customMargins, setCustomMargins] = useState(false);
  const imageInput = useRef<HTMLInputElement>(null);
  const s = useEditorState({
    editor,
    selector: ({ editor: e }) => ({
      bold: e.isActive("bold"),
      italic: e.isActive("italic"),
      underline: e.isActive("underline"),
      strike: e.isActive("strike"),
      align: (["left", "center", "right", "justify"] as const).find((a) => e.isActive({ textAlign: a })) ?? "left",
      bullet: e.isActive("bulletList"),
      ordered: e.isActive("orderedList"),
      h: [1, 2, 3].find((level) => e.isActive("heading", { level })) ?? 0,
      font: (e.getAttributes("textStyle").fontFamily as string) || "",
      size: Number(e.getAttributes("textStyle").fontSize) || 0,
      color: (e.getAttributes("textStyle").color as string) || "",
      lineHeight: Number(e.getAttributes("paragraph").lineHeight || e.getAttributes("heading").lineHeight) || 0,
      inTable: e.isActive("table"),
      tableBorders: e.getAttributes("table").borders !== false,
      canMerge: e.isActive("table") && canMergeInRow(e.state) && e.can().mergeCells(),
      canSplit: e.isActive("table") && e.can().splitCell(),
      asset: e.isActive("docAsset") ? normalizeAttrs(e.getAttributes("docAsset")) : null,
      cellHasAsset: cellHasAsset(e.state),
      image: e.isActive("image"),
      imageWidth: Number(e.getAttributes("image").width) || 0,
      canUndo: e.can().undo(),
      canRedo: e.can().redo(),
    }),
  });
  const chain = () => editor.chain().focus();
  const dis = readOnly;
  const assets = p.assets ?? { stampPng: "", signatories: [] };
  const [sigStamp, setSigStamp] = useState(true);
  const [sigCaption, setSigCaption] = useState(true);
  const setAsset = (patch: Partial<DocAssetAttrs>) => chain().updateDocAsset(patch).run();
  const size = s.size || p.page.fontSize;
  const stepSize = (dir: 1 | -1) => {
    const next = dir > 0 ? FONT_SIZES.find((v) => v > size) : [...FONT_SIZES].reverse().find((v) => v < size);
    if (next) chain().setStyleAttr("fontSize", String(next)).run();
  };
  const clipboard = async (kind: "cut" | "copy" | "paste") => {
    editor.commands.focus();
    if (kind !== "paste") {
      document.execCommand(kind);
      return;
    }
    try {
      const items = (await navigator.clipboard.read?.()) ?? [];
      for (const item of items) {
        if (item.types.includes("text/html")) {
          const html = await (await item.getType("text/html")).text();
          editor.chain().focus().insertContent(html).run();
          return;
        }
      }
      const text = await navigator.clipboard.readText();
      editor.chain().focus().insertContent(text.replace(/[&<>]/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;" })[c] ?? c)).run();
    } catch {
      p.onError("Collage refusé par le système : utilisez Ctrl/Cmd + V.");
    }
  };
  const margins = [p.page.marginTop, p.page.marginRight, p.page.marginBottom, p.page.marginLeft].map(marginMM);
  const preset = MARGIN_PRESETS.find((m) => margins.every((v) => Math.abs(v - m.mm) < 0.05));
  const lineHeightLabel = (v: number) => String(v).replace(".", ",");
  const alignLabels = { left: "Aligner à gauche (Ctrl+L)", center: "Centrer (Ctrl+E)", right: "Aligner à droite (Ctrl+R)", justify: "Justifier (Ctrl+J)" } as const;

  return (
    <div className="wd-ribbon">
      <div className="wd-toolbar" role="toolbar" aria-label="Mise en forme">
        <div className="wd-cluster">
          <Tb label="Annuler (Ctrl+Z)" disabled={dis || !s.canUndo} onClick={() => chain().undo().run()}>
            {Icon.undo}
          </Tb>
          <Tb label="Rétablir (Ctrl+Y)" disabled={dis || !s.canRedo} onClick={() => chain().redo().run()}>
            {Icon.redo}
          </Tb>
        </div>

        <div className="wd-cluster">
          <Select
            aria-label="Style"
            className="wd-select wd-style-select"
            disabled={dis}
            value={String(s.h)}
            onChange={(e) => {
              const level = Number(e.target.value) as 0 | 1 | 2 | 3;
              if (level) chain().setHeading({ level }).run();
              else chain().setParagraph().run();
            }}
          >
            <option value="0">Normal</option>
            <option value="1">Titre 1</option>
            <option value="2">Titre 2</option>
            <option value="3">Titre 3</option>
          </Select>
          <Select
            aria-label="Police"
            className="wd-select wd-font"
            disabled={dis}
            value={s.font || p.page.fontFamily}
            onChange={(e) => chain().setStyleAttr("fontFamily", e.target.value === p.page.fontFamily ? null : e.target.value).run()}
          >
            {p.fonts.map((f) => (
              <option key={f} value={f} style={{ fontFamily: f }}>
                {f}
              </option>
            ))}
          </Select>
          <Select
            aria-label="Taille de police"
            className="wd-select wd-size"
            disabled={dis}
            value={String(size)}
            onChange={(e) => chain().setStyleAttr("fontSize", Number(e.target.value) === p.page.fontSize ? null : e.target.value).run()}
          >
            {[...new Set([...FONT_SIZES, size])].sort((a, b) => a - b).map((v) => (
              <option key={v} value={String(v)}>
                {String(v).replace(".", ",")}
              </option>
            ))}
          </Select>
        </div>

        <div className="wd-cluster">
          <Tb label="Gras (Ctrl+B)" active={s.bold} disabled={dis} onClick={() => chain().toggleBold().run()}>
            <span className="wd-glyph b">B</span>
          </Tb>
          <Tb label="Italique (Ctrl+I)" active={s.italic} disabled={dis} onClick={() => chain().toggleItalic().run()}>
            <span className="wd-glyph i">I</span>
          </Tb>
          <Tb label="Souligné (Ctrl+U)" active={s.underline} disabled={dis} onClick={() => chain().toggleUnderline().run()}>
            <span className="wd-glyph u">U</span>
          </Tb>
          <Tb label="Barré" active={s.strike} disabled={dis} onClick={() => chain().toggleStrike().run()}>
            <span className="wd-glyph s">S</span>
          </Tb>
          <Popover label="Couleur du texte" disabled={dis} className="wd-tb" icon={Icon.textColor(s.color || "#c00000")}>
            {(close) => <Swatches colors={TEXT_COLORS} none="Automatique" onPick={(c) => (chain().setStyleAttr("color", c).run(), close())} />}
          </Popover>
          <Popover label="Surlignage" disabled={dis} className="wd-tb" icon={Icon.highlight}>
            {(close) => <Swatches colors={HIGHLIGHTS} none="Aucun" onPick={(c) => (chain().setStyleAttr("backgroundColor", c).run(), close())} />}
          </Popover>
          <Tb label="Effacer la mise en forme" disabled={dis} onClick={() => chain().unsetAllMarks().run()}>
            {Icon.clear}
          </Tb>
        </div>

        <div className="wd-cluster">
          <Popover label="Alignement" disabled={dis} className="wd-tb" icon={<AlignIcon kind={s.align} />}>
            {(close) => (
              <div className="wd-menu" role="menu">
                {(["left", "center", "right", "justify"] as const).map((a) => (
                  <MenuItem key={a} label={alignLabels[a]} icon={<AlignIcon kind={a} />} on={s.align === a} onClick={() => (chain().setTextAlign(a).run(), close())} />
                ))}
              </div>
            )}
          </Popover>
          <Tb label="Liste à puces" active={s.bullet} disabled={dis} onClick={() => chain().toggleBulletList().run()}>
            {Icon.bullets}
          </Tb>
          <Tb label="Liste numérotée" active={s.ordered} disabled={dis} onClick={() => chain().toggleOrderedList().run()}>
            {Icon.numbers}
          </Tb>
          <Tb label="Diminuer le retrait" disabled={dis} onClick={() => chain().outdent().run()}>
            {Icon.outdent}
          </Tb>
          <Tb label="Augmenter le retrait" disabled={dis} onClick={() => chain().indent().run()}>
            {Icon.indent}
          </Tb>
          <Popover label="Interligne" disabled={dis} className="wd-tb" icon={Icon.lineHeight}>
            {(close) => (
              <div className="wd-menu" role="menu">
                <MenuItem
                  label={`Par défaut (${lineHeightLabel(p.page.lineHeight)})`}
                  on={!s.lineHeight}
                  onClick={() => (chain().setLineHeight(null).run(), close())}
                />
                {LINE_HEIGHTS.map((v) => (
                  <MenuItem key={v} label={lineHeightLabel(v)} on={s.lineHeight === v} onClick={() => (chain().setLineHeight(v).run(), close())} />
                ))}
              </div>
            )}
          </Popover>
        </div>

        <div className="wd-cluster">
          <Popover label="Tableau" disabled={dis} className="wd-tb" icon={Icon.table}>
            {(close) => (
              <div className="wd-table-pop">
                <TableGrid
                  onPick={(rows, cols) => {
                    chain().insertTable({ rows, cols, withHeaderRow: false }).run();
                    close();
                  }}
                />
                {s.inTable && (
                  <div className="wd-menu" role="menu" aria-label="Modifier le tableau">
                    <hr className="wd-menu-sep" />
                    <MenuItem label="Insérer une ligne au-dessus" onClick={() => (chain().addRowBefore().run(), close())} />
                    <MenuItem label="Insérer une ligne en dessous" onClick={() => (chain().addRowAfter().run(), close())} />
                    <MenuItem label="Insérer une colonne à gauche" onClick={() => (chain().addColumnBefore().run(), close())} />
                    <MenuItem label="Insérer une colonne à droite" onClick={() => (chain().addColumnAfter().run(), close())} />
                    <MenuItem label="Supprimer la ligne" onClick={() => (chain().deleteRow().run(), close())} />
                    <MenuItem label="Supprimer la colonne" onClick={() => (chain().deleteColumn().run(), close())} />
                    <hr className="wd-menu-sep" />
                    <MenuItem label="Fusionner les cellules (sur une même ligne)" disabled={!s.canMerge} onClick={() => (chain().mergeCells().run(), close())} />
                    <MenuItem label="Fractionner la cellule" disabled={!s.canSplit} onClick={() => (chain().splitCell().run(), close())} />
                    <MenuItem label="Ligne d'en-tête (activer / désactiver)" onClick={() => (chain().toggleHeaderRow().run(), close())} />
                    <MenuItem
                      label="Bordures du tableau"
                      on={s.tableBorders}
                      onClick={() => (chain().updateAttributes("table", { borders: !s.tableBorders }).run(), close())}
                    />
                    <hr className="wd-menu-sep" />
                    <MenuItem label="Supprimer le tableau" onClick={() => (chain().deleteTable().run(), close())} />
                  </div>
                )}
              </div>
            )}
          </Popover>
          <Tb label="Image" disabled={dis || s.inTable} onClick={() => imageInput.current?.click()}>
            {Icon.image}
          </Tb>
          <Tb label="Logo de la société" disabled={dis || s.inTable} onClick={() => chain().insertContent({ type: "image", attrs: { logo: true } }).run()}>
            {Icon.logo}
          </Tb>
          <input
            ref={imageInput}
            type="file"
            accept="image/png,image/jpeg"
            hidden
            onChange={(e) => {
              const file = e.target.files?.[0];
              e.target.value = "";
              if (!file) return;
              if (!/^image\/(png|jpeg)$/.test(file.type)) return p.onError("Seules les images PNG ou JPEG sont acceptées.");
              if (file.size > MAX_IMAGE_BYTES) return p.onError("Image trop lourde : 600 Ko au maximum.");
              p.onImage(file);
            }}
          />
          <Popover label="Champs" disabled={dis} className="wd-tb" icon={Icon.field}>
            {(close) => (
              <div className="wd-menu" role="menu">
                <MenuItem label="Insérer un champ…" onClick={() => (close(), p.openFields())} />
                <hr className="wd-menu-sep" />
                <MenuItem label="Date du jour" onClick={() => (chain().insertField("date_document", false).run(), close())} />
                <MenuItem label="Lieu et date" onClick={() => (chain().insertField("lieu_date", false).run(), close())} />
                <MenuItem label="Bloc signature" onClick={() => (chain().insertField("bloc_signature", true).run(), close())} />
              </div>
            )}
          </Popover>
          <Tb label="Cachet" disabled={dis || s.cellHasAsset} onClick={() => chain().insertDocAsset({ kind: "cachet" }).run()}>
            {Icon.stamp}
          </Tb>
          <Popover label="Signature" disabled={dis || s.cellHasAsset} className="wd-tb" icon={Icon.signature}>
            {(close) => (
              <div className="wd-menu wd-sign-menu" role="menu" aria-label="Choisir le signataire">
                {[
                  { id: "", label: "Signataire par défaut", hint: assets.signatories[0]?.name || "saisi à la génération" },
                  ...assets.signatories.map((sig) => ({
                    id: sig.id,
                    label: sig.name || "Sans nom",
                    hint: [sig.title, sig.imagePng ? "" : "sans image"].filter(Boolean).join(" · "),
                  })),
                ].map((o) => (
                  <button
                    key={o.id || "default"}
                    type="button"
                    className="wd-menu-item"
                    onMouseDown={(e) => e.preventDefault()}
                    onClick={() => {
                      chain().insertDocAsset({ kind: "signature", signatory: o.id, withCachet: sigStamp, caption: sigCaption }).run();
                      close();
                    }}
                  >
                    {o.label}
                    {o.hint && <small> — {o.hint}</small>}
                  </button>
                ))}
                <hr className="wd-menu-sep" />
                <label className="wd-check">
                  <input type="checkbox" checked={sigStamp} onChange={(e) => setSigStamp(e.target.checked)} />
                  Cachet superposé à la signature
                </label>
                <label className="wd-check">
                  <input type="checkbox" checked={sigCaption} onChange={(e) => setSigCaption(e.target.checked)} />
                  Nom et qualité sous la signature
                </label>
                {assets.signatories.length === 0 && (
                  <p className="wd-menu-hint">Ajoutez les signatures et le cachet dans Paramètres société › En-tête des documents.</p>
                )}
              </div>
            )}
          </Popover>
          <Tb label="Saut de page (Ctrl+Entrée)" disabled={dis} onClick={() => chain().insertPageBreak().run()}>
            {Icon.pageBreak}
          </Tb>
          <Tb label="Ligne horizontale" disabled={dis} onClick={() => chain().setHorizontalRule().run()}>
            {Icon.rule}
          </Tb>
        </div>

        <div className="wd-cluster end">
          <Popover label="Mise en page" align="end" className="wd-tb" icon={Icon.page}>
            {() => (
              <div className="wd-form-pop">
                <div className="wd-field">
                  <span className="wd-field-label">Marges</span>
                  <Select
                    aria-label="Marges"
                    className="wd-select"
                    disabled={dis}
                    value={customMargins || !preset ? "custom" : String(preset.mm)}
                    onChange={(e) => {
                      if (e.target.value === "custom") return setCustomMargins(true);
                      setCustomMargins(false);
                      const mm = Number(e.target.value);
                      p.setPage({ marginTop: mm, marginRight: mm, marginBottom: mm, marginLeft: mm });
                    }}
                  >
                    {MARGIN_PRESETS.map((m) => (
                      <option key={m.mm} value={String(m.mm)}>
                        {m.label}
                      </option>
                    ))}
                    <option value="custom">Personnalisées…</option>
                  </Select>
                  {(customMargins || !preset) && (
                    <div className="wd-margins">
                      {(
                        [
                          ["marginTop", "Haut"],
                          ["marginBottom", "Bas"],
                          ["marginLeft", "Gauche"],
                          ["marginRight", "Droite"],
                        ] as const
                      ).map(([key, label]) => (
                        <label key={key} className="wd-inline-field">
                          <span>{label}</span>
                          <input
                            type="number"
                            min={5}
                            max={60}
                            step={0.5}
                            disabled={dis}
                            value={marginMM(p.page[key])}
                            onChange={(e) => p.setPage({ [key]: Math.min(60, Math.max(5, Number(e.target.value) || 20)) })}
                          />
                          mm
                        </label>
                      ))}
                    </div>
                  )}
                </div>
                <div className="wd-field">
                  <span className="wd-field-label">Orientation</span>
                  <div className="wd-seg" role="group" aria-label="Orientation">
                    <button type="button" className={!p.page.landscape ? "on" : ""} aria-pressed={!p.page.landscape} disabled={dis} onClick={() => p.setPage({ landscape: false })}>
                      Portrait
                    </button>
                    <button type="button" className={p.page.landscape ? "on" : ""} aria-pressed={p.page.landscape} disabled={dis} onClick={() => p.setPage({ landscape: true })}>
                      Paysage
                    </button>
                  </div>
                </div>
                <div className="wd-field">
                  <span className="wd-field-label">Texte par défaut</span>
                  <div className="wd-field-row">
                    <Select aria-label="Police par défaut" className="wd-select wd-font" disabled={dis} value={p.page.fontFamily} onChange={(e) => p.setPage({ fontFamily: e.target.value })}>
                      {p.fonts.map((f) => (
                        <option key={f} value={f}>
                          {f}
                        </option>
                      ))}
                    </Select>
                    <Select aria-label="Taille par défaut" className="wd-select wd-size-pt" disabled={dis} value={String(p.page.fontSize)} onChange={(e) => p.setPage({ fontSize: Number(e.target.value) })}>
                      {[8, 9, 10, 10.5, 11, 11.5, 12, 13, 14, 15, 16].map((v) => (
                        <option key={v} value={String(v)}>
                          {String(v).replace(".", ",")} pt
                        </option>
                      ))}
                    </Select>
                  </div>
                  <Select aria-label="Interligne par défaut" className="wd-select" disabled={dis} value={String(p.page.lineHeight)} onChange={(e) => p.setPage({ lineHeight: Number(e.target.value) })}>
                    {[...new Set([...LINE_HEIGHTS, 1.25, 1.75, 2.5, p.page.lineHeight])].sort((a, b) => a - b).map((v) => (
                      <option key={v} value={String(v)}>
                        Interligne {lineHeightLabel(v)}
                      </option>
                    ))}
                  </Select>
                </div>
                <div className="wd-field">
                  <span className="wd-field-label">En-tête et pied de page</span>
                  <label className="wd-check">
                    <input type="checkbox" disabled={dis} checked={!p.page.hideHeader} onChange={(e) => p.setPage({ hideHeader: !e.target.checked })} />
                    En-tête de la société
                  </label>
                  <label className="wd-check">
                    <input type="checkbox" disabled={dis} checked={!p.page.hideFooter} onChange={(e) => p.setPage({ hideFooter: !e.target.checked })} />
                    Pied de page légal
                  </label>
                </div>
              </div>
            )}
          </Popover>
          <Popover label="Affichage" align="end" className="wd-tb" icon={Icon.view}>
            {() => (
              <div className="wd-form-pop">
                <div className="wd-field">
                  <span className="wd-field-label">Zoom</span>
                  <div className="wd-field-row">
                    <input type="range" aria-label="Zoom" min={50} max={200} step={10} value={Math.round(p.zoom * 100)} onChange={(e) => p.setZoom(Number(e.target.value) / 100)} />
                    <span className="wd-zoom-val">{Math.round(p.zoom * 100)} %</span>
                  </div>
                  <div className="wd-field-row">
                    <button type="button" className="wd-mini" onClick={() => p.setZoom(1)}>
                      100 %
                    </button>
                    <button type="button" className="wd-mini" onClick={p.fitWidth}>
                      Largeur de page
                    </button>
                  </div>
                </div>
                <div className="wd-field">
                  <span className="wd-field-label">Afficher</span>
                  <label className="wd-check">
                    <input type="checkbox" checked={p.showRuler} onChange={(e) => p.setShowRuler(e.target.checked)} />
                    Règle
                  </label>
                  <label className="wd-check">
                    <input type="checkbox" checked={p.showExamples} onChange={(e) => p.setShowExamples(e.target.checked)} />
                    Champs : valeurs d'exemple
                  </label>
                </div>
              </div>
            )}
          </Popover>
          <Popover label="Plus d'actions" align="end" className="wd-tb no-caret" icon={Icon.more}>
            {(close) => (
              <div className="wd-menu" role="menu">
                <MenuItem label="Couper" disabled={dis} onClick={() => (close(), void clipboard("cut"))} />
                <MenuItem label="Copier" onClick={() => (close(), void clipboard("copy"))} />
                <MenuItem label="Coller" disabled={dis} onClick={() => (close(), void clipboard("paste"))} />
                <hr className="wd-menu-sep" />
                <MenuItem label="Agrandir la police" disabled={dis} onClick={() => stepSize(1)} />
                <MenuItem label="Réduire la police" disabled={dis} onClick={() => stepSize(-1)} />
              </div>
            )}
          </Popover>
        </div>
      </div>

      {/* Settings of the selected stamp, signature or image. The bar keeps its
          height when nothing is selected, so selecting never moves the page. */}
      <div className="wd-contextbar">
        {s.asset ? (
          <div className="wd-context" role="group" aria-label={s.asset.kind === "cachet" ? "Cachet sélectionné" : "Signature sélectionnée"}>
            <span className="wd-context-title">{s.asset.kind === "cachet" ? "Cachet" : "Signature"}</span>
            <Select aria-label="Taille" className="wd-select" disabled={dis} value={String(s.asset.widthMm)} onChange={(e) => setAsset({ widthMm: Number(e.target.value) })}>
              {[...new Set([...ASSET_SIZES[s.asset.kind].map((o) => o.mm), s.asset.widthMm])].sort((a, b) => a - b).map((mm) => (
                <option key={mm} value={String(mm)}>
                  {(ASSET_SIZES[s.asset!.kind].find((o) => o.mm === mm)?.label ?? "Personnalisée") + ` (${mm} mm)`}
                </option>
              ))}
            </Select>
            <label className="wd-inline-field">
              <input
                type="number"
                aria-label="Largeur en mm"
                min={ASSET_MIN_MM}
                max={ASSET_MAX_MM}
                disabled={dis}
                value={s.asset.widthMm}
                onChange={(e) => e.target.value && setAsset({ widthMm: Math.max(ASSET_MIN_MM, Math.min(ASSET_MAX_MM, Math.round(Number(e.target.value)))) })}
              />
              mm
            </label>
            {(["left", "center", "right"] as const).map((a) => (
              <Tb key={a} label={ALIGN_LABELS[a]} active={s.asset!.align === a} disabled={dis} onClick={() => setAsset({ align: a })}>
                <AlignIcon kind={a} />
              </Tb>
            ))}
            {s.asset.kind === "signature" && (
              <>
                <Select aria-label="Signataire" className="wd-select" disabled={dis} value={s.asset.signatory} onChange={(e) => setAsset({ signatory: e.target.value })}>
                  <option value="">Signataire par défaut</option>
                  {assets.signatories.map((sig) => (
                    <option key={sig.id} value={sig.id}>
                      {sig.name || "Sans nom"}
                    </option>
                  ))}
                  {s.asset.signatory && !assets.signatories.some((sig) => sig.id === s.asset!.signatory) && <option value={s.asset.signatory}>Signataire supprimé</option>}
                </Select>
                <label className="wd-check">
                  <input type="checkbox" disabled={dis} checked={s.asset.withCachet} onChange={(e) => setAsset({ withCachet: e.target.checked })} />
                  Cachet superposé
                </label>
                <label className="wd-check">
                  <input type="checkbox" disabled={dis} checked={s.asset.caption} onChange={(e) => setAsset({ caption: e.target.checked })} />
                  Nom et qualité
                </label>
              </>
            )}
          </div>
        ) : s.image ? (
          <div className="wd-context" role="group" aria-label="Image sélectionnée">
            <span className="wd-context-title">Image</span>
            {(["left", "center", "right"] as const).map((a) => (
              <Tb key={a} label={`Image ${ALIGN_LABELS[a].toLowerCase()}`} active={s.align === a} disabled={dis} onClick={() => chain().setTextAlign(a).run()}>
                <AlignIcon kind={a} />
              </Tb>
            ))}
            <label className="wd-inline-field">
              Largeur
              <input
                type="number"
                min={20}
                max={700}
                step={10}
                disabled={dis}
                value={s.imageWidth || ""}
                onChange={(e) => editor.chain().updateAttributes("image", { width: e.target.value ? Math.min(700, Math.max(20, Number(e.target.value))) : null }).run()}
              />
              px
            </label>
          </div>
        ) : (
          <span className="wd-context-hint">Sélectionnez un cachet, une signature ou une image pour régler sa taille et sa position.</span>
        )}
      </div>
    </div>
  );
}

/** Toolbar icon button: the label is the tooltip and the accessible name. */
function Tb({ label, active, disabled, onClick, children }: { label: string; active?: boolean; disabled?: boolean; onClick: () => void; children: ReactNode }) {
  return (
    <button
      type="button"
      className={`wd-btn wd-tb${active ? " active" : ""}`}
      title={label}
      aria-label={label}
      aria-pressed={active ?? undefined}
      disabled={disabled}
      onMouseDown={(e) => e.preventDefault()}
      onClick={onClick}
    >
      {children}
    </button>
  );
}

function Chevron() {
  return (
    <svg className="wd-caret" width="10" height="10" viewBox="0 0 10 10" fill="none" stroke="currentColor" strokeWidth="1.5" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
      <path d="M2.5 4 5 6.5 7.5 4" />
    </svg>
  );
}

function Ico({ children }: { children: ReactNode }) {
  return (
    <svg width="18" height="18" viewBox="0 0 20 20" fill="none" stroke="currentColor" strokeWidth="1.6" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
      {children}
    </svg>
  );
}

/** One line-icon set for the toolbar (20 × 20 grid, 1.6 stroke). */
const Icon = {
  undo: (
    <Ico>
      <path d="M7 4.5 3.5 8 7 11.5" />
      <path d="M4 8h8.5a4.5 4.5 0 0 1 0 9H9" />
    </Ico>
  ),
  redo: (
    <Ico>
      <path d="M13 4.5 16.5 8 13 11.5" />
      <path d="M16 8H7.5a4.5 4.5 0 0 0 0 9H11" />
    </Ico>
  ),
  textColor: (color: string) => (
    <svg width="18" height="18" viewBox="0 0 20 20" fill="none" aria-hidden="true">
      <path d="M6 13.5 10 3.5l4 10M7.4 10h5.2" stroke="currentColor" strokeWidth="1.6" strokeLinecap="round" strokeLinejoin="round" />
      <rect x="3.5" y="15.5" width="13" height="2.5" rx="0.6" fill={color} />
    </svg>
  ),
  highlight: (
    <Ico>
      <path d="m11.5 3.5 4 4-6.5 6.5H5v-4z" />
      <path d="M3.5 17.5h13" stroke="#e8c200" strokeWidth="2.4" />
    </Ico>
  ),
  clear: (
    <Ico>
      <path d="M4 4.5h9M8.5 4.5v11" />
      <path d="m12 12 4.5 4.5M16.5 12 12 16.5" />
    </Ico>
  ),
  bullets: (
    <Ico>
      <path d="M8 5.5h9M8 10h9M8 14.5h9" />
      <circle cx="4" cy="5.5" r="1" fill="currentColor" stroke="none" />
      <circle cx="4" cy="10" r="1" fill="currentColor" stroke="none" />
      <circle cx="4" cy="14.5" r="1" fill="currentColor" stroke="none" />
    </Ico>
  ),
  numbers: (
    <Ico>
      <path d="M8.5 5.5h8.5M8.5 10h8.5M8.5 14.5h8.5" />
      <path d="M3 4.5 4.3 3.8V8M3 8h2.6" strokeWidth="1.2" />
      <path d="M3 12.2c.3-.6.8-.9 1.4-.9.7 0 1.2.5 1.2 1.1 0 1-2.6 1.9-2.6 3.1h2.6" strokeWidth="1.2" />
    </Ico>
  ),
  outdent: (
    <Ico>
      <path d="M9 5h8M9 10h8M9 15h8M3 5h2M3 15h2" />
      <path d="M6.5 7.5 4 10l2.5 2.5" />
    </Ico>
  ),
  indent: (
    <Ico>
      <path d="M9 5h8M9 10h8M9 15h8M3 5h2M3 15h2" />
      <path d="M3.5 7.5 6 10l-2.5 2.5" />
    </Ico>
  ),
  lineHeight: (
    <Ico>
      <path d="M9.5 5h8M9.5 10h8M9.5 15h8" />
      <path d="M4.5 3.5v13M2.5 5.5l2-2 2 2M2.5 14.5l2 2 2-2" />
    </Ico>
  ),
  table: (
    <Ico>
      <rect x="3" y="4" width="14" height="12" rx="1.5" />
      <path d="M3 8h14M3 12h14M7.7 4v12M12.3 4v12" />
    </Ico>
  ),
  image: (
    <Ico>
      <rect x="3" y="4" width="14" height="12" rx="1.5" />
      <circle cx="7.5" cy="8" r="1.4" />
      <path d="m3.5 15 4.5-4.5 3.5 3.5 2-2 3 3" />
    </Ico>
  ),
  logo: (
    <Ico>
      <path d="M4.5 17V5.5L10 3l5.5 2.5V17" />
      <path d="M3 17h14M8 8h1M11 8h1M8 11h1M11 11h1M9 17v-3h2v3" />
    </Ico>
  ),
  field: (
    <Ico>
      <path d="M7 3.5c-1.6 0-2 .8-2 2.2v2c0 1.2-.6 2.3-1.6 2.3 1 0 1.6 1.1 1.6 2.3v2c0 1.4.4 2.2 2 2.2" />
      <path d="M13 3.5c1.6 0 2 .8 2 2.2v2c0 1.2.6 2.3 1.6 2.3-1 0-1.6 1.1-1.6 2.3v2c0 1.4-.4 2.2-2 2.2" />
    </Ico>
  ),
  stamp: (
    <Ico>
      <circle cx="10" cy="10" r="6.5" />
      <circle cx="10" cy="10" r="3.5" />
    </Ico>
  ),
  signature: (
    <Ico>
      <path d="M3 13.5c1.8-.6 2.8-6 4.6-6 1.6 0-.6 5.8 1.2 5.8 1.3 0 1.8-2.6 3-2.6 1 0 1 1.8 2.4 1.8.8 0 1.5-.5 2.3-1" />
      <path d="M3 16.5h14" />
    </Ico>
  ),
  pageBreak: (
    <Ico>
      <path d="M5 3v3.5h10V3M5 17v-3.5h10V17" />
      <path d="M2.5 10h2.5M8.5 10h3M15 10h2.5" />
    </Ico>
  ),
  rule: (
    <Ico>
      <path d="M3 10h14" />
    </Ico>
  ),
  page: (
    <Ico>
      <path d="M5 2.5h7l3.5 3.5v11.5H5z" />
      <path d="M12 2.5V6h3.5M7.5 10h5M7.5 13h5" />
    </Ico>
  ),
  view: (
    <Ico>
      <path d="M2 10s3-5.5 8-5.5S18 10 18 10s-3 5.5-8 5.5S2 10 2 10z" />
      <circle cx="10" cy="10" r="2.5" />
    </Ico>
  ),
  more: (
    <Ico>
      <circle cx="10" cy="4.5" r="1.3" fill="currentColor" stroke="none" />
      <circle cx="10" cy="10" r="1.3" fill="currentColor" stroke="none" />
      <circle cx="10" cy="15.5" r="1.3" fill="currentColor" stroke="none" />
    </Ico>
  ),
};
