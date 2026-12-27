import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";

const api = vi.hoisted(() => ({ PreviewMatriculeRenumber: vi.fn(), RenumberMatricules: vi.fn() }));
vi.mock("../wailsjs/go/main/App", async (importOriginal) => ({ ...(await importOriginal<object>()), ...api }));

import MatriculeRenumberDialog, { type RenumberPreview } from "./matricule-renumber-dialog";

const preview: RenumberPreview = {
  changes: 2,
  fingerprint: "fp-1",
  groups: [
    {
      siteId: "SITE-01",
      prefix: "EMP-",
      size: 2,
      changes: [
        { oldId: "EMP-0002", newId: "EMP-0001", firstName: "Omar", lastName: "Tazi", hireDate: "2012-01-01", exited: false },
        { oldId: "EMP-0001", newId: "EMP-0002", firstName: "Sara", lastName: "Amrani", hireDate: "2022-01-01", exited: true },
      ],
    },
  ],
  skipped: [{ id: "LIBRE", firstName: "Ali", lastName: "Manuel", siteId: "SITE-01", reason: "matricule saisi hors numérotation" }],
};

describe("« Réordonner les matricules » dialog", () => {
  beforeEach(() => {
    api.PreviewMatriculeRenumber.mockReset();
    api.RenumberMatricules.mockReset();
  });

  it("previews old → new per site and confirms with the preview's fingerprint", async () => {
    api.PreviewMatriculeRenumber.mockResolvedValue(preview);
    api.RenumberMatricules.mockResolvedValue({ changes: 2, sites: ["SITE-01"] });
    const onDone = vi.fn();
    render(<MatriculeRenumberDialog onClose={vi.fn()} onDone={onDone} />);
    expect(await screen.findByTestId("renumber-summary")).toHaveTextContent("2");
    const rows = screen.getAllByRole("row");
    expect(rows[1]).toHaveTextContent("EMP-0002");
    expect(rows[1]).toHaveTextContent("EMP-0001");
    expect(screen.getByText(/LIBRE/)).toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: /2/ }));
    await waitFor(() => expect(onDone).toHaveBeenCalledWith(2));
    expect(api.RenumberMatricules).toHaveBeenCalledWith("fp-1");
  });

  it("lists every site of a series shared by several sites", async () => {
    api.PreviewMatriculeRenumber.mockResolvedValue({
      ...preview,
      groups: [{ ...preview.groups[0], siteId: "SITE-01, SITE-02", sites: ["SITE-01", "SITE-02"],
        changes: preview.groups[0].changes.map((change, i) => ({ ...change, siteId: i ? "SITE-02" : "SITE-01" })) }],
    });
    render(<MatriculeRenumberDialog onClose={vi.fn()} onDone={vi.fn()} />);
    await screen.findByTestId("renumber-summary");
    expect(screen.getByRole("heading", { level: 3, name: /SITE-01, SITE-02/ })).toBeInTheDocument();
    expect(screen.getAllByRole("row")[2]).toHaveTextContent("SITE-02");
  });

  it("refuses when nothing changes", async () => {
    api.PreviewMatriculeRenumber.mockResolvedValue({ ...preview, changes: 0, groups: [], skipped: [] });
    render(<MatriculeRenumberDialog onClose={vi.fn()} onDone={vi.fn()} />);
    await screen.findByTestId("renumber-summary");
    const confirm = screen.getAllByRole("button").find((button) => button.getAttribute("type") === "button" && button.className.includes("primary"));
    expect(confirm).toBeDisabled();
    expect(api.RenumberMatricules).not.toHaveBeenCalled();
  });

  it("stays locked while a poste of the group is older", async () => {
    api.PreviewMatriculeRenumber.mockResolvedValue({ ...preview, blocked: ["Agadir"] });
    render(<MatriculeRenumberDialog onClose={vi.fn()} onDone={vi.fn()} />);
    expect(await screen.findByRole("alert")).toHaveTextContent("Agadir");
    expect(screen.getByRole("button", { name: /2/ })).toBeDisabled();
  });

  it("shows the backend refusal and stays open", async () => {
    api.PreviewMatriculeRenumber.mockResolvedValue(preview);
    api.RenumberMatricules.mockRejectedValue(new Error("les salariés ont changé depuis l'aperçu"));
    const onDone = vi.fn();
    render(<MatriculeRenumberDialog onClose={vi.fn()} onDone={onDone} />);
    await screen.findByTestId("renumber-summary");
    await userEvent.click(screen.getByRole("button", { name: /2/ }));
    expect(await screen.findByText(/changé depuis/)).toBeInTheDocument();
    expect(onDone).not.toHaveBeenCalled();
  });
});
