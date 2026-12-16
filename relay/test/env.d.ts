declare namespace Cloudflare {
  interface GlobalProps {
    mainModule: typeof import("../src/index");
  }
  interface Env {
    DB: D1Database;
    ROOMS: DurableObjectNamespace<import("../src/room").RoomDO>;
    BACKUPS: R2Bucket;
    OPERATOR_TOKEN?: string;
    IP_HASH_SALT?: string;
    TEST_MIGRATIONS: import("cloudflare:test").D1Migration[];
    /** "rust" (vitest.config.ts) or "ts" (vitest.ts.config.ts). */
    RELAY_IMPL: "rust" | "ts";
    /** Non-empty to run bench/ (npm run bench). */
    RELAY_BENCH: string;
  }
}
