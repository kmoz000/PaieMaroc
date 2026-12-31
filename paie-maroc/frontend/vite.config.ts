import type { Plugin } from "vite";
import { defineConfig } from "vitest/config";
import react from "@vitejs/plugin-react";

// `vite` dev only (wails dev): the React refresh preamble is an inline script
// and HMR talks over a WebSocket on another port, so the policy of index.html
// is relaxed there. Builds keep the strict policy unchanged.
function devContentSecurityPolicy(): Plugin {
  return {
    name: "radex-dev-csp",
    apply: "serve",
    transformIndexHtml(html) {
      return html.replace(/(http-equiv="Content-Security-Policy" content=")([^"]*)"/, (_match, head: string, policy: string) =>
        `${head}${policy
          .replace("script-src 'self'", "script-src 'self' 'unsafe-inline'")
          .replace("connect-src 'self'", "connect-src 'self' ws: wss: http://localhost:* http://127.0.0.1:*")}"`,
      );
    },
  };
}

// https://vitejs.dev/config/
export default defineConfig({
  plugins: [react(), devContentSecurityPolicy()],
  test: {
    environment: "jsdom",
    setupFiles: "./src/test-setup.ts",
    // One worker by default: this Mac is shared by several sessions.
    // A run can still ask for more with --maxWorkers=N.
    maxWorkers: 1,
  },
});
