import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";

const base = {
  enabled: false,
  running: false,
  port: 47811,
  url: "http://127.0.0.1:47811/mcp",
  error: "",
  exePath: "/Applications/Radex.app",
  activeKeys: 0,
  scopes: [],
  toolCount: 198,
  https: false,
  caPath: "",
  certTrusted: false,
  certExpires: "",
};
const tls = {
  https: true,
  url: "https://127.0.0.1:47811/mcp",
  caPath: "/data/mcp-tls/radex-mcp-ca.pem",
  certExpires: "2036-12-17T10:00:00Z",
};

const api = vi.hoisted(() => ({
  GetMCPStatus: vi.fn(),
  ListMCPKeys: vi.fn(async () => []),
  ListMCPAudit: vi.fn(async () => []),
  ListSites: vi.fn(async () => []),
  CreateMCPKey: vi.fn(),
  RevokeMCPKey: vi.fn(),
  SetMCPServer: vi.fn(),
  SetMCPHTTPS: vi.fn(),
  TrustMCPCertificate: vi.fn(),
  UntrustMCPCertificate: vi.fn(),
  ExportMCPCertificate: vi.fn(),
}));
vi.mock("../wailsjs/go/main/App", async (importOriginal) => ({ ...(await importOriginal<object>()), ...api }));

import { McpSettingsPanel } from "./mcp-settings";

describe("McpSettingsPanel server switch", () => {
  beforeEach(() => {
    api.GetMCPStatus.mockResolvedValue({ ...base });
    api.SetMCPServer.mockImplementation(async (enabled: boolean, port: number) => ({ ...base, enabled, running: enabled, port }));
  });
  afterEach(() => vi.clearAllMocks());

  async function ready() {
    render(<McpSettingsPanel isAdmin />);
    const toggle = await screen.findByRole("switch", { name: "Activer le serveur MCP" });
    await waitFor(() => expect(toggle.hasAttribute("disabled")).toBe(false));
    return toggle;
  }

  it("turns the server on with a click and reflects it in aria-checked and the state", async () => {
    const toggle = await ready();
    expect(toggle.getAttribute("aria-checked")).toBe("false");
    expect(screen.getByRole("status").textContent).toContain("Arrêté");
    await userEvent.click(toggle);
    expect(api.SetMCPServer).toHaveBeenCalledTimes(1);
    expect(api.SetMCPServer).toHaveBeenCalledWith(true, 47811);
    await waitFor(() => expect(toggle.getAttribute("aria-checked")).toBe("true"));
    expect(screen.getByRole("status").textContent).toContain("En marche");
  });

  it("toggles once per Space or Enter", async () => {
    const toggle = await ready();
    toggle.focus();
    await userEvent.keyboard(" ");
    await waitFor(() => expect(toggle.getAttribute("aria-checked")).toBe("true"));
    expect(api.SetMCPServer).toHaveBeenCalledTimes(1);
    await userEvent.keyboard("{Enter}");
    await waitFor(() => expect(toggle.getAttribute("aria-checked")).toBe("false"));
    expect(api.SetMCPServer).toHaveBeenCalledTimes(2);
    expect(api.SetMCPServer).toHaveBeenLastCalledWith(false, 47811);
  });

  it("shows enabled but stopped when the server failed to start", async () => {
    api.GetMCPStatus.mockResolvedValue({ ...base, enabled: true, running: false, error: "port occupé" });
    const toggle = await ready();
    expect(toggle.getAttribute("aria-checked")).toBe("true");
    expect(screen.getByRole("status").textContent).toContain("Arrêté");
    expect(screen.getByText("port occupé")).toBeTruthy();
  });

  it("ignores clicks while a change is applied", async () => {
    let finish: (value: unknown) => void = () => undefined;
    api.SetMCPServer.mockImplementationOnce(() => new Promise((resolve) => (finish = resolve)));
    const toggle = await ready();
    await userEvent.click(toggle);
    expect(toggle.getAttribute("aria-busy")).toBe("true");
    await userEvent.click(toggle);
    expect(api.SetMCPServer).toHaveBeenCalledTimes(1);
    finish({ ...base, enabled: true, running: true });
    await waitFor(() => expect(toggle.getAttribute("aria-busy")).toBeNull());
  });

  it("applies a new port on blur with the current state", async () => {
    await ready();
    const port = screen.getByLabelText("Port") as HTMLInputElement;
    fireEvent.change(port, { target: { value: "48000" } });
    fireEvent.blur(port);
    await waitFor(() => expect(api.SetMCPServer).toHaveBeenCalledWith(false, 48000));
  });

  it("shows the address with a copy button and the tool count", async () => {
    const writeText = vi.fn(async () => undefined);
    Object.defineProperty(navigator, "clipboard", { value: { writeText }, configurable: true });
    await ready();
    expect(screen.getByText(base.url)).toBeTruthy();
    expect(screen.getByText("198 outils")).toBeTruthy();
    const [copyUrl] = screen.getAllByRole("button", { name: "Copier" });
    await userEvent.click(copyUrl);
    expect(writeText).toHaveBeenCalledWith(base.url);
    expect(await screen.findByRole("button", { name: "Copié" })).toBeTruthy();
  });
});

describe("McpSettingsPanel HTTPS", () => {
  beforeEach(() => {
    api.GetMCPStatus.mockResolvedValue({ ...base, enabled: true, running: true });
    api.SetMCPHTTPS.mockImplementation(async (on: boolean) => ({ ...base, enabled: true, running: true, ...(on ? tls : {}) }));
    api.TrustMCPCertificate.mockResolvedValue({ ...base, enabled: true, running: true, ...tls, certTrusted: true });
  });
  afterEach(() => vi.clearAllMocks());

  it("switches to HTTPS: URL, snippet and certificate line change", async () => {
    render(<McpSettingsPanel isAdmin />);
    const toggle = await screen.findByRole("switch", { name: "HTTPS (certificat local)" });
    await waitFor(() => expect(toggle.hasAttribute("disabled")).toBe(false));
    expect(toggle.getAttribute("aria-checked")).toBe("false");
    expect(screen.queryByText(/NODE_EXTRA_CA_CERTS/)).toBeNull();
    await userEvent.click(toggle);
    expect(api.SetMCPHTTPS).toHaveBeenCalledWith(true);
    await waitFor(() => expect(toggle.getAttribute("aria-checked")).toBe("true"));
    expect(screen.getByText(tls.url)).toBeTruthy();
    expect(screen.getByText("Certificat non approuvé sur ce poste · expire le 2036-12-17")).toBeTruthy();
    expect(screen.getByText(/claude mcp add .* https:\/\/127\.0\.0\.1:47811\/mcp/)).toBeTruthy();
    expect(screen.getByText(/NODE_EXTRA_CA_CERTS/).textContent).toContain(tls.caPath);
  });

  it("trusts the certificate on request and shows it", async () => {
    api.GetMCPStatus.mockResolvedValue({ ...base, enabled: true, running: true, ...tls });
    render(<McpSettingsPanel isAdmin />);
    await userEvent.click(await screen.findByRole("button", { name: "Faire confiance au certificat" }));
    expect(api.TrustMCPCertificate).toHaveBeenCalledTimes(1);
    expect(await screen.findByText("Certificat approuvé sur ce poste · expire le 2036-12-17")).toBeTruthy();
    expect(screen.getByRole("button", { name: "Retirer la confiance" })).toBeTruthy();
  });
});
