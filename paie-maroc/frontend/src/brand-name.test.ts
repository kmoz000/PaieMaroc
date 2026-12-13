import { readdirSync, readFileSync, statSync } from "node:fs";
import { join, relative } from "node:path";
import { describe, expect, it } from "vitest";

// The former product name must never reach the user: UI strings, guide
// articles, tours, help texts, error messages. Allowed: localStorage keys
// (`paiemaroc.` prefix, renaming them would reset users' theme and drafts)
// and repository paths in comments (`paie-maroc/`, the Go module folder).
// Vitest runs from frontend/ (npm test, CI); jsdom gives import.meta.url an http scheme.
const SRC = join(process.cwd(), "src");
const FORMER_NAME = /paie[ _.-]?maroc(?!ain)/gi;
const ALLOWED = /paiemaroc\.[\w-]|paie-maroc\//i;

function walk(dir: string): string[] {
  return readdirSync(dir).flatMap((name) => {
    const path = join(dir, name);
    return statSync(path).isDirectory() ? walk(path) : [path];
  });
}

describe("former product name", () => {
  it("never appears in user-facing frontend sources", () => {
    const offenders: string[] = [];
    for (const file of [...walk(SRC), join(SRC, "..", "index.html")]) {
      if (!/\.(tsx?|md|css|html|json)$/.test(file) || /\.test\.tsx?$/.test(file)) continue;
      readFileSync(file, "utf8").split("\n").forEach((line, index) => {
        for (const match of line.matchAll(FORMER_NAME)) {
          const around = line.slice(match.index, match.index + match[0].length + 2);
          if (!ALLOWED.test(around)) offenders.push(`${relative(SRC, file)}:${index + 1}: ${line.trim()}`);
        }
      });
    }
    expect(offenders).toEqual([]);
  });
});
