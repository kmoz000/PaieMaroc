import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { useState } from "react";
import { installDialogManager } from "./dialog-manager";
import { PersonAvatar, PhotoLightbox, PictureField, personInitials, photoSrc, pictureFileError } from "./picture";
import { siteLogoSrc } from "./site-picker";

const flush = () => act(() => new Promise((resolve) => setTimeout(resolve, 0)));
const PHOTO = "data:image/jpeg;base64,/9j/AAAA";

function Row({ src }: { src?: string }) {
  const [zoom, setZoom] = useState(false);
  return (
    <>
      <PersonAvatar name="Nadia Idrissi" src={src} onZoom={() => setZoom(true)} />
      {zoom && src && <PhotoLightbox src={src} name="Nadia Idrissi" onClose={() => setZoom(false)} />}
    </>
  );
}

describe("person avatar and photo zoom", () => {
  let uninstall: () => void;
  beforeEach(() => {
    uninstall = installDialogManager(document);
  });
  afterEach(() => uninstall());

  it("shows initials, not clickable, when there is no photo", () => {
    render(<Row />);
    expect(screen.getByText("NI")).toBeInTheDocument();
    expect(screen.queryByRole("button")).toBeNull();
  });

  it("opens the zoom view from the photo; Escape closes it and focus returns to the photo", async () => {
    render(<Row src={PHOTO} />);
    const photo = screen.getByRole("button", { name: "Agrandir la photo de Nadia Idrissi" });
    photo.focus();
    fireEvent.click(photo);
    await flush();
    const dialog = screen.getByRole("dialog", { name: "Photo de Nadia Idrissi" });
    expect(dialog.querySelector("img")).toHaveAttribute("src", PHOTO);
    fireEvent.keyDown(document.activeElement!, { key: "Escape" });
    await flush();
    expect(screen.queryByRole("dialog")).toBeNull();
    expect(document.activeElement).toBe(photo);
  });

  it("closes on a click outside the picture, not on the picture", async () => {
    render(<Row src={PHOTO} />);
    fireEvent.click(screen.getByRole("button", { name: /Agrandir/ }));
    await flush();
    fireEvent.mouseDown(screen.getByRole("dialog").querySelector("img")!);
    expect(screen.getByRole("dialog")).toBeInTheDocument();
    fireEvent.mouseDown(document.querySelector(".photo-lightbox")!);
    await flush();
    expect(screen.queryByRole("dialog")).toBeNull();
  });

  it("does not close the dialog underneath (events stop at the zoom view)", async () => {
    const closeUnder = vi.fn();
    function Under() {
      const [zoom, setZoom] = useState(true);
      return (
        <div className="backdrop" onMouseDown={closeUnder}>
          {zoom && <PhotoLightbox src={PHOTO} name="Nadia" onClose={() => setZoom(false)} />}
        </div>
      );
    }
    render(<Under />);
    fireEvent.mouseDown(document.querySelector(".photo-lightbox")!);
    await flush();
    expect(closeUnder).not.toHaveBeenCalled();
  });
});

describe("picture helpers and field", () => {
  it("checks type and size before uploading", () => {
    expect(pictureFileError({ type: "image/png", size: 1000 })).toBe("");
    expect(pictureFileError({ type: "image/jpeg", size: 2 * 1024 * 1024 })).toBe("");
    expect(pictureFileError({ type: "image/gif", size: 10 })).toMatch(/PNG ou JPEG/);
    expect(pictureFileError({ type: "image/png", size: 2 * 1024 * 1024 + 1 })).toMatch(/2 Mo/);
  });

  it("builds image sources and initials", () => {
    expect(photoSrc("abc")).toBe("data:image/jpeg;base64,abc");
    expect(photoSrc("")).toBeUndefined();
    expect(siteLogoSrc("abc")).toBe("data:image/png;base64,abc");
    expect(siteLogoSrc(PHOTO)).toBe(PHOTO);
    expect(personInitials("amine el idrissi")).toBe("AE");
  });

  it("refuses a wrong file inline and removes a picture", async () => {
    const onPick = vi.fn(async () => {});
    const onRemove = vi.fn(async () => {});
    // Desktop: the OS dialog is opened by Go (App.PickFiles), never by a file input.
    const PickFiles = vi.fn(async () => [{ name: "a.gif", size: 6, mime: "", content: btoa("GIF89a"), tooLarge: false, head: "" }]);
    (window as unknown as { go?: unknown }).go = { main: { App: { PickFiles } } };
    try {
      const { container } = render(<PictureField label="Photo" hint="Facultative." src={PHOTO} onPick={onPick} onRemove={onRemove} />);
      expect(container.querySelector("input[type=file]")).toBeNull();
      fireEvent.click(screen.getByRole("button", { name: "Remplacer" }));
      expect(await screen.findByRole("alert")).toHaveTextContent("PNG ou JPEG");
      expect(PickFiles).toHaveBeenCalledWith("image", false);
    } finally {
      delete (window as unknown as { go?: unknown }).go;
    }
    expect(onPick).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole("button", { name: "Retirer" }));
    await waitFor(() => expect(onRemove).toHaveBeenCalled());
  });

  it("is disabled with its reason until the record exists", () => {
    render(<PictureField label="Photo" hint="h" disabledReason="Enregistrez la fiche pour ajouter une photo." onPick={vi.fn()} onRemove={vi.fn()} />);
    expect(screen.getByRole("button", { name: "Choisir une image" })).toBeDisabled();
    expect(screen.getByRole("button", { name: "Retirer" })).toBeDisabled();
    expect(screen.getByText("Enregistrez la fiche pour ajouter une photo.")).toBeInTheDocument();
  });
});
