// One field to find and choose a collaborator: type, the matches drop down
// under the field, click (or ↑ ↓ + Entrée) to choose. Replaces the
// « Rechercher » input + separate <select> pair, where a search could match
// while the select still showed nothing chosen.
import { useEffect, useId, useRef, useState } from "react";
import { useFloatingPlacement } from "./floating-place";
import type { KeyboardEvent } from "react";
import { t } from "./i18n";

export type PickerEmployee = { id: string; firstName: string; lastName: string; cin?: string; cnss?: string };

const labelOf = (e: PickerEmployee) => `${e.lastName} ${e.firstName}`.trim();

export function EmployeePicker({
  label,
  placeholder,
  query,
  setQuery,
  matches,
  selected,
  onSelect,
  maxShown = 50,
}: {
  /** Accessible name; the group title above is the visible label. */
  label: string;
  placeholder: string;
  query: string;
  setQuery: (value: string) => void;
  /** Employees matching `query` (filtered by the caller). */
  matches: PickerEmployee[];
  selected: PickerEmployee | undefined;
  onSelect: (id: string) => void;
  maxShown?: number;
}) {
  const id = useId();
  const [open, setOpen] = useState(false);
  const [active, setActive] = useState(0);
  const listRef = useRef<HTMLUListElement>(null);
  const fieldRef = useRef<HTMLDivElement>(null);
  // Inside the window, above the field when the room below is short.
  useFloatingPlacement(open, listRef, fieldRef, { gap: 4, matchWidth: true });
  const shown = matches.slice(0, maxShown);

  useEffect(() => setActive(0), [query]);
  useEffect(() => {
    listRef.current?.querySelector<HTMLElement>(`[data-index="${active}"]`)?.scrollIntoView?.({ block: "nearest" });
  }, [active]);

  const choose = (employee: PickerEmployee) => {
    onSelect(employee.id);
    setQuery("");
    setOpen(false);
  };

  const onKeyDown = (event: KeyboardEvent<HTMLInputElement>) => {
    if (event.key === "ArrowDown") {
      event.preventDefault();
      setOpen(true);
      setActive((i) => Math.min(i + 1, shown.length - 1));
    } else if (event.key === "ArrowUp") {
      event.preventDefault();
      setActive((i) => Math.max(i - 1, 0));
    } else if (event.key === "Enter" && open && shown[active]) {
      event.preventDefault();
      choose(shown[active]);
    } else if (event.key === "Escape") {
      setOpen(false);
    }
  };

  // While the user is not typing, the field shows the chosen collaborator.
  const display = open || query ? query : selected ? `${labelOf(selected)} · ${selected.id}` : "";

  return (
    <div className="employee-picker">
      <label className="visually-hidden" htmlFor={id}>
        {label}
      </label>
      <div ref={fieldRef} className="search-control">
        <svg viewBox="0 0 24 24" width="15" height="15" aria-hidden="true" focusable="false">
          <circle cx="11" cy="11" r="6.5" fill="none" stroke="currentColor" strokeWidth="2" />
          <path d="m16 16 4.5 4.5" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" />
        </svg>
        <input
          id={id}
          role="combobox"
          aria-expanded={open}
          aria-controls={`${id}-list`}
          aria-autocomplete="list"
          aria-activedescendant={open && shown[active] ? `${id}-opt-${active}` : undefined}
          autoComplete="off"
          spellCheck={false}
          value={display}
          placeholder={placeholder}
          onFocus={() => setOpen(true)}
          onBlur={() => setOpen(false)}
          onChange={(event) => {
            setQuery(event.target.value);
            setOpen(true);
          }}
          onKeyDown={onKeyDown}
        />
      </div>
      {open && (
        <ul className="employee-picker-list" role="listbox" id={`${id}-list`} aria-label={label} ref={listRef}>
          {shown.length === 0 ? (
            <li className="employee-picker-empty" role="presentation">
              {t("picker.aucunCollaborateur")}
            </li>
          ) : (
            shown.map((employee, index) => (
              <li
                key={employee.id}
                id={`${id}-opt-${index}`}
                data-index={index}
                role="option"
                aria-selected={selected?.id === employee.id}
                className={index === active ? "is-active" : undefined}
                // mousedown, not click: it runs before the input's blur closes the list.
                onMouseDown={(event) => {
                  event.preventDefault();
                  choose(employee);
                }}
                onMouseEnter={() => setActive(index)}
              >
                <strong>{labelOf(employee)}</strong>
                <small>
                  {[employee.id, employee.cin, employee.cnss && `CNSS ${employee.cnss}`].filter(Boolean).join(" · ")}
                </small>
              </li>
            ))
          )}
          {matches.length > shown.length && (
            <li className="employee-picker-more" role="presentation">
              {t("picker.affinez", { count: matches.length - shown.length })}
            </li>
          )}
        </ul>
      )}
    </div>
  );
}
