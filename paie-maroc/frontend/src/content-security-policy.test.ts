import { readFileSync } from "node:fs";
import { resolve } from "node:path";
import { describe, expect, it } from "vitest";

const html = readFileSync(resolve(process.cwd(), "index.html"), "utf8");

function policy(): Map<string, string[]> {
  const match = html.match(/<meta http-equiv="Content-Security-Policy" content="([^"]+)"\s*\/?>/);
  expect(match, "CSP meta tag in index.html").not.toBeNull();
  const directives = new Map<string, string[]>();
  for (const part of match![1].split(";")) {
    const [name, ...sources] = part.trim().split(/\s+/);
    if (name) directives.set(name, sources);
  }
  return directives;
}

describe("Content Security Policy of the app window", () => {
  it("comes first in <head>, before any script or stylesheet", () => {
    const meta = html.indexOf('http-equiv="Content-Security-Policy"');
    expect(meta).toBeGreaterThan(-1);
    expect(meta).toBeLessThan(html.indexOf("<script"));
    expect(meta).toBeLessThan(html.indexOf("<link"));
  });

  it("never allows eval or inline scripts", () => {
    const csp = policy();
    for (const [name, sources] of csp) {
      expect(sources, name).not.toContain("'unsafe-eval'");
      expect(sources, name).not.toContain("'wasm-unsafe-eval'");
    }
    expect(csp.get("script-src")).toEqual(["'self'"]);
    expect(csp.get("default-src")).toEqual(["'self'"]);
  });

  it("blocks plugins, base rewrites and remote connections", () => {
    const csp = policy();
    expect(csp.get("object-src")).toEqual(["'none'"]);
    expect(csp.get("base-uri")).toEqual(["'self'"]);
    expect(csp.get("connect-src")).toEqual(["'self'"]);
    expect(csp.get("font-src")).toEqual(["'self'", "data:"]);
    expect(csp.get("img-src")).toEqual(["'self'", "data:", "blob:"]);
  });
});
