// Reusable local edit-history engine for Radex Paie (undo / redo).
//
// This is the LOCAL foundation. A later "Modifications" settings tab (which may
// show changes across branches / clones) is meant to build on top of it, so the
// public surface is deliberately small and JSON-serializable.
//
// Three layers, each usable on its own:
//   1. A pure reducer (`historyReducer`) that owns a single timeline + cursor.
//      Undo/redo/coalesce/bounds live here and are tested directly.
//   2. `useHistory<T>()` — a React hook wrapping that reducer. The engine for
//      one editable screen: push snapshots, undo/redo/jumpTo, canUndo/canRedo,
//      and the ordered list of entries for rendering a changes timeline.
//   3. `UndoRedoProvider` + `useRegisterHistory` — a single app-wide keyboard
//      listener (Ctrl+Z / Ctrl+Y / Ctrl+Shift+Z) that routes to the most
//      recently mounted screen that registered a history, while never hijacking
//      the native undo of a text input / textarea / contentEditable editor.
//
// ----------------------------------------------------------------------------
// FOR THE "MODIFICATIONS" TAB AGENT
// ----------------------------------------------------------------------------
// - Each change is a `HistoryEntry<T>`: { id, state, label, field?, at, author }.
//   `at` is an ISO-8601 UTC string, `author` a placeholder string ("" for the
//   local user until cross-clone identity is wired). The whole entry is plain
//   JSON, so it is safe to diff, serialize, or ship over the relay later.
// - A registered history exposes { id, entries, cursor, canUndo, canRedo,
//   undo, redo, jumpTo } via `useRegisteredHistories()` (read from inside an
//   `UndoRedoProvider`). That is enough to render a per-screen timeline, mark
//   the current point, and let the user jump to any entry.
// - LIMITATION (by design, not persisted): a `useHistory` timeline lives only
//   while its screen is mounted and is capped to `limit` undo steps. There is
//   NO durable store here. If the Modifications tab needs history that survives
//   navigation or syncs across clones, add that persistence layer separately
//   (keep entries UTC + last-writer-wins to match sync-conflict rules) and feed
//   it from these entries; do not try to make this in-memory hook do it.
// ----------------------------------------------------------------------------

import {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useMemo,
  useReducer,
  useRef,
  useState,
  type ReactNode,
} from "react";
import { t } from "./i18n";

// ---------------------------------------------------------------------------
// Entry + public types
// ---------------------------------------------------------------------------

/** One point in an edit history. Plain JSON so it can be listed / serialized. */
export interface HistoryEntry<T> {
  /** Stable unique id for this entry (good React key; stable across jumps). */
  id: string;
  /** Snapshot of the editable state at this point. */
  state: T;
  /** Human-readable description, e.g. "Salaire de base: 3000 → 3200". */
  label: string;
  /** Coalescing key; consecutive edits with the same field merge in-window. */
  field?: string;
  /** When the edit happened, ISO-8601 UTC (matches sync-conflict timestamps). */
  at: string;
  /** Who made it; "" (local user) for now, a placeholder for cross-clone later. */
  author: string;
}

/** Metadata supplied alongside a pushed state. */
export interface PushMeta {
  label?: string;
  field?: string;
  author?: string;
}

export interface UseHistoryOptions {
  /** Max number of *undo steps* kept (so limit + 1 entries). Default 100. */
  limit?: number;
  /** Rapid same-field edits within this many ms coalesce. Default 400. 0 = off. */
  coalesceMs?: number;
  /** Author stamped on entries when PushMeta omits one. Default "". */
  author?: string;
  /** Injectable clock (ms); defaults to Date.now. Lets tests be deterministic. */
  now?: () => number;
  /** Injectable id factory; defaults to a monotonic counter. */
  makeId?: () => string;
}

