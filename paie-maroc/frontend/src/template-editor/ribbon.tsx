import { useRef, useState, type ReactNode } from "react";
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

export function Popover({ label, icon, disabled, children }: { label: string; icon: ReactNode; disabled?: boolean; children: (close: () => void) => ReactNode }) {
  const [open, setOpen] = useState(false);
  return (
    <div className="wd-pop-wrap" onBlur={(e) => !e.currentTarget.contains(e.relatedTarget) && setOpen(false)}>
      <button
        type="button"
        className={`wd-btn${open ? " active" : ""}`}
        title={label}
        aria-label={label}
        aria-expanded={open}
        disabled={disabled}
        onMouseDown={(e) => e.preventDefault()}
        onClick={() => setOpen((o) => !o)}
      >
        {icon}
        <span className="wd-caret">▾</span>
      </button>
      {open && (
        <div className="wd-pop" role="dialog" aria-label={label} tabIndex={-1}>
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

/** Vertical menu of a ribbon popover. */
function MenuItem({ label, onClick, disabled }: { label: string; onClick: () => void; disabled?: boolean }) {
  return (
    <button type="button" className="wd-menu-item" disabled={disabled} onMouseDown={(e) => e.preventDefault()} onClick={onClick}>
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
  cut: "✂",
  copy: "⧉",
  paste: "📋",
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
  const [tab, setTab] = useState<RibbonTab>("accueil");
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

  return (
    <div className="wd-ribbon">
      <div className="wd-tabs" role="tablist" aria-label="Ruban">
        {(
          [
            ["accueil", "Accueil"],
            ["insertion", "Insertion"],
            ["page", "Mise en page"],
            ["affichage", "Affichage"],
          ] as const
        ).map(([id, label]) => (
          <button key={id} type="button" role="tab" aria-selected={tab === id} className={tab === id ? "active" : ""} onClick={() => setTab(id)}>
            {label}
          </button>
        ))}
        <span className="wd-tabs-spacer" />
        <Btn label="Annuler (Ctrl+Z)" icon="↶" disabled={dis || !s.canUndo} onClick={() => chain().undo().run()} />
        <Btn label="Rétablir (Ctrl+Y)" icon="↷" disabled={dis || !s.canRedo} onClick={() => chain().redo().run()} />
      </div>

      {tab === "accueil" && (
        <div className="wd-panel" role="tabpanel" aria-label="Accueil">
          <Group label="Presse-papiers">
            <Btn label="Couper" icon={I.cut} disabled={dis} onClick={() => void clipboard("cut")} />
            <Btn label="Copier" icon={I.copy} onClick={() => void clipboard("copy")} />
            <Btn label="Coller" icon={I.paste} disabled={dis} onClick={() => void clipboard("paste")} />
          </Group>
          <Group label="Police">
            <div className="wd-row">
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
              <Btn label="Agrandir la police" icon={<span className="wd-aa">A+</span>} disabled={dis} onClick={() => stepSize(1)} />
              <Btn label="Réduire la police" icon={<span className="wd-aa small">A−</span>} disabled={dis} onClick={() => stepSize(-1)} />
            </div>
            <div className="wd-row">
              <Btn label="Gras (Ctrl+B)" icon={I.bold} active={s.bold} disabled={dis} onClick={() => chain().toggleBold().run()} />
              <Btn label="Italique (Ctrl+I)" icon={I.italic} active={s.italic} disabled={dis} onClick={() => chain().toggleItalic().run()} />
              <Btn label="Souligné (Ctrl+U)" icon={I.underline} active={s.underline} disabled={dis} onClick={() => chain().toggleUnderline().run()} />
              <Btn label="Barré" icon={I.strike} active={s.strike} disabled={dis} onClick={() => chain().toggleStrike().run()} />
              <Popover label="Couleur du texte" disabled={dis} icon={<span className="wd-color-a" style={{ borderColor: s.color || "#c00000" }}>A</span>}>
                {(close) => <Swatches colors={TEXT_COLORS} none="Automatique" onPick={(c) => (chain().setStyleAttr("color", c).run(), close())} />}
              </Popover>
              <Popover label="Surlignage" disabled={dis} icon={<span className="wd-highlight-ico">ab</span>}>
                {(close) => <Swatches colors={HIGHLIGHTS} none="Aucun" onPick={(c) => (chain().setStyleAttr("backgroundColor", c).run(), close())} />}
              </Popover>
              <Btn label="Effacer la mise en forme" icon="⌫" disabled={dis} onClick={() => chain().unsetAllMarks().run()} />
            </div>
          </Group>
          <Group label="Paragraphe">
            <div className="wd-row">
              <Btn label="Liste à puces" icon="•≡" active={s.bullet} disabled={dis} onClick={() => chain().toggleBulletList().run()} />
              <Btn label="Liste numérotée" icon="1≡" active={s.ordered} disabled={dis} onClick={() => chain().toggleOrderedList().run()} />
              <Btn label="Diminuer le retrait" icon="⇤" disabled={dis} onClick={() => chain().outdent().run()} />
              <Btn label="Augmenter le retrait" icon="⇥" disabled={dis} onClick={() => chain().indent().run()} />
              <Select
                aria-label="Interligne"
                className="wd-select wd-lh"
                disabled={dis}
                value={String(s.lineHeight || "")}
                onChange={(e) => chain().setLineHeight(e.target.value ? Number(e.target.value) : null).run()}
              >
                <option value="">Interligne ({String(p.page.lineHeight).replace(".", ",")})</option>
                {LINE_HEIGHTS.map((v) => (
                  <option key={v} value={String(v)}>
                    {String(v).replace(".", ",")}
                  </option>
                ))}
              </Select>
            </div>
            <div className="wd-row">
              {(["left", "center", "right", "justify"] as const).map((a) => (
                <Btn
                  key={a}
                  label={{ left: "Aligner à gauche (Ctrl+L)", center: "Centrer (Ctrl+E)", right: "Aligner à droite (Ctrl+R)", justify: "Justifier (Ctrl+J)" }[a]}
                  icon={<AlignIcon kind={a} />}
                  active={s.align === a}
                  disabled={dis}
                  onClick={() => chain().setTextAlign(a).run()}
                />
              ))}
            </div>
          </Group>
          <Group label="Styles">
            <div className="wd-styles">
              {(
                [
                  [0, "Normal"],
                  [1, "Titre 1"],
                  [2, "Titre 2"],
                  [3, "Titre 3"],
                ] as const
              ).map(([level, label]) => (
                <button
                  key={level}
                  type="button"
                  disabled={dis}
                  className={`wd-style wd-style-${level}${s.h === level ? " active" : ""}`}
                  onMouseDown={(e) => e.preventDefault()}
                  onClick={() => (level ? chain().setHeading({ level }).run() : chain().setParagraph().run())}
                >
                  {label}
                </button>
              ))}
            </div>
          </Group>
        </div>
      )}

      {tab === "insertion" && (
        <div className="wd-panel" role="tabpanel" aria-label="Insertion">
          <Group label="Tableau">
            <Popover label="Tableau" disabled={dis} icon={<span>▦ Tableau</span>}>
              {(close) => (
                <TableGrid
                  onPick={(rows, cols) => {
                    chain().insertTable({ rows, cols, withHeaderRow: false }).run();
                    close();
                  }}
                />
              )}
            </Popover>
            <div className="wd-col">
              <div className="wd-row">
                <Popover label="Lignes et colonnes" disabled={dis || !s.inTable} icon={<span>⊞ Lignes et colonnes</span>}>
                  {(close) => (
                    <div className="wd-menu" role="menu">
                      <MenuItem label="Insérer une ligne au-dessus" onClick={() => (chain().addRowBefore().run(), close())} />
                      <MenuItem label="Insérer une ligne en dessous" onClick={() => (chain().addRowAfter().run(), close())} />
                      <MenuItem label="Insérer une colonne à gauche" onClick={() => (chain().addColumnBefore().run(), close())} />
                      <MenuItem label="Insérer une colonne à droite" onClick={() => (chain().addColumnAfter().run(), close())} />
                      <MenuItem label="Supprimer la ligne" onClick={() => (chain().deleteRow().run(), close())} />
                      <MenuItem label="Supprimer la colonne" onClick={() => (chain().deleteColumn().run(), close())} />
                      <MenuItem label="Ligne d'en-tête (activer / désactiver)" onClick={() => (chain().toggleHeaderRow().run(), close())} />
                    </div>
                  )}
                </Popover>
                <Btn label="Supprimer le tableau" icon="✕" disabled={dis || !s.inTable} onClick={() => chain().deleteTable().run()} />
              </div>
              <div className="wd-row">
                <Btn
                  label="Fusionner les cellules (sur une même ligne)"
                  wide
                  icon="⇔"
                  disabled={dis || !s.canMerge}
                  onClick={() => chain().mergeCells().run()}
                />
                <Btn label="Fractionner la cellule" wide icon="⇹" disabled={dis || !s.canSplit} onClick={() => chain().splitCell().run()} />
              </div>
              <div className="wd-row">
                <Btn
                  label="Bordures du tableau"
                  wide
                  icon="▦"
                  active={s.inTable && s.tableBorders}
                  disabled={dis || !s.inTable}
                  onClick={() => chain().updateAttributes("table", { borders: !s.tableBorders }).run()}
                />
              </div>
            </div>
          </Group>
          <Group label="Champs">
            <Btn label="Champ" wide icon="{ }" disabled={dis} onClick={p.openFields} />
            <Btn label="Date du jour" wide icon="📅" disabled={dis} onClick={() => chain().insertField("date_document", false).run()} />
            <Btn label="Lieu et date" wide icon="📍" disabled={dis} onClick={() => chain().insertField("lieu_date", false).run()} />
            <Btn label="Bloc signature" wide icon="✍" disabled={dis} onClick={() => chain().insertField("bloc_signature", true).run()} />
          </Group>
          <Group label="Cachet et signature">
            <Btn
              label="Cachet"
              wide
              icon="◎"
              disabled={dis || s.cellHasAsset}
              onClick={() => chain().insertDocAsset({ kind: "cachet" }).run()}
            />
            <Popover label="Signature" disabled={dis || s.cellHasAsset} icon={<span>✒ Signature</span>}>
              {(close) => (
                <div className="wd-menu wd-sign-menu" role="menu" aria-label="Choisir le signataire">
                  {[{ id: "", label: "Signataire par défaut", hint: assets.signatories[0]?.name || "saisi à la génération" }, ...assets.signatories.map((sig) => ({
                    id: sig.id,
                    label: sig.name || "Sans nom",
                    hint: [sig.title, sig.imagePng ? "" : "sans image"].filter(Boolean).join(" · "),
                  }))].map((o) => (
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
          </Group>
          {s.asset && (
            <Group label={s.asset.kind === "cachet" ? "Cachet sélectionné" : "Signature sélectionnée"}>
              <div className="wd-row">
                <Select
                  aria-label="Taille"
                  className="wd-select"
                  disabled={dis}
                  value={String(s.asset.widthMm)}
                  onChange={(e) => setAsset({ widthMm: Number(e.target.value) })}
                >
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
                  <Btn key={a} label={ALIGN_LABELS[a]} icon={<AlignIcon kind={a} />} active={s.asset!.align === a} disabled={dis} onClick={() => setAsset({ align: a })} />
                ))}
              </div>
              {s.asset.kind === "signature" && (
                <div className="wd-row">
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
                </div>
              )}
            </Group>
          )}
          <Group label="Pages">
            <Btn label="Saut de page (Ctrl+Entrée)" wide icon="⤓" disabled={dis} onClick={() => chain().insertPageBreak().run()} />
            <Btn label="Ligne horizontale" wide icon="―" disabled={dis} onClick={() => chain().setHorizontalRule().run()} />
          </Group>
          <Group label="Illustrations">
            <Btn label="Image" wide icon="🖼" disabled={dis || s.inTable} onClick={() => imageInput.current?.click()} />
            <Btn label="Logo de la société" wide icon="◆" disabled={dis || s.inTable} onClick={() => chain().insertContent({ type: "image", attrs: { logo: true } }).run()} />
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
            {s.image &&
              (["left", "center", "right"] as const).map((a) => (
                <Btn key={a} label={`Image ${ALIGN_LABELS[a].toLowerCase()}`} icon={<AlignIcon kind={a} />} active={s.align === a} disabled={dis} onClick={() => chain().setTextAlign(a).run()} />
              ))}
            {s.image && (
              <label className="wd-inline-field">
                Largeur
                <input
                  type="number"
                  min={20}
                  max={700}
                  step={10}
                  disabled={dis}
                  value={s.imageWidth || ""}
                  placeholder="auto"
                  onChange={(e) => editor.chain().updateAttributes("image", { width: e.target.value ? Math.min(700, Math.max(20, Number(e.target.value))) : null }).run()}
                />
                px
              </label>
            )}
          </Group>
        </div>
      )}

      {tab === "page" && (
        <div className="wd-panel" role="tabpanel" aria-label="Mise en page">
          <Group label="Marges">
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
                    {label}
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
          </Group>
          <Group label="Orientation">
            <Btn label="Portrait" wide icon="▯" active={!p.page.landscape} disabled={dis} onClick={() => p.setPage({ landscape: false })} />
            <Btn label="Paysage" wide icon="▭" active={p.page.landscape} disabled={dis} onClick={() => p.setPage({ landscape: true })} />
          </Group>
          <Group label="Texte par défaut">
            <div className="wd-row">
              <Select aria-label="Police par défaut" className="wd-select wd-font" disabled={dis} value={p.page.fontFamily} onChange={(e) => p.setPage({ fontFamily: e.target.value })}>
                {p.fonts.map((f) => (
                  <option key={f} value={f}>
                    {f}
                  </option>
                ))}
              </Select>
              <Select aria-label="Taille par défaut" className="wd-select wd-size" disabled={dis} value={String(p.page.fontSize)} onChange={(e) => p.setPage({ fontSize: Number(e.target.value) })}>
                {[8, 9, 10, 10.5, 11, 11.5, 12, 13, 14, 15, 16].map((v) => (
                  <option key={v} value={String(v)}>
                    {String(v).replace(".", ",")} pt
                  </option>
                ))}
              </Select>
            </div>
            <div className="wd-row">
              <Select aria-label="Interligne par défaut" className="wd-select" disabled={dis} value={String(p.page.lineHeight)} onChange={(e) => p.setPage({ lineHeight: Number(e.target.value) })}>
                {[...new Set([...LINE_HEIGHTS, 1.25, 1.75, 2.5, p.page.lineHeight])].sort((a, b) => a - b).map((v) => (
                  <option key={v} value={String(v)}>
                    Interligne {String(v).replace(".", ",")}
                  </option>
                ))}
              </Select>
            </div>
          </Group>
          <Group label="En-tête et pied de page">
            <label className="wd-check">
              <input type="checkbox" disabled={dis} checked={!p.page.hideHeader} onChange={(e) => p.setPage({ hideHeader: !e.target.checked })} />
              En-tête de la société
            </label>
            <label className="wd-check">
              <input type="checkbox" disabled={dis} checked={!p.page.hideFooter} onChange={(e) => p.setPage({ hideFooter: !e.target.checked })} />
              Pied de page légal
            </label>
          </Group>
        </div>
      )}

      {tab === "affichage" && (
        <div className="wd-panel" role="tabpanel" aria-label="Affichage">
          <Group label="Zoom">
            <input type="range" aria-label="Zoom" min={50} max={200} step={10} value={Math.round(p.zoom * 100)} onChange={(e) => p.setZoom(Number(e.target.value) / 100)} />
            <span className="wd-zoom-val">{Math.round(p.zoom * 100)} %</span>
            <Btn label="100 %" wide icon="1:1" onClick={() => p.setZoom(1)} />
            <Btn label="Largeur de page" wide icon="↔" onClick={p.fitWidth} />
          </Group>
          <Group label="Afficher">
            <label className="wd-check">
              <input type="checkbox" checked={p.showRuler} onChange={(e) => p.setShowRuler(e.target.checked)} />
              Règle
            </label>
            <label className="wd-check">
              <input type="checkbox" checked={p.showExamples} onChange={(e) => p.setShowExamples(e.target.checked)} />
              Champs : valeurs d'exemple
            </label>
          </Group>
        </div>
      )}
    </div>
  );
}
