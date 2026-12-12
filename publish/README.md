# radex-paierh-publish

Private Cloudflare Worker that lets CI write release files into the R2 bucket
`radex-paierh` (served publicly by `paie-dl.radex.ma` and
`paie-updates.radex.ma`). It exists because CI has no R2 API token.

- Auth: `Authorization: Bearer $PUBLISH_TOKEN` (Worker secret = GitHub secret).
- Allowed keys only: `latest/<file>`, `vX.Y.Z/<file>` (immutable),
  `stable/manifest.json`, `releases/X.Y.Z/...` (immutable). No delete, no list.
- `PUT /o/<key>?cache=<value>` for files ≤ 95 MB; multipart for larger:
  `POST /mpu/<key>?action=create`, `PUT …?action=part&uploadId=&part=N`,
  `POST …?action=complete&uploadId=` with `{"parts":[{partNumber,etag}]}`.
- CI client: `paie-maroc/scripts/r2put.sh`.

Tests: `node --test test/`. Deploy: `npx wrangler deploy` (Radex account).