export interface HistoryApi<T> {
  /** Current state. */
  state: T;
  /** Push a new state. Function form receives the current state. */
  set(next: T | ((prev: T) => T), meta?: PushMeta): void;
  undo(): void;
  redo(): void;
  /** Jump to an entry by index or id. Does not truncate; a later set() does. */
  jumpTo(target: number | string): void;
  /** Replace the baseline and clear the timeline (e.g. after a fresh load). */
  reset(next: T, meta?: PushMeta): void;
  canUndo: boolean;
  canRedo: boolean;
  /** Full ordered timeline, oldest first. For a changes list. */
  entries: HistoryEntry<T>[];
  /** Index of the current entry within `entries`. */
  cursor: number;
}

// ---------------------------------------------------------------------------
// Pure reducer: timeline + cursor. No clock / no randomness inside — the
// dispatching layer supplies `now` and `id`, so StrictMode double-invokes are
// harmless and the whole thing is trivially testable.
// ---------------------------------------------------------------------------

export interface HistoryState<T> {
  entries: HistoryEntry<T>[];
  cursor: number;
  /** True only right after a push at the tip (lets the next edit coalesce). */
  coalescable: boolean;
  limit: number;
  coalesceMs: number;
}

export type HistoryAction<T> =
  | {
      type: "set";
      state: T;
      meta: PushMeta;
      at: string;
      ts: number;
      id: string;
      defaultAuthor: string;
    }
  | { type: "undo" }
  | { type: "redo" }
  | { type: "jump"; target: number | string }
  | {
      type: "reset";
      state: T;
      meta: PushMeta;
      at: string;
      id: string;
      defaultAuthor: string;
    };

function entryTime(entry: HistoryEntry<unknown>): number {
  const ms = Date.parse(entry.at);
  return Number.isNaN(ms) ? 0 : ms;
}

export function initHistory<T>(
  initial: T,
  opts: { limit: number; coalesceMs: number; at: string; id: string; author: string },
): HistoryState<T> {
  const baseline: HistoryEntry<T> = {
    id: opts.id,
    state: initial,
    label: t("history.initial"),
    at: opts.at,
    author: opts.author,
  };
  return {
    entries: [baseline],
    cursor: 0,
    coalescable: false,
    limit: opts.limit,
    coalesceMs: opts.coalesceMs,
  };
}

export function historyReducer<T>(
  state: HistoryState<T>,
  action: HistoryAction<T>,
): HistoryState<T> {
  switch (action.type) {
    case "set": {
      const present = state.entries[state.cursor];
      // Ignore no-op pushes (same reference / value).
      if (present && Object.is(present.state, action.state)) return state;

      const atTip = state.cursor === state.entries.length - 1;
      const field = action.meta.field;
      const author = action.meta.author ?? action.defaultAuthor;
      const next: HistoryEntry<T> = {
        id: action.id,
        state: action.state,
        label: action.meta.label ?? "",
        field,
        at: action.at,
        author,
      };

      // Coalesce: replace the tip in place instead of appending a new entry.
      const canCoalesce =
        state.coalescable &&
        atTip &&
        state.coalesceMs > 0 &&
        field != null &&
        present != null &&
        present.field === field &&
        state.cursor > 0 && // never fold into the baseline
        action.ts - entryTime(present) <= state.coalesceMs;

      if (canCoalesce) {
        const entries = state.entries.slice();
        // Keep the entry's stable id and its earlier label (unless the new push
        // carries one); only the state / timestamp move forward.
        entries[state.cursor] = {
          ...next,
          id: present.id,
          label: action.meta.label ?? present.label,
        };
        return { ...state, entries, coalescable: true };
      }

      // Normal push: drop any redo tail, append, then enforce the bound.
      let entries = state.entries.slice(0, state.cursor + 1);
      entries.push(next);
      let cursor = entries.length - 1;
      const maxEntries = state.limit + 1; // limit undo steps => limit + 1 entries
      if (entries.length > maxEntries) {
        const overflow = entries.length - maxEntries;
        entries = entries.slice(overflow);
        cursor -= overflow;
      }
      return { ...state, entries, cursor, coalescable: true };
    }

    case "undo": {
      if (state.cursor <= 0) return state;
      return { ...state, cursor: state.cursor - 1, coalescable: false };
    }

    case "redo": {
      if (state.cursor >= state.entries.length - 1) return state;
      return { ...state, cursor: state.cursor + 1, coalescable: false };
    }

    case "jump": {
      const index =
        typeof action.target === "number"
          ? action.target
          : state.entries.findIndex((e) => e.id === action.target);
      if (index < 0 || index >= state.entries.length || index === state.cursor) {
        return state;
      }
      return { ...state, cursor: index, coalescable: false };
    }

    case "reset": {
      const author = action.meta.author ?? action.defaultAuthor;
      const baseline: HistoryEntry<T> = {
        id: action.id,
        state: action.state,
        label: action.meta.label ?? t("history.initial"),
        at: action.at,
        author,
      };
      return { ...state, entries: [baseline], cursor: 0, coalescable: false };
    }

    default:
      return state;
  }
}

