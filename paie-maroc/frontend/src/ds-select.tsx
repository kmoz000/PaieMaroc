import {
  Children,
  isValidElement,
  useCallback,
  useEffect,
  useId,
  useLayoutEffect,
  useRef,
  useState,
  type CSSProperties,
  type KeyboardEvent,
  type ReactElement,
  type ReactNode,
  type SelectHTMLAttributes,
} from "react";
import { createPortal } from "react-dom";
import "./ds-select.css";

/**
 * Design-system select: a drop-in replacement for <select>. It renders the
 * Radex trigger and list (no system menu), and keeps a hidden native <select>
 * holding the same <option> children, so:
 *   - existing `onChange={(e) => … e.target.value}` handlers keep working
 *     (choosing an item sets the native value and fires a real change event);
 *   - <label htmlFor>, `name`, `required` and form data behave as before;
 *   - tests can still `fireEvent.change` the labelled native select.
 * The list is portalled to <body> with fixed positioning, so dialogs and
 * scrolling panels never clip it; it opens upwards when there is no room.
 */

type Item = { value: string; label: string; disabled: boolean; group?: string; lang?: string };

function textOf(node: ReactNode): string {
  if (node == null || typeof node === "boolean") return "";
  if (typeof node === "string" || typeof node === "number") return String(node);
  if (Array.isArray(node)) return node.map(textOf).join("");
  if (isValidElement(node)) return textOf((node.props as { children?: ReactNode }).children);
  return "";
}

function collect(children: ReactNode, group?: string, out: Item[] = []): Item[] {
  Children.forEach(children, (child) => {
    if (!isValidElement(child)) return;
    const el = child as ReactElement<{ children?: ReactNode; value?: unknown; disabled?: boolean; label?: string; lang?: string }>;
    if (el.type === "option") {
      const label = textOf(el.props.children);
      out.push({
        value: el.props.value === undefined ? label : String(el.props.value),
        label,
        disabled: !!el.props.disabled,
        group,
        lang: el.props.lang,
      });
    } else if (el.type === "optgroup") {
      collect(el.props.children, el.props.label, out);
    } else {
      // Fragments and wrappers.
      collect(el.props.children, group, out);
    }
  });
  return out;
}

export type SelectProps = SelectHTMLAttributes<HTMLSelectElement> & { children?: ReactNode };

