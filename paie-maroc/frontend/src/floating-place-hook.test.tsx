import { useRef } from "react";
import { describe, expect, it } from "vitest";
import { render } from "@testing-library/react";
import { useFloatingPlacement } from "./floating-place";

// The Temps › Pointage manuel « Salarié » field in WKWebView, 800 px window:
// field 453..485, list 149 px high, room below.
const FIELD = { top: 453, bottom: 485, left: 304, right: 665, width: 361, height: 32 };
const LIST_HEIGHT = 149;
// Where the stylesheet puts the list (`top: calc(100% + 4px)`, before it is placed).
const STYLESHEET_TOP = 804;

const rect = (top: number, left: number, height: number, width: number) =>
  ({ top, bottom: top + height, left, right: left + width, width, height, x: left, y: top, toJSON: () => ({}) }) as DOMRect;

/**
 * Mocks the browser: while a transition runs (reduced motion makes every
 * property transition for 0.01 ms in WebKit), a freshly written top is not
 * yet in the measured rect, which still shows the previous geometry.
 * `origin` shifts the fixed origin (a transformed ancestor).
 */
function Harness({ origin = 0 }: { origin?: number }) {
  const field = useRef<HTMLDivElement>(null);
  const list = useRef<HTMLUListElement>(null);
  useFloatingPlacement(true, list, field, { gap: 4, matchWidth: true });
  return (
    <div>
      <div
        ref={(node) => {
          field.current = node;
          if (node) node.getBoundingClientRect = () => rect(FIELD.top, FIELD.left, FIELD.height, FIELD.width);
        }}
      />
      <ul
        data-testid="list"
        ref={(node) => {
          list.current = node;
          if (!node) return;
          Object.defineProperty(node, "scrollHeight", { configurable: true, get: () => LIST_HEIGHT });
          Object.defineProperty(node, "offsetWidth", { configurable: true, get: () => FIELD.width });
          node.getBoundingClientRect = () => {
            const settled = node.style.getPropertyValue("transition") === "none";
            const top = settled ? parseFloat(node.style.top) + origin : STYLESHEET_TOP;
            const left = settled ? parseFloat(node.style.left) : FIELD.left;
            return rect(top, left, LIST_HEIGHT, FIELD.width);
          };
        }}
      />
    </div>
  );
}

describe("useFloatingPlacement measures settled geometry", () => {
  it("opens right below the field under reduced motion (no transition in the read-back)", () => {
    Object.defineProperty(window, "innerHeight", { configurable: true, value: 800 });
    const { getByTestId } = render(<Harness />);
    const list = getByTestId("list");
    expect(list.dataset.placement).toBe("bottom");
    expect(list.style.top).toBe(`${FIELD.bottom + 4}px`);
    expect(list.style.getPropertyPriority("transition")).toBe("important");
  });

  it("still corrects a genuinely offset fixed origin", () => {
    Object.defineProperty(window, "innerHeight", { configurable: true, value: 800 });
    const { getByTestId } = render(<Harness origin={38} />);
    expect(getByTestId("list").style.top).toBe(`${FIELD.bottom + 4 - 38}px`);
  });
});
