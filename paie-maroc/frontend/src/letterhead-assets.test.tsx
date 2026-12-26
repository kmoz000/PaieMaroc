import { describe, expect, it, vi } from "vitest";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { useState } from "react";
// Desktop and browser pickers both go through file-pick (Go dialog / detached input).
const picks: (File | null)[] = [];
vi.mock("./file-pick", async (original) => ({
  ...(await original<typeof import("./file-pick")>()),
  pickFile: vi.fn(async () => picks.shift() ?? null),
}));
const pickCachet = (f: File) => {
  picks.push(f);
  fireEvent.click(screen.getByRole("button", { name: /Choisir un cachet|Remplacer/ }));
};
import {
  DocumentAssets,
  MAX_SIGNATORIES,
  newSignatoryId,
} from "./letterhead-assets";
import {
  blankLetterhead,
  normalizeLetterhead,
  type Letterhead,
} from "./letterhead-settings";

function Harness({
  initial,
  normalizeAsset,
  notify,
  onChange,
}: {
  initial: Letterhead;
  normalizeAsset: (
    kind: "cachet" | "signature",
    dataURL: string,
  ) => Promise<string>;
  notify: (m: string) => void;
  onChange?: (l: Letterhead) => void;
}) {
  const [value, setValue] = useState(initial);
  return (
    <DocumentAssets
      value={value}
      set={(next) => {
        setValue(next);
        onChange?.(next);
      }}
      readOnly={false}
      normalizeAsset={normalizeAsset}
      notify={notify}
    />
  );
}

// Real magic bytes: the picker reads the format from the content.
const MAGIC: Record<string, number[]> = {
  "image/png": [0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a],
  "image/jpeg": [0xff, 0xd8, 0xff, 0xe0],
  "image/gif": [0x47, 0x49, 0x46, 0x38, 0x39, 0x61],
};
const file = (type: string, size = 10) => {
  const bytes = new Uint8Array(Math.max(size, 8));
  bytes.set(MAGIC[type] ?? []);
  return new File([bytes.slice(0, size)], "img", { type });
};

