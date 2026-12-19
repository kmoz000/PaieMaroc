// Setup snippets for AI clients of the local MCP server (Paramètres › MCP).
// Formats checked against each client's official documentation (2026-12):
//  - Claude Code: `claude mcp add --transport http … --header …` (code.claude.com/docs/en/mcp)
//  - Claude Desktop: local (stdio) servers only in claude_desktop_config.json,
//    so it launches the app's `mcp-stdio` bridge (modelcontextprotocol.io)
//  - Codex: ~/.codex/config.toml [mcp_servers.<name>] url + http_headers
//  - Gemini CLI: ~/.gemini/settings.json mcpServers.<name>.httpUrl + headers
//  - Antigravity: mcp_config.json mcpServers.<name>.serverUrl + headers
// HTTPS (local CA of the installation): Claude Code trusts the OS store and
// NODE_EXTRA_CA_CERTS (env of ~/.claude/settings.json, code.claude.com/docs/en/network-config);
// the Claude Desktop bridge pins the CA from RADEX_MCP_CA. NOT yet checked
// against their docs: Gemini CLI (Node, assumed NODE_EXTRA_CA_CERTS), Codex and
// Antigravity (assumed to use the OS trust store, i.e. « Faire confiance »).

export type McpClient = "claude-code" | "claude-desktop" | "codex" | "gemini" | "antigravity";

export const MCP_CLIENTS: McpClient[] = ["claude-code", "claude-desktop", "codex", "gemini", "antigravity"];

export const MCP_SERVER_NAME = "radex-paie";

export type McpSnippet = {
  /** What to do with the snippet (i18n key suffix, see mcp.howto.*). */
  howto: McpClient;
  /** Where the snippet goes (a file path or "terminal"). */
  where: string;
  language: "shell" | "json" | "toml";
  text: string;
  /** HTTPS only: how this client trusts the local CA without the OS store. */
  ca?: { where: string; language: "shell" | "json"; text: string };
};

export type McpSnippetInput = {
  url: string;
  port: number;
  key: string;
  exePath: string;
  platform: "mac" | "windows" | "linux";
  /** Path of the local CA certificate when HTTPS is on. */
  caPath?: string;
};

function bearer(key: string) {
  return `Bearer ${key}`;
}

function json(value: unknown) {
  return JSON.stringify(value, null, 2);
}

function tomlString(value: string) {
  return JSON.stringify(value); // TOML basic strings use the same escapes
}

export function mcpSnippet(client: McpClient, input: McpSnippetInput): McpSnippet {
  const { url, port, key, exePath, platform, caPath } = input;
  const https = Boolean(caPath) && url.startsWith("https://");
  const nodeCA = https
    ? {
        where: "terminal",
        language: "shell" as const,
        text: platform === "windows" ? `setx NODE_EXTRA_CA_CERTS "${caPath}"` : `export NODE_EXTRA_CA_CERTS="${caPath}"`,
      }
    : undefined;
  switch (client) {
    case "claude-code":
      return {
        howto: client,
        where: "terminal",
        language: "shell",
        text: `claude mcp add --transport http --scope user ${MCP_SERVER_NAME} ${url} --header "Authorization: ${bearer(key)}"`,
        ca: https
          ? {
              where: platform === "windows" ? "%USERPROFILE%\\.claude\\settings.json" : "~/.claude/settings.json",
              language: "json",
              text: json({ env: { NODE_EXTRA_CA_CERTS: caPath } }),
            }
          : undefined,
      };
    case "claude-desktop":
      return {
        howto: client,
        where:
          platform === "windows"
            ? "%APPDATA%\\Claude\\claude_desktop_config.json"
            : platform === "mac"
              ? "~/Library/Application Support/Claude/claude_desktop_config.json"
              : "~/.config/Claude/claude_desktop_config.json",
        language: "json",
        text: json({
          mcpServers: {
            [MCP_SERVER_NAME]: {
              command: exePath,
              args: ["mcp-stdio"],
              env: https
                ? { RADEX_MCP_KEY: key, RADEX_MCP_PORT: String(port), RADEX_MCP_CA: caPath }
                : { RADEX_MCP_KEY: key, RADEX_MCP_PORT: String(port) },
            },
          },
        }),
      };
    case "codex":
      return {
        howto: client,
        where: platform === "windows" ? "%USERPROFILE%\\.codex\\config.toml" : "~/.codex/config.toml",
        language: "toml",
        text: `[mcp_servers.${MCP_SERVER_NAME}]\nurl = ${tomlString(url)}\nhttp_headers = { "Authorization" = ${tomlString(bearer(key))} }\n`,
      };
    case "gemini":
      return {
        howto: client,
        where: platform === "windows" ? "%USERPROFILE%\\.gemini\\settings.json" : "~/.gemini/settings.json",
        language: "json",
        text: json({ mcpServers: { [MCP_SERVER_NAME]: { httpUrl: url, headers: { Authorization: bearer(key) } } } }),
        ca: nodeCA,
      };
    case "antigravity":
      return {
        howto: client,
        where: platform === "windows" ? "%USERPROFILE%\\.gemini\\config\\mcp_config.json" : "~/.gemini/config/mcp_config.json",
        language: "json",
        text: json({ mcpServers: { [MCP_SERVER_NAME]: { serverUrl: url, headers: { Authorization: bearer(key) } } } }),
      };
  }
}

export function currentPlatform(): McpSnippetInput["platform"] {
  const ua = typeof navigator === "undefined" ? "" : navigator.userAgent;
  if (/Windows/i.test(ua)) return "windows";
  if (/Mac/i.test(ua)) return "mac";
  return "linux";
}
