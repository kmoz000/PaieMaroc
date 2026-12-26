// Minimal MCP client for the e2e specs: JSON-RPC over the app's local
// Streamable HTTP endpoint (stateless, JSON answers), HTTPS with the
// instance's own CA (Paramètres › MCP › HTTPS; never the system trust store),
// bearer MCP key. 429 answers are retried after Retry-After.
import { request } from "node:https";
import { request as httpRequest } from "node:http";
import { readFileSync } from "node:fs";
import { checkServerIdentity } from "node:tls";

const PROTOCOL = "2025-06-18";
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));

/** One raw POST; resolves { status, headers, body } (never rejects on HTTP errors). */
export function rawPost({ port, ca, secret, body, headers = {}, host = `127.0.0.1:${port}`, plain = false, timeout = 120000 }) {
  const payload = typeof body === "string" ? body : JSON.stringify(body);
  const send = plain ? httpRequest : request;
  return new Promise((resolve, reject) => {
    const req = send({
      host: "127.0.0.1", port, path: "/mcp", method: "POST", timeout,
      // The certificate is checked against 127.0.0.1 whatever Host header a test sends.
      agent: false,
      ...(plain ? {} : { ca, checkServerIdentity: (_, cert) => checkServerIdentity("127.0.0.1", cert) }),
      headers: {
        Host: host,
        "Content-Type": "application/json",
        Accept: "application/json, text/event-stream",
        "MCP-Protocol-Version": PROTOCOL,
        ...(secret ? { Authorization: `Bearer ${secret}` } : {}),
        ...headers,
        "Content-Length": Buffer.byteLength(payload),
      },
    }, (res) => {
      const chunks = [];
      res.on("data", (c) => chunks.push(c));
      res.on("end", () => resolve({ status: res.statusCode, headers: res.headers, body: Buffer.concat(chunks).toString("utf8") }));
    });
    req.on("timeout", () => req.destroy(new Error("MCP : délai dépassé")));
    req.on("error", reject);
    req.end(payload);
  });
}

/** Parses a JSON or SSE (event-stream) JSON-RPC answer. */
function parseRPC(body) {
  const text = body.trim();
  if (text.startsWith("{")) return JSON.parse(text);
  const data = text.split("\n").filter((l) => l.startsWith("data:")).map((l) => l.slice(5).trim()).join("");
  return JSON.parse(data);
}

/**
 * mcpClient({ port, caPath, secret, name }) → { rpc, call, tools, callMethod, view }.
 * call(tool, args): the tool's result, JSON-decoded; throws McpToolError on isError.
 */
export function mcpClient({ port, caPath, ca, secret, name = "mcp" }) {
  const caPem = ca || (caPath ? readFileSync(caPath) : undefined);
  let id = 0;
  let initialized = false;
  let toolList = null;
  const stats = { calls: 0, retried429: 0 };

  async function rpc(method, params, { retries = 40 } = {}) {
    for (let attempt = 0; ; attempt++) {
      const res = await rawPost({ port, ca: caPem, secret, body: { jsonrpc: "2.0", id: ++id, method, params } });
      if (res.status === 429 && attempt < retries) {
        stats.retried429++;
        await sleep(Math.max(1, Number(res.headers["retry-after"]) || 1) * 1000);
        continue;
      }
      if (res.status !== 200) {
        const error = new Error(`${name} ${method}: HTTP ${res.status} ${res.body.trim().slice(0, 300)}`);
        error.status = res.status;
        throw error;
      }
      const answer = parseRPC(res.body);
      if (answer.error) {
        const error = new Error(`${name} ${method}: JSON-RPC ${answer.error.code} ${answer.error.message}`);
        error.rpc = answer.error;
        throw error;
      }
      return answer.result;
    }
  }

  async function init() {
    if (initialized) return;
    await rpc("initialize", { protocolVersion: PROTOCOL, capabilities: {}, clientInfo: { name: "radex-e2e", version: "1" } });
    initialized = true;
  }

  async function tools() {
    await init();
    if (!toolList) toolList = (await rpc("tools/list", {})).tools;
    return toolList;
  }

  /** Calls a tool; returns its decoded JSON result (or the text). */
  async function call(tool, args = {}) {
    await init();
    stats.calls++;
    const result = await rpc("tools/call", { name: tool, arguments: args });
    const text = (result.content || []).filter((c) => c.type === "text").map((c) => c.text).join("");
    if (result.isError) {
      const error = new Error(`${name} ${tool}: ${text}`);
      error.toolError = text;
      throw error;
    }
    try {
      return JSON.parse(text);
    } catch {
      return text;
    }
  }

  /** ListEmployees -> list_employees (same rule as mcpToolName in mcp_server.go). */
  const toolName = (method) => {
    const isUpper = (c) => c && c !== c.toLowerCase();
    const isLower = (c) => c && c !== c.toUpperCase();
    let out = "";
    for (let i = 0; i < method.length; i++) {
      const r = method[i];
      if (isUpper(r)) {
        if (i > 0 && (isLower(method[i - 1]) || isLower(method[i + 1]))) out += "_";
        out += r.toLowerCase();
      } else out += r;
    }
    return out;
  };

  /** Calls an App method by its Go name with positional args (parameter names from tools/list). */
  async function callMethod(method, ...args) {
    const list = await tools();
    const tool = toolName(method);
    const entry = list.find((t) => t.name === tool);
    if (!entry) throw new Error(`${name}: outil ${tool} absent pour cette clé`);
    const names = entry.inputSchema?.required || [];
    if (args.length > names.length) throw new Error(`${name} ${tool}: ${args.length} arguments pour ${names.length} paramètres`);
    const input = {};
    names.forEach((n, i) => { if (i < args.length && args[i] !== undefined) input[n] = args[i]; });
    return call(tool, input);
  }

  /**
   * A view usable by lib/sync-matrix.mjs (settle, dump) and lib/data.mjs
   * (allPages): every read goes through this MCP key instead of the bindings.
   */
  function view(instance) {
    return { instance, call: (method, ...args) => callMethod(method, ...args), mcp: client };
  }

  const client = { name, port, rpc, call, tools, callMethod, view, toolName, stats };
  return client;
}