// ---------------------------------------------------------------------------
// id helper
// ---------------------------------------------------------------------------

let idSeq = 0;
function defaultMakeId(): string {
  idSeq += 1;
  return `h${idSeq.toString(36)}_${Date.now().toString(36)}`;
}

// ---------------------------------------------------------------------------
// useHistory<T>
// ---------------------------------------------------------------------------

export function useHistory<T>(initial: T, options: UseHistoryOptions = {}): HistoryApi<T> {
  const limit = options.limit ?? 100;
  const coalesceMs = options.coalesceMs ?? 400;
  const author = options.author ?? "";
  const now = options.now ?? Date.now;
  const makeId = options.makeId ?? defaultMakeId;

  // Keep mutable config in a ref so changing options never re-inits the stack.
  const cfg = useRef({ author, now, makeId });
  cfg.current = { author, now, makeId };

  const [state, dispatch] = useReducer(
    historyReducer<T>,
    undefined,
    () =>
      initHistory(initial, {
        limit,
        coalesceMs,
        at: new Date(now()).toISOString(),
        id: makeId(),
        author,
      }),
  );

  // Latest committed state for the (prev) => next functional form.
  const presentRef = useRef(state.entries[state.cursor]?.state as T);
  presentRef.current = state.entries[state.cursor]?.state as T;

  const set = useCallback((next: T | ((prev: T) => T), meta: PushMeta = {}) => {
    const resolved =
      typeof next === "function"
        ? (next as (prev: T) => T)(presentRef.current)
        : next;
    // Track the resolved value now so several set()s inside one handler chain
    // off each other instead of all reading the last-rendered state.
    presentRef.current = resolved;
    const ts = cfg.current.now();
    dispatch({
      type: "set",
      state: resolved,
      meta,
      ts,
      at: new Date(ts).toISOString(),
      id: cfg.current.makeId(),
      defaultAuthor: cfg.current.author,
    });
  }, []);

  const reset = useCallback((next: T, meta: PushMeta = {}) => {
    presentRef.current = next;
    const ts = cfg.current.now();
    dispatch({
      type: "reset",
      state: next,
      meta,
      at: new Date(ts).toISOString(),
      id: cfg.current.makeId(),
      defaultAuthor: cfg.current.author,
    });
  }, []);

  const undo = useCallback(() => dispatch({ type: "undo" }), []);
  const redo = useCallback(() => dispatch({ type: "redo" }), []);
  const jumpTo = useCallback(
    (target: number | string) => dispatch({ type: "jump", target }),
    [],
  );

  return {
    state: state.entries[state.cursor]!.state,
    set,
    undo,
    redo,
    jumpTo,
    reset,
    canUndo: state.cursor > 0,
    canRedo: state.cursor < state.entries.length - 1,
    entries: state.entries,
    cursor: state.cursor,
  };
}

// ---------------------------------------------------------------------------
// Keyboard shortcut predicates (pure — tested without a DOM)
// ---------------------------------------------------------------------------

