import { describe, expect, it } from "vitest";
import { act, fireEvent, render, renderHook } from "@testing-library/react";
import { useRef } from "react";
import {
  historyReducer,
  initHistory,
  isRedoShortcut,
  isUndoShortcut,
  shouldHandleShortcut,
  UndoRedoProvider,
  useHistory,
  useRegisterHistory,
  type HistoryAction,
  type HistoryState,
  type HotkeyEvent,
  type PushMeta,
} from "./undo-redo";

// --- reducer helpers --------------------------------------------------------

function start(limit = 100, coalesceMs = 400): HistoryState<string> {
  return initHistory("", { limit, coalesceMs, at: new Date(0).toISOString(), id: "b0", author: "" });
}

let seq = 0;
function set(
  state: HistoryState<string>,
  value: string,
  ts: number,
  meta: PushMeta = {},
): HistoryState<string> {
  seq += 1;
  const action: HistoryAction<string> = {
    type: "set",
    state: value,
    meta,
    ts,
    at: new Date(ts).toISOString(),
    id: `e${seq}`,
    defaultAuthor: "",
  };
  return historyReducer(state, action);
}

const present = (s: HistoryState<string>) => s.entries[s.cursor].state;

// --- pure reducer -----------------------------------------------------------

describe("historyReducer", () => {
  it("pushes, undoes and redoes", () => {
    let s = start();
    s = set(s, "a", 1);
    s = set(s, "b", 2);
    expect(present(s)).toBe("b");
    expect(s.entries).toHaveLength(3); // baseline + a + b

    s = historyReducer(s, { type: "undo" });
    expect(present(s)).toBe("a");
    s = historyReducer(s, { type: "undo" });
    expect(present(s)).toBe("");
    expect(s.cursor).toBe(0); // can't undo past baseline

    s = historyReducer(s, { type: "undo" });
    expect(s.cursor).toBe(0);

    s = historyReducer(s, { type: "redo" });
    expect(present(s)).toBe("a");
    s = historyReducer(s, { type: "redo" });
    expect(present(s)).toBe("b");
    s = historyReducer(s, { type: "redo" });
    expect(present(s)).toBe("b"); // can't redo past tip
  });

  it("coalesces rapid same-field edits into one entry", () => {
    let s = start(100, 400);
    s = set(s, "3", 1000, { field: "salary", label: "Salaire" });
    const firstId = s.entries[1].id;
    s = set(s, "32", 1100, { field: "salary" });
    s = set(s, "320", 1200, { field: "salary" });
    expect(present(s)).toBe("320");
    expect(s.entries).toHaveLength(2); // baseline + one coalesced entry
    expect(s.entries[1].label).toBe("Salaire"); // earlier label kept
    expect(s.entries[1].id).toBe(firstId); // id of the first keystroke stays stable
  });

  it("does not coalesce across the window or across fields", () => {
    let s = start(100, 400);
    s = set(s, "a", 1000, { field: "salary" });
    s = set(s, "b", 2000, { field: "salary" }); // > window => new entry
    expect(s.entries).toHaveLength(3);
    s = set(s, "c", 2050, { field: "name" }); // different field => new entry
    expect(s.entries).toHaveLength(4);
  });

  it("never coalesces into the baseline, and never when field is absent", () => {
    let s = start(100, 400);
    s = set(s, "a", 10, { field: "salary" }); // first push cannot fold baseline
    expect(s.entries).toHaveLength(2);
    s = set(s, "b", 20); // no field => never coalesces
    s = set(s, "c", 30);
    expect(s.entries).toHaveLength(4);
  });

  it("ignores no-op pushes (same value)", () => {
    let s = start();
    s = set(s, "a", 1);
    const before = s;
    s = set(s, "a", 2); // same value as present
    expect(s).toBe(before);
    expect(s.entries).toHaveLength(2);
  });

  it("truncates the redo tail on a fresh push after undo", () => {
    let s = start();
    s = set(s, "a", 1);
    s = set(s, "b", 2);
    s = historyReducer(s, { type: "undo" }); // back to "a"
    s = set(s, "c", 3);
    expect(present(s)).toBe("c");
    expect(s.entries.map((e) => e.state)).toEqual(["", "a", "c"]); // "b" dropped
  });

  it("bounds the stack to limit undo steps (limit + 1 entries)", () => {
    let s = start(2); // 2 undo steps => 3 entries max
    s = set(s, "a", 1);
    s = set(s, "b", 2);
    s = set(s, "c", 3); // overflows: baseline drops
    expect(s.entries).toHaveLength(3);
    expect(s.entries.map((e) => e.state)).toEqual(["a", "b", "c"]);
    expect(s.cursor).toBe(2);
    // can undo exactly twice
    s = historyReducer(s, { type: "undo" });
    s = historyReducer(s, { type: "undo" });
    expect(present(s)).toBe("a");
    expect(s.cursor).toBe(0);
  });

  it("jumps by index and by id without truncating", () => {
    let s = start();
    s = set(s, "a", 1);
    s = set(s, "b", 2);
    const idA = s.entries[1].id;
    s = historyReducer(s, { type: "jump", target: 0 });
    expect(present(s)).toBe("");
    s = historyReducer(s, { type: "jump", target: idA });
    expect(present(s)).toBe("a");
    expect(s.entries).toHaveLength(3); // nothing truncated by a jump
  });

  it("reset replaces the baseline and clears the timeline", () => {
    let s = start();
    s = set(s, "a", 1);
    s = historyReducer(s, {
      type: "reset",
      state: "fresh",
      meta: {},
      at: new Date(5).toISOString(),
      id: "r1",
      defaultAuthor: "",
    });
    expect(present(s)).toBe("fresh");
    expect(s.entries).toHaveLength(1);
    expect(s.cursor).toBe(0);
  });
});