describe("DocumentAssets (Cachet et signatures)", () => {
  it("uploads a stamp through the backend normaliser", async () => {
    const normalizeAsset = vi.fn().mockResolvedValue("U1RBTVA=");
    const onChange = vi.fn();
    render(
      <Harness
        initial={blankLetterhead}
        normalizeAsset={normalizeAsset}
        notify={vi.fn()}
        onChange={onChange}
      />,
    );
    pickCachet(file("image/jpeg"));
    await waitFor(() => expect(onChange).toHaveBeenCalled());
    expect(normalizeAsset).toHaveBeenCalledWith(
      "cachet",
      expect.stringMatching(/^data:image\/jpeg;base64,/),
    );
    expect(onChange.mock.calls[0][0].stampPng).toBe("U1RBTVA=");
    expect(
      await screen.findByRole("img", { name: "Cachet de la société" }),
    ).toHaveAttribute("src", "data:image/png;base64,U1RBTVA=");
    fireEvent.click(screen.getByRole("button", { name: "Retirer" }));
    expect(onChange.mock.calls.at(-1)![0].stampPng).toBe("");
  });

  it("rejects other formats and oversized files before upload", async () => {
    const normalizeAsset = vi.fn();
    const notify = vi.fn();
    render(
      <Harness
        initial={blankLetterhead}
        normalizeAsset={normalizeAsset}
        notify={notify}
      />,
    );
    pickCachet(file("image/gif"));
    pickCachet(file("image/png", 2 * 1024 * 1024 + 1));
    await waitFor(() => expect(notify).toHaveBeenCalledTimes(2));
    expect(normalizeAsset).not.toHaveBeenCalled();
    expect(notify.mock.calls.map((c) => c[0])).toEqual(
      expect.arrayContaining([expect.stringMatching(/PNG/), expect.stringMatching(/2 Mo/)]),
    );
  });

  it("reports a backend rejection (invalid image)", async () => {
    const notify = vi.fn();
    render(
      <Harness
        initial={blankLetterhead}
        normalizeAsset={vi
          .fn()
          .mockRejectedValue(
            new Error("format d'image non reconnu (PNG, JPEG ou SVG)"),
          )}
        notify={notify}
      />,
    );
    pickCachet(file("image/png"));
    await waitFor(() =>
      expect(notify).toHaveBeenCalledWith(
        "format d'image non reconnu (PNG, JPEG ou SVG)",
      ),
    );
  });

  it("adds signatories, uploads a signature, sets the default and removes", async () => {
    const normalizeAsset = vi.fn().mockResolvedValue("U0lH");
    const onChange = vi.fn();
    render(
      <Harness
        initial={blankLetterhead}
        normalizeAsset={normalizeAsset}
        notify={vi.fn()}
        onChange={onChange}
      />,
    );
    fireEvent.click(
      screen.getByRole("button", { name: "Ajouter un signataire" }),
    );
    fireEvent.click(
      screen.getByRole("button", { name: "Ajouter un signataire" }),
    );
    const names = screen.getAllByRole("textbox", { name: "Nom" });
    fireEvent.change(names[0], { target: { value: "Karim Alaoui" } });
    fireEvent.change(names[1], { target: { value: "Salma Idrissi" } });
    fireEvent.change(
      screen.getAllByRole("textbox", { name: "Qualité" })[1],
      { target: { value: "Directrice générale" } },
    );
    picks.push(file("image/png"));
    fireEvent.click(screen.getByTitle("Image de la signature de Salma Idrissi"));
    await waitFor(() =>
      expect(normalizeAsset).toHaveBeenCalledWith(
        "signature",
        expect.any(String),
      ),
    );
    await waitFor(() =>
      expect(onChange.mock.calls.at(-1)![0].signatories[1]).toEqual({
        id: expect.stringMatching(/^sig-[a-z0-9]{6,}$/),
        name: "Salma Idrissi",
        title: "Directrice générale",
        imagePng: "U0lH",
      }),
    );
    const [first, second] = onChange.mock.calls
      .at(-1)![0]
      .signatories.map((s: { id: string }) => s.id);
    expect(first).not.toBe(second);
    fireEvent.click(screen.getByRole("button", { name: "Par défaut" }));
    expect(
      onChange.mock.calls
        .at(-1)![0]
        .signatories.map((s: { id: string }) => s.id),
    ).toEqual([second, first]);
    fireEvent.click(
      screen.getByRole("button", {
        name: "Supprimer le signataire Karim Alaoui",
      }),
    );
    expect(onChange.mock.calls.at(-1)![0].signatories).toHaveLength(1);
  });

  it("caps the number of signatories and keeps ids unique", () => {
    const signatories = Array.from({ length: MAX_SIGNATORIES }, (_, i) => ({
      id: `sig-${i + 2}`,
      name: `S${i}`,
      title: "",
      imagePng: "",
    }));
    render(
      <Harness
        initial={{ ...blankLetterhead, signatories }}
        normalizeAsset={vi.fn()}
        notify={vi.fn()}
      />,
    );
    expect(
      screen.getByRole("button", { name: "Ajouter un signataire" }),
    ).toBeDisabled();
    // Random ids: a deleted signatory's id is never handed to someone else,
    // and a collision with an existing id is retried.
    const tokens = ["abc", "abc", "def"];
    expect(
      newSignatoryId(
        [{ id: "sig-abc", name: "", title: "", imagePng: "" }],
        () => tokens.shift()!,
      ),
    ).toBe("sig-def");
    const ids = new Set(Array.from({ length: 50 }, () => newSignatoryId([])));
    expect(ids.size).toBe(50);
    for (const id of ids) expect(id).toMatch(/^[a-z0-9_-]{1,32}$/);
  });

  it("normalises letterheads saved before the stamp existed", () => {
    expect(normalizeLetterhead({ logoPng: "x" })).toMatchObject({
      stampPng: "",
      signatories: [],
    });
    expect(normalizeLetterhead({ signatories: null })).toMatchObject({
      signatories: [],
    });
  });
});
