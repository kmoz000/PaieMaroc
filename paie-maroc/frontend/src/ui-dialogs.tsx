// In-app confirm/prompt dialogs — a styled replacement for window.confirm and
// window.prompt (which render the native "wails.localhost says" chrome). Mount
// <DialogHost/> once at the app root; call confirmDialog()/promptDialog() from
// anywhere and await the result.
import { useEffect, useState } from "react";
import { t } from "./i18n";

type ConfirmOpts = {
  message: string;
  title?: string;
  confirmLabel?: string;
  cancelLabel?: string;
  danger?: boolean;
};
type PromptOpts = {
  message: string;
  title?: string;
  defaultValue?: string;
  placeholder?: string;
  confirmLabel?: string;
  cancelLabel?: string;
};

type Request = {
  id: number;
  kind: "confirm" | "prompt";
  opts: ConfirmOpts & PromptOpts;
  resolve: (value: boolean | string | null) => void;
};

let seq = 0;
let queue: Request[] = [];
let notify: ((req: Request | null) => void) | null = null;

function enqueue(req: Omit<Request, "id">): void {
  const full: Request = { ...req, id: ++seq };
  queue.push(full);
  if (queue.length === 1) notify?.(full);
}

function advance(): void {
  queue.shift();
  notify?.(queue[0] ?? null);
}

/** Styled replacement for window.confirm. Resolves true on confirm. */
export function confirmDialog(opts: ConfirmOpts): Promise<boolean> {
  return new Promise((resolve) => enqueue({ kind: "confirm", opts, resolve: (v) => resolve(v === true) }));
}

/** Styled replacement for window.prompt. Resolves the text, or null if cancelled. */
export function promptDialog(opts: PromptOpts): Promise<string | null> {
  return new Promise((resolve) => enqueue({ kind: "prompt", opts, resolve: (v) => resolve(typeof v === "string" ? v : null) }));
}

/** Renders the queued dialog. Mount exactly once, near the app root. */
export function DialogHost() {
  const [req, setReq] = useState<Request | null>(queue[0] ?? null);
  const [value, setValue] = useState("");

  useEffect(() => {
    notify = (next) => {
      setReq(next);
      if (next?.kind === "prompt") setValue(next.opts.defaultValue ?? "");
    };
    notify(queue[0] ?? null);
    return () => {
      notify = null;
    };
  }, []);

  if (!req) return null;

  const close = (result: boolean | string | null) => {
    req.resolve(result);
    advance();
  };
  const onConfirm = () => close(req.kind === "prompt" ? value : true);
  const onCancel = () => close(req.kind === "prompt" ? null : false);

  return (
    <div
      className="backdrop"
      role="alertdialog"
      aria-modal="true"
      aria-label={req.opts.title || req.opts.message}
      onMouseDown={(event) => {
        if (event.target === event.currentTarget) onCancel();
      }}
    >
      <div className="dialog compact" onMouseDown={(event) => event.stopPropagation()}>
        {req.opts.title && (
          <div className="dialog-head">
            <h2>{req.opts.title}</h2>
          </div>
        )}
        <p className="dialog-intro">{req.opts.message}</p>
        {req.kind === "prompt" && (
          <input
            autoFocus
            value={value}
            placeholder={req.opts.placeholder}
            onChange={(event) => setValue(event.target.value)}
            onKeyDown={(event) => {
              if (event.key === "Enter") onConfirm();
            }}
          />
        )}
        <div className="dialog-actions split">
          <button type="button" className="button secondary" onClick={onCancel}>
            {req.opts.cancelLabel || t("common.cancel")}
          </button>
          <button
            type="button"
            className={`button ${req.opts.danger ? "danger" : "primary"}`}
            autoFocus={req.kind !== "prompt"}
            onClick={onConfirm}
          >
            {req.opts.confirmLabel || t("common.continue")}
          </button>
        </div>
      </div>
    </div>
  );
}