// --- shortcut predicates ----------------------------------------------------

function key(partial: Partial<HotkeyEvent>): HotkeyEvent {
  return { key: "z", ctrlKey: false, metaKey: false, shiftKey: false, altKey: false, ...partial };
}

describe("shortcut predicates", () => {
  it("recognises undo", () => {
    expect(isUndoShortcut(key({ ctrlKey: true, key: "z" }))).toBe(true);
    expect(isUndoShortcut(key({ metaKey: true, key: "Z" }))).toBe(true);
    expect(isUndoShortcut(key({ ctrlKey: true, shiftKey: true, key: "z" }))).toBe(false);
    expect(isUndoShortcut(key({ key: "z" }))).toBe(false);
    // AltGr (Ctrl+Alt) on Windows AZERTY is not our shortcut.
    expect(isUndoShortcut(key({ ctrlKey: true, altKey: true, key: "z" }))).toBe(false);
  });

  it("recognises redo (Ctrl+Y and Ctrl+Shift+Z)", () => {
    expect(isRedoShortcut(key({ ctrlKey: true, key: "y" }))).toBe(true);
    expect(isRedoShortcut(key({ ctrlKey: true, shiftKey: true, key: "z" }))).toBe(true);
    expect(isRedoShortcut(key({ metaKey: true, shiftKey: true, key: "Z" }))).toBe(true);
    expect(isRedoShortcut(key({ ctrlKey: true, key: "z" }))).toBe(false);
  });
});

describe("shouldHandleShortcut", () => {
  it("leaves native-undo elements alone but acts elsewhere", () => {
    const textarea = document.createElement("textarea");
    const text = document.createElement("input");
    text.type = "text";
    const checkbox = document.createElement("input");
    checkbox.type = "checkbox";
    const readonly = document.createElement("input");
    readonly.type = "text";
    readonly.readOnly = true;
    const select = document.createElement("select");
    const ce = document.createElement("div");
    ce.setAttribute("contenteditable", "true");
    const div = document.createElement("div");

    expect(shouldHandleShortcut(textarea)).toBe(false);
    expect(shouldHandleShortcut(text)).toBe(false);
    expect(shouldHandleShortcut(ce)).toBe(false);
    expect(shouldHandleShortcut(checkbox)).toBe(true);
    expect(shouldHandleShortcut(readonly)).toBe(true);
    expect(shouldHandleShortcut(select)).toBe(true);
    expect(shouldHandleShortcut(div)).toBe(true);
    expect(shouldHandleShortcut(null)).toBe(true);
  });
});