export function Select({ children, className = "", style, disabled, title, ...native }: SelectProps) {
  const items = collect(children);
  const nativeRef = useRef<HTMLSelectElement>(null);
  const trigger = useRef<HTMLButtonElement>(null);
  const list = useRef<HTMLUListElement>(null);
  const listId = useId();
  const [value, setValue] = useState<string>(() =>
    native.value !== undefined ? String(native.value) : native.defaultValue !== undefined ? String(native.defaultValue) : items[0]?.value ?? "",
  );
  const [open, setOpen] = useState(false);
  const [active, setActive] = useState(0);
  const [place, setPlace] = useState<CSSProperties>({});
  const [label, setLabel] = useState<string | undefined>(undefined);
  const typed = useRef({ text: "", at: 0 });

  // Controlled: follow the prop. Uncontrolled: read the native element.
  useLayoutEffect(() => {
    const current = native.value !== undefined ? String(native.value) : nativeRef.current?.value ?? "";
    setValue(current);
  });

  // Accessible name: aria-label, else the <label> of the native select.
  useLayoutEffect(() => {
    if (native["aria-label"]) return setLabel(native["aria-label"]);
    const labels = nativeRef.current?.labels;
    const text = labels && labels.length ? labels[0].textContent?.trim() : undefined;
    setLabel(text || undefined);
  }, [native["aria-label"]]);

  const selectedIndex = items.findIndex((item) => item.value === value);
  const selected = selectedIndex >= 0 ? items[selectedIndex] : undefined;

  const position = useCallback(() => {
    const box = trigger.current?.getBoundingClientRect();
    if (!box) return;
    const gap = 6;
    const below = window.innerHeight - box.bottom - gap - 8;
    const above = box.top - gap - 8;
    const up = below < 220 && above > below;
    const maxHeight = Math.max(140, Math.min(360, up ? above : below));
    setPlace({
      position: "fixed",
      left: Math.round(box.left),
      minWidth: Math.round(box.width),
      maxHeight,
      ...(up ? { bottom: Math.round(window.innerHeight - box.top + gap) } : { top: Math.round(box.bottom + gap) }),
    });
  }, []);

  useEffect(() => {
    if (!open) return;
    position();
    const onScroll = (event: Event) => {
      if (list.current && event.target instanceof Node && list.current.contains(event.target)) return;
      position();
    };
    const onDown = (event: MouseEvent) => {
      const target = event.target as Node;
      if (!trigger.current?.contains(target) && !list.current?.contains(target)) setOpen(false);
    };
    window.addEventListener("resize", position);
    window.addEventListener("scroll", onScroll, true);
    document.addEventListener("mousedown", onDown);
    return () => {
      window.removeEventListener("resize", position);
      window.removeEventListener("scroll", onScroll, true);
      document.removeEventListener("mousedown", onDown);
    };
  }, [open, position]);

  useEffect(() => {
    if (open) list.current?.querySelector<HTMLElement>(`[data-index="${active}"]`)?.scrollIntoView({ block: "nearest" });
  }, [open, active]);

  const enabledFrom = (start: number, step: 1 | -1) => {
    for (let i = 0, n = start; i < items.length; i += 1, n = (n + step + items.length) % items.length) {
      if (!items[n].disabled) return n;
    }
    return start;
  };

  const show = () => {
    if (disabled || items.length === 0) return;
    setActive(selectedIndex >= 0 ? selectedIndex : enabledFrom(0, 1));
    setOpen(true);
  };

  const choose = (index: number) => {
    const item = items[index];
    setOpen(false);
    trigger.current?.focus();
    if (!item || item.disabled || item.value === value) return;
    const el = nativeRef.current;
    if (!el) return;
    // Set through the prototype setter so React sees a real change event.
    Object.getOwnPropertyDescriptor(HTMLSelectElement.prototype, "value")?.set?.call(el, item.value);
    el.dispatchEvent(new Event("change", { bubbles: true }));
    if (native.value === undefined) setValue(item.value);
  };

  const typeAhead = (key: string) => {
    const now = Date.now();
    typed.current.text = now - typed.current.at > 700 ? key : typed.current.text + key;
    typed.current.at = now;
    const needle = typed.current.text.toLocaleLowerCase();
    const start = open ? active : Math.max(0, selectedIndex);
    for (let i = 1; i <= items.length; i += 1) {
      const n = (start + (typed.current.text.length > 1 ? i - 1 : i)) % items.length;
      if (!items[n].disabled && items[n].label.toLocaleLowerCase().startsWith(needle)) {
        if (open) setActive(n);
        else choose(n);
        return;
      }
    }
  };

  const onKeyDown = (event: KeyboardEvent<HTMLButtonElement>) => {
    const last = items.length - 1;
    if (!open) {
      if (["ArrowDown", "ArrowUp", "Enter", " "].includes(event.key)) {
        event.preventDefault();
        show();
      } else if (event.key?.length === 1 && !event.ctrlKey && !event.metaKey && !event.altKey) {
        typeAhead(event.key);
      }
      return;
    }
    switch (event.key) {
      case "ArrowDown":
        setActive((i) => enabledFrom(i >= last ? 0 : i + 1, 1));
        break;
      case "ArrowUp":
        setActive((i) => enabledFrom(i <= 0 ? last : i - 1, -1));
        break;
      case "Home":
        setActive(enabledFrom(0, 1));
        break;
      case "End":
        setActive(enabledFrom(last, -1));
        break;
      case "Enter":
      case " ":
        choose(active);
        break;
      case "Escape":
        setOpen(false);
        break;
      case "Tab":
        setOpen(false);
        return;
      default:
        if (event.key?.length === 1 && !event.ctrlKey && !event.metaKey && !event.altKey) typeAhead(event.key);
        return;
    }
    event.preventDefault();
    event.stopPropagation();
  };

  const small = /\bwd-select\b/.test(className);
  let lastGroup: string | undefined;

  return (
    <span className={`ds-select${small ? " small" : ""}${open ? " open" : ""}${disabled ? " disabled" : ""} ${className}`.trim()} style={style}>
      <select
        {...native}
        ref={nativeRef}
        disabled={disabled}
        className="ds-select-native"
        tabIndex={-1}
        aria-hidden="true"
        onFocus={() => trigger.current?.focus()}
      >
        {children}
      </select>
      <button
        ref={trigger}
        type="button"
        role="combobox"
        className="ds-select-trigger"
        aria-label={label}
        aria-haspopup="listbox"
        aria-expanded={open}
        aria-controls={open ? listId : undefined}
        aria-activedescendant={open ? `${listId}-${active}` : undefined}
        aria-invalid={native["aria-invalid"]}
        aria-describedby={native["aria-describedby"]}
        aria-required={native.required || undefined}
        disabled={disabled}
        title={title}
        onClick={() => (open ? setOpen(false) : show())}
        onKeyDown={onKeyDown}
      >
        <span className="ds-select-value" lang={selected?.lang}>
          {selected?.label ?? ""}
        </span>
        <span className="ds-select-chevron" aria-hidden="true">
          <i />
        </span>
      </button>
      {open &&
        createPortal(
          <ul ref={list} id={listId} role="listbox" aria-label={label} className="ds-select-list" style={place}>
            {items.map((item, index) => {
              const heading = item.group && item.group !== lastGroup ? item.group : null;
              lastGroup = item.group;
              return [
                heading && (
                  <li key={`g-${heading}-${index}`} className="ds-select-group" role="presentation">
                    {heading}
                  </li>
                ),
                <li
                  key={`${item.value}-${index}`}
                  id={`${listId}-${index}`}
                  data-index={index}
                  role="option"
                  lang={item.lang}
                  aria-selected={item.value === value}
                  aria-disabled={item.disabled || undefined}
                  className={`ds-select-option${index === active ? " active" : ""}`}
                  onMouseMove={() => !item.disabled && setActive(index)}
                  onMouseDown={(event) => event.preventDefault()}
                  onClick={() => choose(index)}
                >
                  <span className="ds-select-option-label">{item.label || " "}</span>
                  {item.value === value && (
                    <svg className="ds-select-check" viewBox="0 0 24 24" width="15" height="15" aria-hidden="true" focusable="false">
                      <path d="m5 12.5 4.5 4.5L19 7.5" fill="none" stroke="currentColor" strokeWidth="2.2" strokeLinecap="round" strokeLinejoin="round" />
                    </svg>
                  )}
                </li>,
              ];
            })}
          </ul>,
          document.body,
        )}
    </span>
  );
}
