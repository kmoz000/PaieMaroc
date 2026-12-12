// Private upload endpoint for Radex Paie & RH releases. CI (GitHub Actions)
// writes release files into the radex-paierh R2 bucket through this Worker,
// authenticated with PUBLISH_TOKEN. Public reads go through the bucket's own
// custom domains (paie-dl / paie-updates.radex.ma), never through here.
import { cacheControl, contentType, keyRule, safeEqual } from "./rules.js";

const MAX_PART = 95 * 1024 * 1024;

function reply(status, body) {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "content-type": "application/json", "cache-control": "no-store" },
  });
}

export default {
  async fetch(request, env) {
    const url = new URL(request.url);
    if (url.pathname === "/health") return reply(200, { ok: true });
    const token = env.PUBLISH_TOKEN || "";
    const auth = request.headers.get("authorization") || "";
    if (token.length < 32 || !safeEqual(auth, `Bearer ${token}`)) return reply(401, { error: "unauthorized" });

    const match = url.pathname.match(/^\/(o|mpu)\/(.+)$/);
    if (!match) return reply(404, { error: "not_found" });
    const [, mode, rawKey] = match;
    const key = decodeURIComponent(rawKey);
    const rule = keyRule(key);
    if (!rule) return reply(403, { error: "key_not_allowed" });
    const cache = cacheControl(url.searchParams.get("cache") || "");
    const httpMetadata = { contentType: contentType(key), ...(cache ? { cacheControl: cache } : {}) };

    if (rule.immutable && (mode === "o" || url.searchParams.get("action") === "create")) {
      const existing = await env.BUCKET.head(key);
      if (existing) return reply(409, { error: "immutable_exists", size: existing.size });
    }

    if (mode === "o") {
      if (request.method === "HEAD") {
        const existing = await env.BUCKET.head(key);
        return reply(existing ? 200 : 404, existing ? { size: existing.size } : { error: "missing" });
      }
      if (request.method !== "PUT") return reply(405, { error: "method" });
      const length = Number(request.headers.get("content-length") || "0");
      if (!length || length > MAX_PART) return reply(413, { error: "use_multipart_or_bad_length" });
      const object = await env.BUCKET.put(key, request.body, { httpMetadata });
      return reply(200, { key, size: object.size, etag: object.etag });
    }

    // Multipart: action=create | part (PUT, uploadId, part) | complete | abort.
    const action = url.searchParams.get("action") || "";
    if (request.method === "POST" && action === "create") {
      const upload = await env.BUCKET.createMultipartUpload(key, { httpMetadata });
      return reply(200, { uploadId: upload.uploadId });
    }
    const uploadId = url.searchParams.get("uploadId") || "";
    if (!uploadId) return reply(400, { error: "uploadId" });
    const upload = env.BUCKET.resumeMultipartUpload(key, uploadId);
    if (request.method === "PUT" && action === "part") {
      const part = Number(url.searchParams.get("part") || "0");
      const length = Number(request.headers.get("content-length") || "0");
      if (!Number.isInteger(part) || part < 1 || part > 10000) return reply(400, { error: "part" });
      if (!length || length > MAX_PART) return reply(413, { error: "part_too_large" });
      const uploaded = await upload.uploadPart(part, request.body);
      return reply(200, { partNumber: uploaded.partNumber, etag: uploaded.etag });
    }
    if (request.method === "POST" && action === "complete") {
      const body = await request.json().catch(() => null);
      if (!body || !Array.isArray(body.parts) || body.parts.length === 0) return reply(400, { error: "parts" });
      const object = await upload.complete(body.parts.map((p) => ({ partNumber: Number(p.partNumber), etag: String(p.etag) })));
      return reply(200, { key, size: object.size, etag: object.etag });
    }
    if (request.method === "POST" && action === "abort") {
      await upload.abort();
      return reply(200, { aborted: true });
    }
    return reply(400, { error: "action" });
  },
};
