import "@testing-library/jest-dom/vitest";
import { cleanup } from "@testing-library/react";
import { afterEach, beforeEach } from "vitest";

// First-visit guide tours stay off unless a test opts in (guide tests).
beforeEach(() => window.localStorage.setItem("radex.guide.autoTours", "off"));
afterEach(() => cleanup());
