import path from "node:path";
// Runs test/ against the Rust build (rust/build, built by `npm run build`); vitest.ts.config.ts runs it against src/.
import { defineConfig } from "vitest/config";
import { cloudflareTest, readD1Migrations } from "@cloudflare/vitest-plugin";

export default defineConfig(async () => {
  const migrations = await readD1Migrations(path.join(import.meta.dirname, "migrations"));
  return {
    plugins: [
      cloudflareTest({
        wrangler: { configPath: "./wrangler.jsonc" },
        miniflare: {
          bindings: { OPERATOR_TOKEN: "test-operator-token-0123456789abcdef", TEST_MIGRATIONS: migrations, RELAY_IMPL: "rust", RELAY_BENCH: process.env.RELAY_BENCH ?? "" },
        },
      }),
    ],
    test: { include: ["test/**/*.test.ts", "bench/**/*.test.ts"], setupFiles: ["./test/apply-migrations.ts"], maxWorkers: 1 },
  };
});
