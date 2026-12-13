import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";

const generate = vi.hoisted(() => vi.fn());
const verify = vi.hoisted(() => vi.fn());
vi.mock("../wailsjs/go/main/App", () => ({
  GenerateSiteSyncToken: generate,
  VerifySiteSyncToken: verify,
}));

const { SiteSyncToken } = await import("./site-sync-token");

const site = {
  id: "SITE-02",
  name: "Fès",
  syncEndpoint: "10.255.255.2:8443",
  hasSyncToken: true,
  tokenCheckedAt: "",
  tokenCheckStatus: "",
};
const token = "Q".repeat(42) + "_";

afterEach(() => {
  generate.mockReset();
  verify.mockReset();
  delete (window as unknown as { runtime?: unknown }).runtime;
});

describe("site sync token", () => {
  it("is hidden from non-administrators", () => {
    const { container } = render(<SiteSyncToken site={site} isAdmin={false} />);
    expect(container.innerHTML).toBe("");
  });

  it("asks before replacing, shows the token once, then forgets it", async () => {
    generate.mockResolvedValue(token);
    const onChanged = vi.fn();
    render(<SiteSyncToken site={site} isAdmin onChanged={onChanged} />);
    fireEvent.click(screen.getByText("Générer un jeton"));
    expect(generate).not.toHaveBeenCalled();
    fireEvent.click(screen.getByText("Remplacer le jeton"));
    expect(await screen.findByTestId("site-token-value")).toHaveTextContent(token);
    expect(generate).toHaveBeenCalledWith("SITE-02");
    expect(onChanged).toHaveBeenCalled();

    fireEvent.click(screen.getByLabelText("Fermer la fenêtre"));
    expect(screen.queryByTestId("site-token-value")).toBeNull();
    expect(document.body.textContent).not.toContain(token);
  });

  it("copies and builds the e-mail with the site, endpoint and token", async () => {
    generate.mockResolvedValue(token);
    const writeText = vi.fn(async () => undefined);
    Object.defineProperty(navigator, "clipboard", { value: { writeText }, configurable: true });
    const open = vi.fn();
    (window as unknown as { runtime: unknown }).runtime = { BrowserOpenURL: open };
    render(<SiteSyncToken site={{ ...site, hasSyncToken: false }} isAdmin />);
    fireEvent.click(screen.getByText("Générer un jeton"));
    await screen.findByTestId("site-token-value");

    fireEvent.click(screen.getByText("Copier"));
    expect(await screen.findByText("Jeton copié dans le presse-papiers.")).toBeInTheDocument();
    expect(writeText).toHaveBeenCalledWith(token);

    fireEvent.click(screen.getByText("Envoyer par e-mail"));
    expect(open).not.toHaveBeenCalled();
    expect(screen.getByRole("alert")).toHaveTextContent("adresse e-mail valide");
    fireEvent.change(screen.getByLabelText("E-mail du destinataire"), { target: { value: "rh@fes.ma" } });
    fireEvent.click(screen.getByText("Envoyer par e-mail"));
    const href = open.mock.calls[0][0] as string;
    expect(href.startsWith("mailto:rh@fes.ma?subject=")).toBe(true);
    const body = new URL(href).searchParams.get("body") || "";
    expect(body).toContain("« Fès » (SITE-02)");
    expect(body).toContain("10.255.255.2:8443");
    expect(body).toContain(token);
    expect(body).toMatch(/supprimez cet e-mail/);
    expect(href).toContain("%0D%0A");
  });

  it.each([
    ["valide", "Jeton valide : le site Fès l'a accepté.", "Jeton valide"],
    ["refuse", "Jeton refusé par le site Fès (HTTP 401).", "Jeton refusé"],
    ["injoignable", "Site Fès injoignable (réseau, DNS ou délai de 8 s dépassé).", "Site injoignable"],
    ["format_invalide", "Format invalide : le jeton est trop court.", "Format invalide"],
  ])("shows the %s verification result", async (status, message, label) => {
    verify.mockResolvedValue({ status, message, checkedAt: "2026-12-13T10:00:00Z" });
    render(<SiteSyncToken site={site} isAdmin />);
    fireEvent.click(screen.getByText("Vérifier le jeton"));
    expect(await screen.findByText(message)).toBeInTheDocument();
    expect(verify).toHaveBeenCalledWith("SITE-02", "");
    expect(screen.getByText(label)).toBeInTheDocument();
  });

  it("shows the last recorded check", () => {
    render(<SiteSyncToken site={{ ...site, tokenCheckStatus: "refuse", tokenCheckedAt: "2026-12-01T09:00:00Z" }} isAdmin />);
    expect(screen.getByText("Jeton refusé")).toBeInTheDocument();
    expect(document.body.textContent).toMatch(/ le \d/);
  });

  it("checks a pasted token's format before calling the backend", async () => {
    verify.mockResolvedValue({ status: "valide", message: "Jeton valide.", checkedAt: "" });
    render(<SiteSyncToken site={site} isAdmin />);
    const input = screen.getByLabelText("Jeton à vérifier (non enregistré)");
    fireEvent.change(input, { target: { value: "trop court" } });
    fireEvent.click(screen.getByText("Vérifier ce jeton"));
    expect(screen.getByRole("alert")).toHaveTextContent("espace");
    expect(verify).not.toHaveBeenCalled();
    fireEvent.change(input, { target: { value: token } });
    fireEvent.click(screen.getByText("Vérifier ce jeton"));
    await waitFor(() => expect(verify).toHaveBeenCalledWith("SITE-02", token));
  });
});