export type HotkeyEvent = Pick<
  KeyboardEvent,
  "key" | "ctrlKey" | "metaKey" | "shiftKey" | "altKey"
>;

function hasMod(e: HotkeyEvent): boolean {
  // AltGr on Windows AZERTY reports Ctrl+Alt; such combos are not our shortcut.
  return (e.ctrlKey || e.metaKey) && !e.altKey;
}

/** Ctrl/Cmd+Z (without Shift). Matches on event.key so AZERTY works. */
export function isUndoShortcut(e: HotkeyEvent): boolean {
  return hasMod(e) && !e.shiftKey && (e.key ?? "").toLowerCase() === "z";
}

/** Ctrl/Cmd+Y or Ctrl/Cmd+Shift+Z. */
export function isRedoShortcut(e: HotkeyEvent): boolean {
  if (!hasMod(e)) return false;
  const key = (e.key ?? "").toLowerCase();
  return key === "y" || (e.shiftKey && key === "z");
}

const NATIVE_UNDO_INPUT_TYPES = new Set([
  "text",
  "search",
  "url",
  "tel",
  "email",
  "password",
  "number",
]);

/**
 * True when our global undo/redo should act for this focus. We stay out of the
 * way of anything that owns a native undo buffer: <textarea>, text-like <input>,
 * and contentEditable regions (e.g. the Tiptap template editor). A checkbox,
 * radio, range, <select>, or a readOnly/disabled field has no native undo and
 * keeps focus after a change, so app-level undo *should* run there.
 */
export function shouldHandleShortcut(target: EventTarget | null): boolean {
  const el = target as HTMLElement | null;
  if (!el || typeof el.closest !== "function") return true;
  // contentEditable (the attribute can sit on an ancestor).
  if (el.closest('[contenteditable]:not([contenteditable="false"])')) return false;
  const tag = el.tagName;
  if (tag === "TEXTAREA") {
    const ta = el as HTMLTextAreaElement;
    return ta.readOnly || ta.disabled;
  }
  if (tag === "INPUT") {
    const input = el as HTMLInputElement;
    if (input.readOnly || input.disabled) return true;
    return !NATIVE_UNDO_INPUT_TYPES.has((input.type || "text").toLowerCase());
  }
  return true;
}

// ---------------------------------------------------------------------------
// Provider: one window listener, routes to the topmost registered history.
// ---------------------------------------------------------------------------

/** Read-only view of a registered history, for a changes list / timeline. */
export interface RegisteredHistory {
  id: string;
  entries: HistoryEntry<unknown>[];
  cursor: number;
  canUndo: boolean;
  canRedo: boolean;
  undo(): void;
  redo(): void;
  jumpTo(target: number | string): void;
}

interface RegistryApi {
  /** Register a history on mount. */
  register(token: number, view: RegisteredHistory): void;
  /** Refresh a registered history's snapshot in place (keeps its order). */
  update(token: number, view: RegisteredHistory): void;
  unregister(token: number): void;
}

// Two contexts on purpose. The registry (stable function identities) is what
// editable screens consume, so publishing an updated histories list never
// re-renders them (which would loop with the refresh effect below). The
// histories list is a separate context consumed only by a changes-list view.
const RegistryContext = createContext<RegistryApi | null>(null);
const HistoriesContext = createContext<RegisteredHistory[]>([]);

