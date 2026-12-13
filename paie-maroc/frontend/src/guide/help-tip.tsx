// « ? » button next to a complex field: opens a short explanation.
// aria-expanded / aria-controls, Esc or a click outside closes and returns
// focus to the button.
import { useEffect, useId, useRef, useState } from "react";
import { HELP_TEXTS } from "./help-texts";
import type { HelpTopic } from "./help-texts";

export function HelpTip({ topic, label }: { topic: HelpTopic; label?: string }) {
  const [open, setOpen] = useState(false);
  const id = useId();
  const root = useRef<HTMLSpanElement>(null);
  const button = useRef<HTMLButtonElement>(null);
  const help = HELP_TEXTS[topic];

  useEffect(() => {
    if (!open) return;
    const onKey = (event: KeyboardEvent) => {
      if (event.key === "Escape") {
        event.stopPropagation();
        setOpen(false);
        button.current?.focus();
      }
    };
    const onPointer = (event: MouseEvent) => {
      if (!root.current?.contains(event.target as Node)) setOpen(false);
    };
    document.addEventListener("keydown", onKey, true);
    document.addEventListener("mousedown", onPointer);
    return () => {
      document.removeEventListener("keydown", onKey, true);
      document.removeEventListener("mousedown", onPointer);
    };
  }, [open]);

  return (
    <span className="help-tip" ref={root}>
      <button
        ref={button}
        type="button"
        className="help-tip-button"
        aria-expanded={open}
        aria-controls={`${id}-help`}
        aria-label={label ?? `Aide : ${help.title}`}
        onClick={(event) => {
          event.preventDefault();
          event.stopPropagation();
          setOpen((value) => !value);
        }}
      >
        ?
      </button>
      {open && (
        <span className="help-tip-popover" id={`${id}-help`} role="note" aria-label={help.title}>
          <strong>{help.title}</strong>
          {help.body.map((paragraph) => (
            <span className="help-tip-line" key={paragraph}>
              {paragraph}
            </span>
          ))}
        </span>
      )}
    </span>
  );
}
