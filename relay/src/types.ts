import type { RoomDO } from "./room";

export interface Env {
  DB: D1Database;
  ROOMS: DurableObjectNamespace<RoomDO>;
  BACKUPS: R2Bucket;
  /** Worker secret (wrangler secret put OPERATOR_TOKEN); at least 32 characters. */
  OPERATOR_TOKEN?: string;
  /** Worker secret salting the IP hashes of the abuse counters. */
  IP_HASH_SALT?: string;
}
