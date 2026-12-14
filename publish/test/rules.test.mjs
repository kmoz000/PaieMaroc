import test from "node:test";
import assert from "node:assert/strict";
import { cacheControl, contentType, keyRule, safeEqual } from "../src/rules.js";

test("allowed keys", () => {
  for (const key of ["latest/RadexPaieRH-Windows-x64.msix", "latest/SHA256SUMS.txt", "v0.5.0/RadexPaieRH.cer",
    "stable/manifest.json", "releases/0.5.0/windows-amd64/full.xz", "releases/0.5.0/manifest.json"]) {
    assert.ok(keyRule(key), key);
  }
  assert.equal(keyRule("v0.5.0/x.msix").immutable, true);
  assert.equal(keyRule("latest/x.msix").immutable, false);
  assert.equal(keyRule("deps/postgres/embedded-postgres-binaries-linux-amd64-17.12.0.jar").immutable, true);
  assert.equal(keyRule("deps/postgres/other.jar"), null);
  assert.equal(keyRule("deps/evil/embedded-postgres-binaries-linux-amd64-17.12.0.jar"), null);
});

test("refused keys", () => {
  for (const key of ["", "/latest/x", "latest/../stable/manifest.json", "latest/a/b", "other/x", "stable/other.json",
    "releases/0.5.0/../../x", "v1.2/x", "latest/.hidden", "releases//x", "latest/" + "a".repeat(200)]) {
    assert.equal(keyRule(key), null, key);
  }
});

test("cache control allowlist", () => {
  assert.equal(cacheControl("no-cache"), "no-cache");
  assert.equal(cacheControl("public, max-age=1"), null);
});

test("content types", () => {
  assert.equal(contentType("latest/RadexPaieRH.appinstaller"), "application/appinstaller");
  assert.equal(contentType("v1.0.0/x.bin"), "application/octet-stream");
});

test("constant-time compare", () => {
  assert.ok(safeEqual("Bearer abc", "Bearer abc"));
  assert.ok(!safeEqual("Bearer abc", "Bearer abd"));
  assert.ok(!safeEqual("Bearer ab", "Bearer abc"));
});