export function UndoRedoProvider({
  children,
  target,
}: {
  children: ReactNode;
  /** Keydown target; defaults to window. Mostly for tests. */
  target?: Window | Document;
}) {
  // Ordered registry keyed by registration token. Map preserves insertion
  // order, so updating a snapshot never changes which history is topmost.
  const mapRef = useRef<Map<number, RegisteredHistory>>(new Map());
  const [histories, setHistories] = useState<RegisteredHistory[]>([]);
  const publish = useCallback(() => setHistories([...mapRef.current.values()]), []);

  const register = useCallback(
    (token: number, view: RegisteredHistory) => {
      mapRef.current.set(token, view);
      publish();
    },
    [publish],
  );
  const update = useCallback(
    (token: number, view: RegisteredHistory) => {
      if (!mapRef.current.has(token)) return;
      mapRef.current.set(token, view); // same key => keeps insertion order
      publish();
    },
    [publish],
  );
  const unregister = useCallback(
    (token: number) => {
      mapRef.current.delete(token);
      publish();
    },
    [publish],
  );

  useEffect(() => {
    const node: EventTarget = target ?? window;
    const onKeyDown = (event: KeyboardEvent) => {
      // A nearer handler (e.g. navette-grid's Ctrl+Z on a focused grid) already
      // dealt with it — never double-act.
      if (event.defaultPrevented) return;
      const undo = isUndoShortcut(event);
      const redo = isRedoShortcut(event);
      if (!undo && !redo) return;
      if (!shouldHandleShortcut(event.target)) return; // leave native undo alone
      // A modal dialog (.backdrop) owns the keyboard while open — don't undo the
      // page behind it.
      if (typeof document !== "undefined" && document.querySelector(".backdrop")) return;
      const views = [...mapRef.current.values()];
      const active = views[views.length - 1];
      if (!active) return;
      event.preventDefault();
      if (undo) active.undo();
      else active.redo();
    };
    node.addEventListener("keydown", onKeyDown as EventListener);
    return () => node.removeEventListener("keydown", onKeyDown as EventListener);
  }, [target]);

  const registry = useMemo<RegistryApi>(
    () => ({ register, update, unregister }),
    [register, update, unregister],
  );

  return (
    <RegistryContext.Provider value={registry}>
      <HistoriesContext.Provider value={histories}>{children}</HistoriesContext.Provider>
    </RegistryContext.Provider>
  );
}

/** All histories currently registered — for the Modifications tab's list. */
export function useRegisteredHistories(): RegisteredHistory[] {
  return useContext(HistoriesContext);
}

let registrationSeq = 0;

/**
 * Register a `useHistory` result so the global Ctrl+Z / Ctrl+Y listener drives
 * it while its screen is mounted. The most recently mounted registrant wins,
 * which is the usual expectation when one screen is on top of another.
 *
 *   const hist = useHistory(initial);
 *   useRegisterHistory(hist, "payslip-editor");
 *
 * No-op (safe) when there is no `UndoRedoProvider` above it; the screen can
 * then wire its own buttons to hist.undo / hist.redo.
 */
export function useRegisterHistory<T>(api: HistoryApi<T>, id: string): void {
  const registry = useContext(RegistryContext);
  // One stable token per mount => the history keeps its place in the stack even
  // as its snapshot is refreshed on every edit.
  const tokenRef = useRef<number>(0);
  if (tokenRef.current === 0) tokenRef.current = ++registrationSeq;
  const token = tokenRef.current;

  const apiRef = useRef(api);
  apiRef.current = api;

  const snapshot = useCallback(
    (): RegisteredHistory => ({
      id,
      entries: apiRef.current.entries as HistoryEntry<unknown>[],
      cursor: apiRef.current.cursor,
      canUndo: apiRef.current.canUndo,
      canRedo: apiRef.current.canRedo,
      undo: () => apiRef.current.undo(),
      redo: () => apiRef.current.redo(),
      jumpTo: (t) => apiRef.current.jumpTo(t),
    }),
    [id],
  );

  // Register once on mount (fixes stack order); unregister on unmount.
  useEffect(() => {
    if (!registry) return;
    registry.register(token, snapshot());
    return () => registry.unregister(token);
  }, [registry, token, snapshot]);

  // Refresh the snapshot whenever the timeline or cursor moves, so a changes
  // list stays live. Keyed on entries/cursor (not the per-render api object) so
  // it never fires on unrelated re-renders or re-shuffles the stack order.
  useEffect(() => {
    if (!registry) return;
    registry.update(token, snapshot());
  }, [registry, token, snapshot, api.entries, api.cursor]);
}
