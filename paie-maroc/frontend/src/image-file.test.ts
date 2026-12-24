import { describe, expect, it } from "vitest";
import { IMAGE_ACCEPT, imageKind, readImageDataURL } from "./image-file";

const png = new Uint8Array([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a, 0, 0]);
const jpeg = new Uint8Array([0xff, 0xd8, 0xff, 0xe0, 0, 0x10]);

describe("image-file", () => {
  it("reads the format from the bytes, whatever File.type says (Windows)", async () => {
    expect(await imageKind(new File([png], "cachet.png", { type: "" }))).toBe("png");
    expect(await imageKind(new File([png], "cachet.PNG", { type: "image/x-png" }))).toBe("png");
    expect(await imageKind(new File([jpeg], "sig.jpg", { type: "image/pjpeg" }))).toBe("jpeg");
    expect(await imageKind(new File([jpeg], "scan.jfif", { type: "application/octet-stream" }))).toBe("jpeg");
    expect(await imageKind(new File(["﻿<?xml version='1.0'?><svg/>"], "logo", { type: "" }))).toBe("svg");
    expect(await imageKind(new File(["GIF89a"], "x.png", { type: "image/png" }))).toBe("");
  });

  it("builds a data URL with the real MIME", async () => {
    const url = await readImageDataURL(new File([png], "c.png", { type: "" }), "png");
    expect(url.startsWith("data:image/png;base64,")).toBe(true);
  });

  it("lists extensions in the dialog filter", () => {
    expect(IMAGE_ACCEPT.split(",").slice(0, 3)).toEqual([".png", ".jpg", ".jpeg"]);
  });
});
