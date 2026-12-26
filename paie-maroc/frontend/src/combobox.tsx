import { useEffect, useId, useMemo, useRef, useState } from "react";
import { useFloatingPlacement } from "./floating-place";
import type { KeyboardEvent } from "react";
import { SuggestValues } from "../wailsjs/go/main/App";
import "./combobox.css";
import { t } from "./i18n";

/**
 * Free-text fields whose values repeat across records (SuggestValues on the
 * Go side). Unique identifiers (CIN, CNSS, RIB, ICE, matricule) and personal
 * data are never suggested.
 */
export type SuggestionKind =
  | "jobTitle"
  | "department"
  | "bankName"
  | "payItemLabel"
  | "leaveNote"
  | "signatoryName"
  | "signatoryTitle"
  | "city"
  | "nationality"
  | "category"
  | "costCenter";

const isNative = () => Boolean((window as unknown as { go?: unknown }).go);
const CACHE_MS = 60_000;
const cache = new Map<string, { at: number; values: string[] }>();

/** Clears cached suggestions (after a save, and between tests). */
export function resetSuggestionCache() {
  cache.clear();
}

/** Lower case without accents, for « as you type » matching. */
export function foldText(value: string): string {
  return value.normalize("NFD").replace(/[̀-ͯ]/g, "").toLowerCase().trim();
}

/** Starts-with matches first, then contains; original order kept otherwise. */
export function filterChoices<T>(items: T[], query: string, text: (item: T) => string): T[] {
  const needle = foldText(query);
  if (!needle) return items;
  const starts: T[] = [];
  const contains: T[] = [];
  for (const item of items) {
    const folded = foldText(text(item));
    if (folded.startsWith(needle)) starts.push(item);
    else if (folded.includes(needle)) contains.push(item);
  }
  return [...starts, ...contains];
}

async function loadSuggestions(kind: SuggestionKind, query: string): Promise<string[]> {
  const key = `${kind}\u0000${foldText(query)}`;
  const hit = cache.get(key);
  if (hit && Date.now() - hit.at < CACHE_MS) return hit.values;
  const values = (await SuggestValues(kind, query, 8)) ?? [];
  cache.set(key, { at: Date.now(), values });
  return values;
}

/**
 * Suggestions for kind, debounced; one request in flight per field and
 * stale replies dropped. Static options (if any) are merged after.
 */
