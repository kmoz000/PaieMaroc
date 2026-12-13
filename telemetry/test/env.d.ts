declare namespace Cloudflare {
  interface GlobalProps {
    mainModule: typeof import("../src/index");
  }
  interface Env {
    DB: D1Database;
    CRASHES: R2Bucket;
    TELEMETRY: AnalyticsEngineDataset;
    RL_INSTALL: RateLimit;
    RL_IP: RateLimit;
    TELEMETRY_OPERATOR_TOKEN?: string;
    IP_HASH_SALT?: string;
    TEST_MIGRATIONS: import("cloudflare:test").D1Migration[];
  }
}
