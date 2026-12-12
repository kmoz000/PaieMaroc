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
  }
}