function useSuggestions(kind: SuggestionKind | undefined, query: string, active: boolean, extra: string[] = []) {
  const [values, setValues] = useState<string[]>([]);
  const sequence = useRef(0);
  const inFlight = useRef(false);
  const pending = useRef<string | null>(null);
  useEffect(() => {
    if (!active || !kind || !isNative()) return;
    let cancelled = false;
    const run = (text: string) => {
      if (inFlight.current) {
        pending.current = text; // latest query wins once the current reply arrives
        return;
      }
      inFlight.current = true;
      const ticket = ++sequence.current;
      loadSuggestions(kind, text)
        .then((result) => {
          if (!cancelled && ticket === sequence.current) setValues(result);
        })
        .catch(() => undefined)
        .finally(() => {
          inFlight.current = false;
          const next = pending.current;
          pending.current = null;
          if (next !== null && !cancelled) run(next);
        });
    };
    const timer = window.setTimeout(() => run(query), 150);
    return () => {
      cancelled = true;
      window.clearTimeout(timer);
    };
  }, [kind, query, active]);
  return useMemo(() => {
    const seen = new Set<string>();
    const merged: string[] = [];
    for (const value of [...values, ...filterChoices(extra, query, (item) => item)]) {
      const key = foldText(value);
      if (!key || seen.has(key)) continue;
      seen.add(key);
      merged.push(value);
    }
    return merged;
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [values, query, extra.join("\u0000")]);
}

type ListKeys = {
  open: boolean;
  count: number;
  active: number;
  setActive: (index: number) => void;
  setOpen: (open: boolean) => void;
  choose: (index: number) => void;
};

/** Arrow keys move, Enter picks (without submitting the form), Escape closes the list only. */
function handleListKeys(event: KeyboardEvent<HTMLInputElement>, keys: ListKeys) {
  const { open, count, active, setActive, setOpen, choose } = keys;
  if (event.key === "ArrowDown" || event.key === "ArrowUp") {
    if (count === 0) return;
    event.preventDefault();
    if (!open) {
      setOpen(true);
      setActive(event.key === "ArrowDown" ? 0 : count - 1);
      return;
    }
    const step = event.key === "ArrowDown" ? 1 : -1;
    setActive((active + step + count) % count);
  } else if (event.key === "Enter" && open && active >= 0 && active < count) {
    event.preventDefault();
    choose(active);
  } else if (event.key === "Escape" && open) {
    // preventDefault tells the dialog manager the key is handled.
    event.preventDefault();
    event.stopPropagation();
    setOpen(false);
  } else if (event.key === "Tab") {
    setOpen(false);
  }
}

function SuggestionList({
  id,
  items,
  active,
  choose,
  setActive,
}: {
  id: string;
  items: { key: string; label: string; hint?: string }[];
  active: number;
  choose: (index: number) => void;
  setActive: (index: number) => void;
}) {
  // Inside the window, above the field when the room below is short.
  const ref = useRef<HTMLUListElement>(null);
  useFloatingPlacement(true, ref, undefined, { gap: 4, matchWidth: true });
  return (
    <ul ref={ref} className="pm-combo-list" role="listbox" id={id}>
      {items.map((item, index) => (
        <li
          key={item.key}
          id={`${id}-${index}`}
          role="option"
          aria-selected={index === active}
          className={index === active ? "active" : ""}
          // Keep the focus in the input: the choice is applied on mouse down.
          onMouseDown={(event) => {
            event.preventDefault();
            choose(index);
          }}
          onMouseEnter={() => setActive(index)}
        >
          <span>{item.label}</span>
          {item.hint && <small>{item.hint}</small>}
        </li>
      ))}
    </ul>
  );
}

export type ComboboxProps = {
  label: string;
  value: string;
  set: (value: string) => void;
  /** Values already in the database for this field. */
  kind?: SuggestionKind;
  /** Extra fixed choices (merged after database values). */
  options?: string[];
  name?: string;
  hint?: string;
  error?: string;
  placeholder?: string;
  maxLength?: number;
  required?: boolean;
  compact?: boolean;
  readOnly?: boolean;
  disabled?: boolean;
  onBlur?: () => void;
  /** Input only (tables): label becomes aria-label. */
  bare?: boolean;
};

/** Text input that suggests values already used (most frequent first). */
export function Combobox({
  label,
  value,
  set,
  kind,
  options,
  name,
  hint,
  error,
  placeholder,
  maxLength,
  required = false,
  compact = false,
  readOnly = false,
  disabled = false,
  onBlur,
  bare = false,
}: ComboboxProps) {
  const id = useId();
  const listId = `${id}-list`;
  const [focused, setFocused] = useState(false);
  const [open, setOpen] = useState(false);
  const [active, setActive] = useState(-1);
  const suggestions = useSuggestions(kind, value, focused && !readOnly && !disabled, options);
  // The exact value already typed is not worth suggesting.
  const items = suggestions.filter((item) => item !== value);
  const visible = open && focused && items.length > 0;
  useEffect(() => {
    setActive(-1);
  }, [items.length, value]);
  const choose = (index: number) => {
    const picked = items[index];
    if (picked === undefined) return;
    set(picked);
    setOpen(false);
  };
  const input = (
    <input
      id={id}
      name={name}
      value={value}
      onChange={(event) => {
        set(event.target.value);
        setOpen(true);
      }}
      onFocus={() => {
        setFocused(true);
        setOpen(true);
      }}
      onBlur={() => {
        setFocused(false);
        setOpen(false);
        onBlur?.();
      }}
      onKeyDown={(event) => handleListKeys(event, { open: visible, count: items.length, active, setActive, setOpen, choose })}
      placeholder={placeholder}
      maxLength={maxLength}
      required={required}
      readOnly={readOnly}
      disabled={disabled}
      autoComplete="off"
      role="combobox"
      aria-label={bare ? label : undefined}
      aria-autocomplete="list"
      aria-expanded={visible}
      aria-controls={listId}
      aria-activedescendant={visible && active >= 0 ? `${listId}-${active}` : undefined}
      aria-invalid={Boolean(error)}
      aria-describedby={error ? `${id}-error` : undefined}
    />
  );
  const list = visible && (
    <SuggestionList id={listId} items={items.map((item) => ({ key: item, label: item }))} active={active} choose={choose} setActive={setActive} />
  );
  if (bare)
    return (
      <span className="pm-combo pm-combo-bare">
        {input}
        {list}
      </span>
    );
  return (
    <label className={`field pm-control pm-combo ${compact ? "compact-control" : ""} ${error ? "invalid" : ""}`} htmlFor={id}>
      <span className="control-label">
        {label}
        {hint && <small>{hint}</small>}
      </span>
      <span className="control-shell">
        {input}
        {list}
      </span>
      {error && (
        <small className="field-error" id={`${id}-error`}>
          {error}
        </small>
      )}
    </label>
  );
}

export type SelectOption = { value: string; label: string; hint?: string };

/** Employee picker options (name, matricule as hint); emptyLabel adds a "" choice first. */
export function employeeOptions(
  employees: { id: string; firstName: string; lastName: string }[],
  emptyLabel?: string,
): SelectOption[] {
  const options = employees.map((e) => ({ value: e.id, label: `${e.firstName} ${e.lastName}`.trim() || e.id, hint: e.id }));
  return emptyLabel === undefined ? options : [{ value: "", label: emptyLabel }, ...options];
}

/**
 * Searchable select for entity pickers (employees, sites…): type to filter,
 * arrows + Enter to pick. The value is always one of the options.
 */
export function SearchSelect({
  label,
  value,
  set,
  options,
  name,
  hint,
  placeholder = t("common.searchEllipsis"),
  required = false,
  compact = false,
  disabled = false,
  error,
}: {
  label: string;
  value: string;
  set: (value: string) => void;
  options: SelectOption[];
  name?: string;
  hint?: string;
  placeholder?: string;
  required?: boolean;
  compact?: boolean;
  disabled?: boolean;
  /** Form-level message (form-validation.ts), under the control. */
  error?: string;
}) {
  const id = useId();
  const listId = `${id}-list`;
  const selected = options.find((option) => option.value === value);
  const [query, setQuery] = useState<string | null>(null);
  const [open, setOpen] = useState(false);
  const [active, setActive] = useState(-1);
  const items = useMemo(
    () => (query === null ? options : filterChoices(options, query, (option) => `${option.label} ${option.hint ?? ""} ${option.value}`)).slice(0, 200),
    [options, query],
  );
  const visible = open && items.length > 0;
  const choose = (index: number) => {
    const picked = items[index];
    if (!picked) return;
    set(picked.value);
    setQuery(null);
    setOpen(false);
  };
  return (
    <label className={`field pm-control pm-combo select-control ${compact ? "compact-control" : ""} ${error ? "invalid" : ""}`} htmlFor={id}>
      <span className="control-label">
        {label}
        {hint && <small>{hint}</small>}
      </span>
      <span className="control-shell">
        <input
          id={id}
          name={name}
          value={query ?? (selected && selected.value !== "" ? selected.label : "")}
          placeholder={selected ? selected.label : placeholder}
          onChange={(event) => {
            setQuery(event.target.value);
            setOpen(true);
            setActive(0);
          }}
          // Plain focus (Tab, autofocus) keeps the list closed so it never covers
          // the next fields; typing, a click or ArrowDown opens it.
          onFocus={(event) => event.target.select()}
          onMouseDown={() => {
            setOpen(true);
            setActive(Math.max(0, options.findIndex((option) => option.value === value)));
          }}
          onBlur={() => {
            setQuery(null);
            setOpen(false);
          }}
          onKeyDown={(event) => handleListKeys(event, { open: visible, count: items.length, active, setActive, setOpen, choose })}
          required={required}
          disabled={disabled}
          autoComplete="off"
          role="combobox"
          aria-autocomplete="list"
          aria-expanded={visible}
          aria-controls={listId}
          aria-activedescendant={visible && active >= 0 ? `${listId}-${active}` : undefined}
          aria-invalid={Boolean(error)}
          aria-describedby={error ? `${id}-error` : undefined}
        />
        {visible && (
          <SuggestionList
            id={listId}
            items={items.map((option) => ({ key: option.value || "\u0000empty", label: option.label, hint: option.hint }))}
            active={active}
            choose={choose}
            setActive={setActive}
          />
        )}
      </span>
      {error && (
        <small className="field-error" id={`${id}-error`}>
          {error}
        </small>
      )}
    </label>
  );
}