// --- useHistory hook --------------------------------------------------------

describe("useHistory", () => {
  it("pushes and undoes with a functional updater", () => {
    const { result } = renderHook(() => useHistory(0));
    act(() => result.current.set((n) => n + 1, { field: "x" }));
    act(() => result.current.set((n) => n + 1, { field: "x" })); // coalesces
    expect(result.current.state).toBe(2);
    expect(result.current.entries).toHaveLength(2); // baseline + coalesced
    expect(result.current.canUndo).toBe(true);
    act(() => result.current.undo());
    expect(result.current.state).toBe(0);
    expect(result.current.canRedo).toBe(true);
  });

  it("chains functional updaters within a single handler", () => {
    const { result } = renderHook(() => useHistory(0));
    act(() => {
      result.current.set((n) => n + 1);
      result.current.set((n) => n + 1);
    });
    expect(result.current.state).toBe(2); // second set saw the first's result
  });

  it("does not coalesce once the window passes (injected clock)", () => {
    let t = 0;
    const { result } = renderHook(() => useHistory("", { coalesceMs: 100, now: () => t }));
    act(() => {
      t = 0;
      result.current.set("a", { field: "x" });
    });
    act(() => {
      t = 500;
      result.current.set("ab", { field: "x" });
    });
    expect(result.current.entries).toHaveLength(3); // two distinct entries
  });
});

// --- provider keyboard routing ---------------------------------------------

function Editor() {
  const h = useHistory(0);
  useRegisterHistory(h, "editor");
  const taRef = useRef<HTMLTextAreaElement>(null);
  return (
    <div>
      <span data-testid="val">{h.state}</span>
      <button onClick={() => h.set((n) => n + 1)}>inc</button>
      <textarea ref={taRef} data-testid="ta" />
    </div>
  );
}

describe("UndoRedoProvider keyboard routing", () => {
  it("drives the registered history and leaves native-input undo alone", () => {
    const { getByText, getByTestId } = render(
      <UndoRedoProvider>
        <Editor />
      </UndoRedoProvider>,
    );
    fireEvent.click(getByText("inc"));
    fireEvent.click(getByText("inc"));
    expect(getByTestId("val").textContent).toBe("2");

    // Ctrl+Z on a plain element => our undo runs and the event is cancelled.
    // fireEvent is already wrapped in act() and returns false when prevented.
    const notPrevented = fireEvent.keyDown(document.body, { key: "z", ctrlKey: true });
    expect(notPrevented).toBe(false);
    expect(getByTestId("val").textContent).toBe("1");

    // Ctrl+Y redo.
    fireEvent.keyDown(document.body, { key: "y", ctrlKey: true });
    expect(getByTestId("val").textContent).toBe("2");

    // Ctrl+Z while a textarea is focused => we stay out, native undo is free.
    const ta = getByTestId("ta");
    const stillAllowed = fireEvent.keyDown(ta, { key: "z", ctrlKey: true });
    expect(stillAllowed).toBe(true); // not prevented
    expect(getByTestId("val").textContent).toBe("2"); // unchanged
  });

  it("stands down when a nearer handler already prevented the event", () => {
    // Mirrors navette-grid, which handles Ctrl+Z on a focused element itself.
    const { getByText, getByTestId } = render(
      <UndoRedoProvider>
        <Editor />
        <div data-testid="grid" onKeyDown={(e) => e.preventDefault()} />
      </UndoRedoProvider>,
    );
    fireEvent.click(getByText("inc"));
    expect(getByTestId("val").textContent).toBe("1");
    // Ctrl+Z bubbles up already-prevented => the provider must not also undo.
    fireEvent.keyDown(getByTestId("grid"), { key: "z", ctrlKey: true });
    expect(getByTestId("val").textContent).toBe("1"); // unchanged
  });
});
