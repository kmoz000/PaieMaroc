// Read-only rendering of a designed header/footer band (frames.ts), at 100 %
// (1 mm = MM px). Used by the document template editor to show the real
// header and footer around the page body.
import type { CSSProperties } from "react";
import { MM, toStorageHtml } from "./helpers";
import { placed, pngSize, type Frame } from "./frames";
import "./header-footer-editor.css";

/** Static HTML of a text box: sanitized, fields shown with their values. */
// Same line rules as the PDF writer (hrdocs.frameBox): a paragraph made only
// of fields that are empty is dropped; an empty paragraph keeps its line.
export function staticHtml(html: string, values: Record<string, string>): string {
  const clean = toStorageHtml(html || "");
  const doc = new DOMParser().parseFromString(`<body>${clean}</body>`, "text/html");
  doc.body.querySelectorAll<HTMLElement>("p, h1, h2, h3, li").forEach((block) => {
    const fields = block.querySelectorAll<HTMLElement>("[data-placeholder]");
    fields.forEach((el) => {
      const key = el.getAttribute("data-placeholder") ?? "";
      el.textContent = values[key] ?? `{{${key}}}`;
      el.className = "hf-field";
    });
    const text = (block.textContent ?? "").replace(/[—–\-·,:|/\s]/g, "");
    if (fields.length && !text) block.remove();
    else if (!block.textContent) block.appendChild(doc.createElement("br"));
  });
  return doc.body.innerHTML;
}

export function FrameBandView({
  frame,
  top,
  values,
  pageW,
  left,
  right,
  className = "",
}: {
  frame: Frame;
  top: number; // mm from the page top
  values: Record<string, string>;
  pageW: number; // mm
  left: number; // mm (page margins: anchors)
  right: number;
  className?: string;
}) {
  return (
    <div className={`hf-static ${className}`} aria-hidden="true">
      {[...frame.items]
        .sort((a, b) => a.z - b.z)
        .map((item) => {
          const p = placed(item, pageW, left, right);
          const style: CSSProperties = { position: "absolute", left: p.x * MM, top: (top + item.y) * MM, width: p.w * MM, height: item.h * MM, zIndex: 10 + item.z };
          if (item.kind === "line") {
            const border = `${Math.max(item.thickness || 0.3, 0.1) * MM}px solid ${item.color || "#02522a"}`;
            return item.orientation === "v" ? (
              <span key={item.id} style={{ ...style, width: 0, borderLeft: border }} />
            ) : (
              <span key={item.id} style={{ ...style, height: 0, borderTop: border }} />
            );
          }
          if (item.kind === "image") {
            if (!item.image || !pngSize(item.image)) return null;
            const cl = (item.cropLeft ?? 0) / 100, cr = (item.cropRight ?? 0) / 100, ct = (item.cropTop ?? 0) / 100, cb = (item.cropBottom ?? 0) / 100;
            const vw = Math.max(0.01, 1 - cl - cr), vh = Math.max(0.01, 1 - ct - cb);
            return (
              <span key={item.id} className="hf-image-clip" style={style}>
                <img alt="" src={`data:image/png;base64,${item.image}`} style={{ width: `${100 / vw}%`, height: `${100 / vh}%`, left: `${(-cl / vw) * 100}%`, top: `${(-ct / vh) * 100}%` }} />
              </span>
            );
          }
          const cells = item.kind === "columns" ? item.columns ?? [] : [{ weight: 1, html: item.html ?? "" }];
          const justify = item.valign === "middle" ? "center" : item.valign === "bottom" ? "flex-end" : "flex-start";
          return (
            <span
              key={item.id}
              className={`hf-box${item.kind === "columns" ? " hf-columns" : ""}`}
              style={{
                ...style,
                padding: (item.padding ?? 0) * MM,
                border: item.border ? `${item.border * MM}px solid ${item.borderColor || "#c9cfdb"}` : undefined,
                background: item.background || undefined,
                justifyContent: justify,
              }}
            >
              {cells.map((cell, n) => (
                <span key={n} className="hf-cell" style={{ flex: `${cell.weight} 1 0`, justifyContent: justify }}>
                  <span className="hf-rich" dangerouslySetInnerHTML={{ __html: staticHtml(cell.html, values) }} />
                </span>
              ))}
            </span>
          );
        })}
    </div>
  );
}
