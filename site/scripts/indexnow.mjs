// Tells IndexNow search engines (Bing, Yandex, Seznam, Naver…) that every URL
// of the sitemaps changed. Run after a deploy: npm run indexnow
// The key file src/static/<key>.txt is served at the site root and proves
// ownership; Google does not use IndexNow (use Search Console for Google).
import { readdirSync, readFileSync } from "node:fs";
import path from "node:path";

const host = "paie.radex.ma";
const staticDir = path.join(import.meta.dirname, "..", "src", "static");
const keyFile = readdirSync(staticDir).find((name) => /^[0-9a-f]{32}\.txt$/.test(name));
if (!keyFile) throw new Error("IndexNow key file missing in src/static");
const key = keyFile.replace(/\.txt$/, "");

const sitemap = async (url) => (await (await fetch(url)).text());
const index = await sitemap(`https://${host}/sitemap.xml`);
const children = [...index.matchAll(/<loc>([^<]+)<\/loc>/g)].map((m) => m[1]).filter((u) => !u.includes("sitemap-images"));
const urls = new Set();
for (const child of children) for (const m of (await sitemap(child)).matchAll(/<loc>([^<]+)<\/loc>/g)) urls.add(m[1]);

const response = await fetch("https://api.indexnow.org/indexnow", {
  method: "POST",
  headers: { "content-type": "application/json; charset=utf-8" },
  body: JSON.stringify({ host, key, keyLocation: `https://${host}/${key}.txt`, urlList: [...urls] }),
});
console.log(`IndexNow: ${urls.size} URL(s) → HTTP ${response.status}`);
if (response.status >= 300) process.exit(1);
