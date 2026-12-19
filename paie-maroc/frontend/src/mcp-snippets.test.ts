import { describe, expect, it } from "vitest";
import { MCP_CLIENTS, mcpSnippet } from "./mcp-snippets";

const input = { url: "http://127.0.0.1:47811/mcp", port: 47811, key: "rxp_abc", exePath: "/Applications/Radex Paie & RH.app/Contents/MacOS/RadexPaieRH", platform: "mac" as const };

describe("MCP setup snippets", () => {
  it("Claude Code uses the HTTP transport with the bearer header", () => {
    expect(mcpSnippet("claude-code", input).text).toBe(
      'claude mcp add --transport http --scope user radex-paie http://127.0.0.1:47811/mcp --header "Authorization: Bearer rxp_abc"',
    );
  });
  it("Claude Desktop launches the stdio bridge with the key in env", () => {
    const parsed = JSON.parse(mcpSnippet("claude-desktop", input).text);
    expect(parsed.mcpServers["radex-paie"]).toEqual({ command: input.exePath, args: ["mcp-stdio"], env: { RADEX_MCP_KEY: "rxp_abc", RADEX_MCP_PORT: "47811" } });
  });
  it("Gemini uses httpUrl and Antigravity serverUrl", () => {
    expect(JSON.parse(mcpSnippet("gemini", input).text).mcpServers["radex-paie"].httpUrl).toBe(input.url);
    expect(JSON.parse(mcpSnippet("antigravity", input).text).mcpServers["radex-paie"].serverUrl).toBe(input.url);
  });
  it("Codex TOML has url and the Authorization header", () => {
    const text = mcpSnippet("codex", input).text;
    expect(text).toContain('[mcp_servers.radex-paie]');
    expect(text).toContain('url = "http://127.0.0.1:47811/mcp"');
    expect(text).toContain('http_headers = { "Authorization" = "Bearer rxp_abc" }');
  });
  it("Windows paths are escaped in JSON", () => {
    const text = mcpSnippet("claude-desktop", { ...input, platform: "windows", exePath: "C:\\Radex\\RadexPaieRH.exe" }).text;
    expect(JSON.parse(text).mcpServers["radex-paie"].command).toBe("C:\\Radex\\RadexPaieRH.exe");
    expect(MCP_CLIENTS).toHaveLength(5);
  });
  it("HTTPS: https URL everywhere, CA settings per client, none over HTTP", () => {
    const tls = { ...input, url: "https://127.0.0.1:47811/mcp", caPath: "/x/radex-mcp-ca.pem" };
    expect(mcpSnippet("claude-code", tls).text).toContain(" https://127.0.0.1:47811/mcp ");
    expect(JSON.parse(mcpSnippet("claude-code", tls).ca!.text)).toEqual({ env: { NODE_EXTRA_CA_CERTS: "/x/radex-mcp-ca.pem" } });
    expect(JSON.parse(mcpSnippet("claude-desktop", tls).text).mcpServers["radex-paie"].env.RADEX_MCP_CA).toBe("/x/radex-mcp-ca.pem");
    expect(mcpSnippet("gemini", tls).ca!.text).toBe('export NODE_EXTRA_CA_CERTS="/x/radex-mcp-ca.pem"');
    expect(mcpSnippet("gemini", { ...tls, platform: "windows" }).ca!.text).toBe('setx NODE_EXTRA_CA_CERTS "/x/radex-mcp-ca.pem"');
    expect(mcpSnippet("codex", tls).text).toContain('url = "https://127.0.0.1:47811/mcp"');
    expect(JSON.parse(mcpSnippet("antigravity", tls).text).mcpServers["radex-paie"].serverUrl).toBe(tls.url);
    for (const client of MCP_CLIENTS) expect(mcpSnippet(client, input).ca).toBeUndefined();
    expect(JSON.parse(mcpSnippet("claude-desktop", input).text).mcpServers["radex-paie"].env.RADEX_MCP_CA).toBeUndefined();
  });
});
