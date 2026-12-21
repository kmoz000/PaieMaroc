# Radex Paie & RH relay protocol — v1

The relay (`paie-relay.radex.ma`, a Cloudflare Worker + one Durable Object
per room + D1 + R2) lets the instances of one company ("room") share an
append-only, hash-chained, signed change log. Payloads are end-to-end
encrypted: the relay stores and forwards ciphertext and enforces the rules
below (the "contract") on the clear metadata only.

## 1. Encodings and primitives

| item | definition |
| --- | --- |
| `b64(x)` | base64url **without padding** |
| `hex(x)` | lowercase hexadecimal |
| `H(x)` | SHA-256 |
| signature | Ed25519 (RFC 8032, pure) |
| KEM | hybrid X25519 (RFC 7748) + ML-KEM-768 (FIPS 203) |
| AEAD | AES-256-GCM, 12-byte random nonce, 16-byte tag |
| KDF | HKDF-SHA256 (RFC 5869) |

All canonical strings below are UTF-8, fields separated by a single `\n`,
no trailing newline. Integers are base-10 without leading zeros.

## 2. Identities

Each instance (a "member": a PC/site) owns three key pairs generated locally:

* `sigPub` — Ed25519 public key, 32 bytes
* `xPub` — X25519 public key, 32 bytes
* `kemPub` — ML-KEM-768 encapsulation key, 1184 bytes

```
kid      = hex(H(sigPub))[0:32]
keysHash = hex(H("PAIE-KEYS-v1" || 0x00 || sigPub || xPub || kemPub))
```

Private keys are stored as seeds (Ed25519 32 B, X25519 32 B, ML-KEM 64 B) in
`<data dir>/relay/identity.json`, mode 0600, never in the PostgreSQL database
(so database backups never carry them).

## 3. Rooms

The first instance chooses a random 16-byte `salt` and derives the room id
from its own signing key, which pins the owner for every later member:

```
room = hex(H("PAIE-ROOM-v1\n" + b64(ownerSigPub) + "\n" + b64(salt)))[0:32]
```

The relay rejects a registration whose room id does not match.

Room settings (operator-controlled, stored in D1 and mirrored in the DO):

| setting | default | meaning |
| --- | --- | --- |
| `rateLimitBps` | 102400 | per-member token bucket, bytes/second |
| `tokenMaxUses` | 3 | maximum uses of a join token (cap; a token may ask for fewer) |
| `backupEnabled` | false | premium encrypted backups in R2 |
| `backupQuotaBytes` | 0 | total R2 bytes allowed for the room |
| `suspended` | false | refuses every member request |

## 4. Roles, claims and scopes

Roles: `owner`, `admin`, `paie` (payroll manager), `lecteur` (read only).

| scope | allowed roles | change kinds |
| --- | --- | --- |
| `settings` | owner, admin | `settings.save`, `site.save`, `site.delete`, `user.command`, `matricule_scheme.save` |
| `payroll` | owner, admin, paie | `employee.save`, `employee.delete`, `period.create`, `period_employee.save`, `period_employee.remove`, `period.snapshots`, `period.close`, `period.reopen`, `period.delete`, `leave.save`, `leave.delete`, `user.directory`, `installation.code` |
| `attendance` | owner, admin, paie | `navette.save`, `punch.batch`, `punch.correct` |

The relay only sees the scope; kinds and sites are inside the ciphertext and
are checked by every client (§8). Clients older than a kind skip it as
unknown, so every instance of a group must run a version that knows the kinds
in use.

A member's role is carried by a **claim** signed by its issuer:

```
claim = "PAIE-CLAIM-v1\n" room "\n" kid "\n" role "\n" sites "\n" keysHash "\n" issuerKid "\n" iat
```

`sites` is `*` (all sites) or the comma-joined, sorted list of site ids.
`iat` is unix milliseconds.

Grant rules, checked by the relay and re-checked by every client:

* the owner claim is self-issued (`issuer == kid == room owner`), role `owner`, sites `*`;
* only the owner may issue `admin` claims;
* the owner or an `admin` may issue `paie` and `lecteur` claims;
* an issuer limited to some sites may only grant a subset of its own sites;
* every claim chains back to the owner through members whose claims are valid.

**Revocation** is a signed statement, never just a relay flag:

```
revocation = "PAIE-REVOKE-v1\n" room "\n" kid "\n" revokerKid "\n" afterSeq "\n" ts
```

The owner may revoke anyone but itself; an admin may revoke `paie`/`lecteur`
members whose sites are within its own. `afterSeq` is the chain head the
revoker knew: events by `kid` with `seq > afterSeq` are invalid. The relay
checks the rule and signature, stores the statement and publishes it in
`/state` (`revokedBy`, `revokeAfter`, `revokeTs`, `revokeSig`). Clients count
a revocation only if the statement verifies against a verified revoker, keep
it in a local sticky record (a relay cannot later "un-revoke"), reject that
member's later events and any key wrap it signs, and refuse to rotate the key
while the relay still lists a locally revoked member as active.

**Owner policies.** The owner signs group policy statements. Version 2 (the
current format) is a hash chain:

```
policy2      = "PAIE-POLICY-v2\n" room "\n" seq "\n" prev "\n" name "\n" value "\n" ts "\n" admittedHash
admittedHash = hex(SHA-256(join(sorted unique admitted kids, "\n")))   ; SHA-256("") when empty
hash(stmt)   = hex(SHA-256(policy2))
```

`seq` counts from 1 and grows by one; `prev` is the hash of the previous
statement. The first v2 statement links to the group's last v1 statement
(`hex(SHA-256(policy1))`, see migration below) or, if there never was one, to
64 zeros. `ts` is strictly greater than the previous statement's (v1 or v2).
For `ownerOnlyAdmit` = `1`, `admitted` is the snapshot of every member whose
claim was issued by someone other than the owner (`issuer != ownerKid`) and
that the relay lists as `active` or `revoked` when the owner turns the policy
on (revoked ones stay listed so their events before the revocation still
verify; being listed never makes an invalid claim valid). For `0`,
`admitted` is empty.

`POST /policy {v: 2, seq, prev, name, value, ts, admitted, sig}` is accepted
only from the room owner, with `|now − ts| ≤ 300 s`, the signature valid, and
`seq`/`prev`/`ts` following the stored head (`409 stale_policy` otherwise).
For `1` the relay also requires `admitted` to equal its own list of
admin-admitted members (`409 policy_snapshot`): an admission racing the
toggle forces the owner client to refresh and re-sign. A room keeps at most
200 statements (`409 policy_chain_full`). `/state` publishes the **whole**
chain, oldest first, as `policyChain: [{v, seq, prev, name, value, ts,
admitted, sig}]`, and the frozen v1 statements as `policies` (below); a
`settings` message is broadcast.

Clients verify the chain from the owner key pinned by the room id (signature,
contiguous `seq`, `prev` links, increasing `ts`, sorted snapshot, empty
snapshot for `0`) and keep it in their identity file. The chain the relay
serves must extend the local one: a shorter chain (statement hidden or
rolled back), a different statement at a known position, a gap or an
unverifiable statement stops the sync with an error ("relais non fiable")
and the local chain stays enforced.

| name | values | default | effect |
| --- | --- | --- | --- |
| `ownerOnlyAdmit` | `1` / `0` | `0` | `1`: only the owner admits pending members. The relay answers `403 owner_only_admission` to an admin's `admit`; admin clients leave joiners pending (they do not reject them) until the owner is online. |

**Admission rule.** For every `1` statement *S* of the chain, a claim issued
by a non-owner is valid only if its kid is in *S*'s snapshot, or its `iat` is
after the next statement of the chain (the period was closed when it was
issued). While *S* is the latest statement, `iat` does not matter: only the
snapshot counts, so a backdated `iat` never brings a member in. After an
`off`, admin claims dated after it are valid again; a claim issued during an
owner-only period stays invalid unless it was in that period's snapshot,
even once listed in a later snapshot. Clients refuse a failing claim as
unverifiable, like any invalid claim. To survive clock skew, an admin client
never dates a claim at or before the newest policy statement it knows.

**Version 1 (legacy, frozen).**

```
policy1 = "PAIE-POLICY-v1\n" room "\n" name "\n" value "\n" ts
```

`POST /policy {name, value, ts, sig}` (no `v`) is accepted while the room has
no v2 statement, with `ts` greater than the stored one; only the latest v1
statement per name is stored and published as `policies: [{name, value, ts,
sig}]`. Clients keep the newest verified one and its owner-only windows
`(on.ts + 5 min, off.ts)`, and refuse non-owner claims whose `iat` falls
inside a window (this does not stop a backdated `iat`, and a client offline
across an on→off pair never learns that window; v2 closes both gaps).

**Migration v1 → v2.** Nothing is rewritten: the next toggle by an updated
owner client signs a v2 statement with `seq = 1` and `prev` = hash of the
room's v1 statement. From then on the relay refuses v1 statements
(`409 policy_v2`) and keeps publishing the last v1 statement so fresh
clients verify the link. Clients keep the v1 windows they recorded (closing a
still open one at the first v2 statement's `ts`) and apply the v2 rule from
there. The relay must be updated before any owner client signs v2. Instances
still running a v1-only version keep their last v1 view (the relay still
enforces the current value on `admit`), so every instance of a group should
be updated.

(Decision: the brief asked for owner-signed claims; admin-issued claims for
`paie`/`lecteur` are allowed so a site admin can onboard a twin while the
owner PC is offline. The chain is verified end to end.)

## 5. Request authentication

Every member request carries:

```
X-Paie-Kid:   <kid>
X-Paie-Ts:    <unix ms>
X-Paie-Nonce: b64(16 random bytes)
X-Paie-Sig:   b64(Ed25519(sk, canonicalRequest))

canonicalRequest = "PAIE-REQ-v1\n" METHOD "\n" path "\n" rawQuery "\n" ts "\n" nonce "\n" hex(H(body))
```

`path` is the URL path (e.g. `/v1/rooms/<room>/events`), `rawQuery` the query
string without `?` (empty when absent), `body` the exact request bytes (empty
for GET). The relay accepts `|now − ts| ≤ 300 s` and rejects a nonce already
seen in that room in the last 10 minutes. For `register` and `join` the key is
the one in the body (`kid` must equal `hex(H(sigPub))[0:32]`).

## 6. Group content keys and wraps

The room content key `K_e` (32 random bytes) has an epoch `e`, starting at 1.
It is wrapped to each member's hybrid public key:

```
ctx   = "PAIE-WRAP-v1\n" room "\n" e "\n" recipientKid
(ephSk, ephPub) = X25519 keypair;  ssX = X25519(ephSk, xPub)
(ctK, ssK)      = ML-KEM-768.Encaps(kemPub)
KEK   = HKDF-SHA256(ikm = ssK || ssX, salt = H(ctK || ephPub || xPub), info = ctx, L = 32)
c     = AES-256-GCM(KEK, nonce, K_e, aad = ctx)
wrap  = b64(0x01 || ephPub[32] || ctK[1088] || nonce[12] || c[48])        (1181 bytes)
wrapSig = Ed25519(wrapperSk, "PAIE-WRAPSIG-v1\n" room "\n" e "\n" recipientKid "\n" hex(H(wrapBytes)))
```

The secret only holds if *both* X25519 and ML-KEM-768 hold, so it resists a
future quantum attacker who records traffic today. Wrappers must be `owner`
or `admin`; clients verify `wrapSig` against a verified claim before
unwrapping. A new member receives wraps for **every** epoch so it can decrypt
the full history. When a member is revoked, an admin wraps a fresh `K_{e+1}`
to every remaining active member (`POST /keys`); the relay then refuses
events with an older epoch. Clients never accept a room epoch lower than the
highest key they hold, always encrypt with that highest key, and store a new
key only after the relay accepted it (their own wrap restores it after a
crash). A failed rotation is retried by the sync loop until it succeeds.

## 7. Join tokens

An admin creates a token locally and shows it once:

```
token = "paie1." + b64(JSON{"u": relayURL, "r": room, "t": tokenId, "s": b64(relaySecret), "m": b64(macSecret)})
```

* `tokenId`: b64(16 random bytes); `relaySecret`, `macSecret`: 32 random bytes each.
* The relay stores only `hex(H(relaySecret))`, the role, sites, max uses,
  expiry and an opaque `sealed` blob = `b64(nonce || AES-GCM(K_e, nonce,
  JSON{"m","role","sites"}, aad = "PAIE-TOKEN-v1\n" room "\n" tokenId))`. It never
  sees `macSecret`.
* The joiner sends `relaySecret` (compared in constant time against the hash;
  the use counter is incremented atomically, at most `maxUses` times, before
  `expiresAt`) and `joinMac = b64(HMAC-SHA256(macSecret, "PAIE-JOIN-v1\n" room "\n" tokenId "\n" kid "\n" keysHash))`.
* An online owner/admin decrypts `sealed`, checks `joinMac`, the role and
  the sites, then signs the claim and wraps every epoch key to the joiner
  (`POST /members/<kid>/admit`). A relay that substitutes its own key for the
  joiner's cannot produce a valid `joinMac`, so it never receives `K_e`.

## 8. Events (the chain)

```
canonicalEvent = "PAIE-EVENT-v1\n" room "\n" seq "\n" prev "\n" author "\n" ts "\n" epoch "\n" scope "\n" hex(H(ctBytes))
sig   = Ed25519(authorSk, canonicalEvent)
hash  = hex(H(canonicalEvent || sigBytes))
aad   = "PAIE-EVENT-AAD-v1\n" room "\n" seq "\n" author "\n" epoch "\n" scope
ct    = b64(nonce[12] || AES-256-GCM(K_epoch, nonce, plaintext, aad))
```

The genesis `prev` is 64 zeros. Wire form:

```json
{"seq":7,"prev":"…64 hex…","author":"…kid…","ts":1765500000000,"epoch":1,
 "scope":"payroll","ct":"…b64…","sig":"…b64…","hash":"…64 hex…"}
```

Plaintext (JSON):

```json
{"v":1,"id":"<random id>","changes":[{"kind":"employee.save","site":"SITE-01","data":{…}}]}
```

Every change is an idempotent upsert/delete keyed by its entity id; one event
carries changes of a single scope. Rows whose local key is a database
sequence (leaves, punches, punch corrections) carry a group-wide `syncId`
(random UUID; for punches read from a device with a serial number,
`"d-" + hex(H("PAIE-PUNCH-v1\n" serial "\n" deviceUser "\n" externalId "\n" occurredAt))[0:32]`
so two instances reading the same device agree).

Change data and rules (sites are derived from the data and the local records,
never trusted from the header):

| kind | data | rule |
| --- | --- | --- |
| `employee.save` / `period_employee.save` (identity rule) | employee (with `personUid`, a random UUID set at creation, never edited) | if the matricule already exists locally for **another person** the change is refused and recorded once as a visible conflict (`sync_conflicts`, notifications); the local record is never overwritten. Same person = equal CIN (or foreign document type + number), else equal `personUid` when both have one; without any comparable identity the records are assumed equal (legacy data). When the same person carries two UIDs, the smaller one is kept on both sides. Older clients send no `personUid`: the identity documents decide. An `exitDate` (AAAA-MM-JJ) in the employee removes them from the local draft months after the exit month |
| `period_employee.remove` | `{period, employeeId}` | « Retirer de ce mois »: employee within the author's sites; deletes that month's entry of a draft month (a closed month refuses it); unknown employee or entry: no-op |
| `matricule_scheme.save` | the numbering scheme without `installationCode` (`{mode, prefix, separator, siteSegment, siteCodes, yearSegment, width, start, allowEdit}`) | accepted from the `owner` (main site) only; each instance keeps its own installation code and counters |
| `installation.code` | `{code}` (1–6 `A–Z0–9`) | the code the author adds to its automatic matricules, stored under the verified author kid; the **first claim in chain order wins**: a code already held by another kid is refused and recorded as a conflict on every instance (the main site's included), so the group agrees on one owner per code. While sync is on, an installation cannot number automatically without a code of its own |
| `site.delete` | `{id}` | site within the author's sites; `SITE-01` is never deleted |
| `period.snapshots` | `{closeId, period, snapshots: {employeeId: snapshotJSON}}` | all-sites author; staged until the matching `period.close` |
| `period.close` | `{closeId, period, closedAt, count, digest}` | all-sites author; applied atomically only if the staged snapshots of `closeId` number `count` and `digest = hex(H(Σ id 0x00 snapshot 0x0a))` over sorted ids. The month then holds exactly those employees with those frozen pays (snapshot JSON written verbatim, entry columns from the snapshot) and `closed_at = closedAt`, whatever its local state, so a closed month is identical on every instance. Snapshots are chunked (≈ 96 KiB per change) to fit events. |
| `period.reopen` / `period.delete` | `{period}` | all-sites author; no-op when already reopened / absent; deleting a closed month is refused, as locally |
| `leave.save` / `leave.delete` | `{syncId, employeeId, leaveType, startDate, endDate, days, status, note}` / `{syncId}` | employee (new and current) within the author's sites; the local overlap check is not applied (chain order decides) |
| `punch.batch` | `{punches: [{syncId, employeeId, deviceUserId, externalId, occurredAt, direction, verification, source, note, edited}]}` | ≤ 400 punches per change, grouped by employee site; unlinked punches stay local; device ids are local and not carried |
| `punch.correct` | `{punch, change: {syncId, action, reason, changedBy, beforeJson, afterJson, changedAt}}` | the audit record is kept, attributed to `changedBy (instance label)` |
| `user.directory` | `{publishedAt, users: [{username, displayName, role, enabled, paused, allowedModules, siteIds, managedByMain, mustChangePassword, lastLoginAt}], acks: [{commandId, status, detail}]}` | the publishing instance's accounts (never a password hash), stored under the verified author kid (newest `publishedAt` wins); `acks` settle only the commands issued to that author |
| `user.command` | `{commandId, targetKid, op: upsert\|reset\|delete\|release, username, displayName, role, enabled, paused, allowedModules, siteIds, passwordHash?}` | applied only by the instance whose kid is `targetKid` and only from the `owner` (otherwise audited as refused); `passwordHash` is the Argon2id hash of a temporary password (forced change at next login), never a plaintext; one transaction with the audit row keyed by `commandId` (replays are no-ops); refused when it would leave no active admin or delete an account with signed punch corrections. Older clients skip both kinds (unknown kind). |

Volume: large outboxes (device punches, month closes) are sent as events of
at most 160 KiB, in steps of about 1 MiB per sync round, and pace themselves
on the relay's `429 Retry-After` (100 KB/s per instance by default); the
retry budget restarts whenever the chain cursor advances.

**Contract (relay):** an event is appended only if the author is an *active*
member, the room is not suspended, `scope` is allowed for the author's role,
`epoch` equals the room epoch, `seq == head.seq + 1` and `prev == head.hash`
(otherwise `409 {"error":"conflict","head":{…}}` — the client catches up,
re-encrypts and re-signs, then retries), `|ts − now| ≤ 600 s`, the signature
is valid, the ciphertext is ≤ 256 KiB, and the author's token bucket has room.
All awaits happen before the head check, which runs synchronously with the
append, so two submissions cannot fork the chain.

**Clients** re-verify everything: linkage, hash, signature, the author's
claim chain, role ↔ scope, every change kind ↔ scope, that every change's
site is covered by the author's claim, that the author is not revoked as of
that seq, and that the event's epoch is not lower than the epoch of the last
applied event (stored with the cursor). An event failing a content check is
skipped (recorded, cursor advanced) the same way on every honest client; a
broken linkage or hash, or an author whose claim cannot be verified, stops the
sync (reported in the status) rather than risking divergence. Conflicts are resolved by chain
order: the last event in the chain wins, including the author's own events,
which are applied when they come back in order.

## 9. HTTP API

All bodies are JSON (≤ 512 KiB) except backups (≤ 32 MiB each, within the room quota). Errors: `{"error": code, "message": text}`.

| method & path | auth | purpose |
| --- | --- | --- |
| `GET /v1/health` | none | liveness |
| `POST /v1/rooms/<room>/register` | self-signed | `{salt,label,member{sigPub,xPub,kemPub,label},claim{iat,sig},wrap{wrap,sig}}` |
| `POST /v1/rooms/<room>/join` | self-signed | `{tokenId,secret,member{…},joinMac}` → member `pending` |
| `GET /v1/rooms/<room>/state` | member (pending ok) | room, settings, head, epoch, me, members with claims |
| `GET /v1/rooms/<room>/keys` | member (pending ok) | my wraps `[{epoch,wrap,by,sig}]` |
| `POST /v1/rooms/<room>/keys` | owner/admin | rekey: `{epoch:e+1,wraps:[{kid,wrap,sig}]}` covering all active members |
| `POST /v1/rooms/<room>/tokens` | owner/admin | `{id,secretHash,role,sites,maxUses?,ttlSeconds?,sealed,sealedEpoch}` |
| `GET /v1/rooms/<room>/tokens` | owner/admin | token list (hashes are never returned) |
| `DELETE /v1/rooms/<room>/tokens/<id>` | owner/admin | revoke a token |
| `POST /v1/rooms/<room>/members/<kid>/admit` | owner/admin | `{role,sites,iat,claimSig,wraps:[{epoch,wrap,sig}]}` |
| `POST /v1/rooms/<room>/members/<kid>/revoke` | owner/admin | `{afterSeq,ts,sig}` signed revocation (§4) |
| `POST /v1/rooms/<room>/events` | active member | append (body = event without `author`/`hash`) |
| `GET /v1/rooms/<room>/events?after=N&limit=L` | active member | `{events,head,more}`; `L ≤ 500`, ≤ 1 MiB per page |
| `GET /v1/rooms/<room>/ws` | active member | WebSocket push (hibernating) |
| `POST /v1/rooms/<room>/policy` | owner | owner-signed policy statement: next v2 chain statement, or legacy v1 before the chain starts (§4) |
| `PUT /v1/rooms/<room>/backups/<name>` | owner or all-sites admin | encrypted snapshot (octet-stream); `403 backup_disabled` unless enabled |
| `GET /v1/rooms/<room>/backups[/<name>]` | active member | list / download |
| `DELETE /v1/rooms/<room>/backups/<name>` | owner or all-sites admin | delete |
| `GET /v1/operator/stats` | `Authorization: Bearer OPERATOR_TOKEN` | totals |
| `GET /v1/operator/rooms[/<room>]` | operator | rooms, members, last seen, volume |
| `PATCH /v1/operator/rooms/<room>` | operator | `{rateLimitBps,tokenMaxUses,backupEnabled,backupQuotaBytes,suspended}` |
| `GET/PATCH /v1/operator/settings` | operator | `{registrations_open,max_rooms,register_per_ip_day,join_per_ip_hour}` |
| `GET /operator` | none (page asks for the token) | minimal dashboard |

Edge abuse limits (before the room object): `register` is refused when
`registrations_open` is 0 (`403 registrations_closed`) or the room count
reached `max_rooms` (`503 rooms_full`), and is limited to
`register_per_ip_day` (default 5) per client IP; `join` and token creation
share `join_per_ip_hour` (default 60). Over the limit: `429 ip_rate_limited`
with `Retry-After`. IPs are counted under `H(salt, IP)` only (salt = worker
secret `IP_HASH_SALT`); raw addresses are never stored.

Rate limiting: one token bucket per member, refilled at `rateLimitBps`,
capacity `max(5 × rate, 1 MiB)` (so one maximal event always fits). Every
authenticated request is charged `max(1 KiB, body bytes)` up front, whether
it succeeds or fails (backup uploads: 1 KiB, bounded by the quota); events
pages are also charged their response size and backup downloads their object
size (capped at one bucket). When empty: `429` with `Retry-After` (s).

WebSocket messages (server → client, JSON): `{"t":"hello","head":{seq,hash},"epoch":e}`,
`{"t":"event","event":{…}}`, `{"t":"member","kid":…,"status":…}`,
`{"t":"rekey","epoch":e}`, `{"t":"settings"}`. The client sends `ping`
(answered `pong` without waking the object). A revoked member's sockets are
closed with code 4003.

Backups (client format). A backup is the application's logical dump
(`.paiebak`) sealed with the newest group content key:

```
blob = "PAIEBKP1" || uint32be(epoch) || nonce[12] || AES-256-GCM(K_epoch, nonce, paiebak, aad)
aad  = "PAIE-BACKUP-v1\n" room "\n" name "\n" epoch
```

The name is bound in the AAD (a relay renaming objects is detected); members
keep every epoch key, so backups made before a rekey still open. Restoring
goes through the application's restore path (safety copy of the current
data first). Optional daily upload from one PC (local setting, default off);
the 7 newest automatic backups (`auto-` prefix) are kept, manual ones are
never deleted automatically.

## 10. Leaving a group

"Quitter / réinitialiser la synchronisation" deletes the local identity file
(keys, content keys, membership) and the applied-chain cursor and outbox of
the room. The relay is not told: the old kid stays listed (and, if revoked,
stays revoked) until an administrator revokes it. The PC can then join with a
new token as a new member. Resetting the owner PC leaves the group without an
owner (no new admins, no policy changes).

## 11. Threat model

The relay **sees**: room ids, member kids, public keys, labels, roles and site
lists (needed to enforce the contract), event sizes, timestamps, scopes, IP
addresses, join token hashes, backup sizes.

The relay **cannot**: read payroll data (salaries, CIN, RIB, attendance),
read the content keys or `macSecret`, forge or alter events (Ed25519), insert
itself as a member (join MAC + claim chain to the pinned owner), reorder
accepted events undetected (hash chain).

The relay **can**: withhold or delay events (denial of service), refuse
members, keep a revoked member "active" in its own view until the next
rekey (after the rekey the revoked member no longer has the key), and see
traffic patterns. Clients detect a forked or rewritten history because the
chain no longer links to their cursor.

Owner policies (§4): the relay cannot forge, reorder or alter a statement,
and cannot hide or roll back one a client has already seen (the local chain
must be a prefix of what it serves; gaps break the `prev` links). It **can**
withhold the newest statements from a client that has never seen them: gaps
and rollbacks are detected, freshness is not (there is no owner-signed
"latest" proof while the owner is offline). Such a client may then accept a
member an admin admitted under owner-only until it sees the chain, and an
admin client kept unaware may still admit (the honest relay refuses it).
A stolen admin key cannot bring a member in while owner-only is on, nor
afterwards with a backdated `iat`: only the owner-signed snapshot decides.
It can still admit `paie`/`lecteur` members while the policy is off, as any
admin can; a claim it signs during an owner-only period with a *future*
`iat` (accepted only by a colluding relay) becomes valid once the owner turns
the policy off at an earlier time, which gives nothing the same key could not
do legitimately after the "off".

Out of scope: a compromised member PC (it holds the content key), and the
operator token (protect it like a root credential; it only changes settings
and reads metadata, never content).

Post-quantum: confidentiality of content keys is hybrid (X25519 + ML-KEM-768);
payloads use AES-256 (128-bit post-quantum margin). Ed25519 signatures are
not post-quantum; they protect integrity *now* and a future forgery cannot
decrypt recorded traffic.

---

# Protocol v2 — installation kinds, per-site keys, limits, key backup

v2 rooms are created by v2 clients (`POST /v1/rooms` with `"protocol": 2`).
The relay records the protocol per room (D1 `rooms.protocol`, DO state) and
accepts only v2 statements in a v2 room and only v1 statements in a v1 room;
v1 rooms keep working unchanged. v2 tokens start with `paie2.`; a v1 client
cannot join a v2 room.

## V2.1 Installation kinds

| kind | what it is | claim `sites` |
| --- | --- | --- |
| `main` | the owner installation of the main site, and its **clones** | `*` |
| `clone` | another device of an existing installation's site(s): same data, its own users | the issuer's sites or a subset (`*` for a main-site clone) |
| `branch` | a **branch site**: a standalone installation that joined as one or more branch sites | explicit site ids, never `*`, never `SITE-01` |

```
claim2 = "PAIE-CLAIM-v2\n" room "\n" kid "\n" role "\n" sites "\n" keysHash "\n" issuerKid "\n" iat "\n" kind
```

The owner claim is `kind = main`, `sites = *`. A token states its kind; the
admitting admin signs a claim of that kind. Only the owner may admit or
regrant a `branch`. Grant rules of v1 apply unchanged otherwise.

**Clone accounting.** A member counts as a clone of the site set it carries:
main-site devices (sites `*`, kinds `main` or `clone`) are clones of `*`; a
branch's clones carry exactly that branch's site list.

## V2.2 Limits (D1 per room, operator-editable)

| column | default | enforced by |
| --- | --- | --- |
| `max_clones_per_site` | 5 | relay at admit / regrant: active members carrying the same site set, owner included |
| `max_branch_sites` | 3 | relay at admit / regrant: distinct site ids across active `branch` claims |
| `max_users_per_installation` | 10 | every client: local user accounts (creation, enabling, `user.command` upsert) |

`/state` returns `limits: {maxClonesPerSite, maxBranchSites, maxUsersPerInstallation}`
and `usage: {clones: {<site set>: n}, branchSites: n}`. A refused admission
answers `409 {"error":"limit_clones" | "limit_branches", "message"}`.

## V2.3 Key domains

Every epoch `e` has one content key per **domain**: `*` (common data) and
one per site id. A member receives the keys of `*` and of every site its
claim covers (all sites for `*`).

```
ctx2     = "PAIE-WRAP-v2\n" room "\n" e "\n" domain "\n" recipientKid
wrapSig2 = Ed25519(wrapperSk, "PAIE-WRAPSIG-v2\n" room "\n" e "\n" domain "\n" recipientKid "\n" hex(H(wrapBytes)))
```

(wrap format otherwise as v1 §6, `ctx2` as HKDF info and AES-GCM aad.)

* Domain keys are generated and wrapped only by the owner or an admin with
  sites `*`. A key for site `d` exists for every site id named in any active
  claim and every existing site; the owner creates missing ones when it
  admits / regrants a member or sees a new site (an all-sites author's
  `site.save`).
* `POST /keys` (rotation) carries wraps `{epoch, domain, kid, wrap, sig}` for
  every (domain, member) pair of the new epoch.
* `POST /wraps` adds wraps for **existing** epochs (new domain, or a member
  upgraded to more sites). Allowed for owner / all-sites admin; the relay
  checks that the recipient's claim covers `domain`.
* `GET /keys` returns the caller's wraps `{epoch, domain, wrap, by, sig}`.
* Revocation rotates the epoch for all domains (one global epoch, as v1).

## V2.4 Events

```
canonicalEvent2 = "PAIE-EVENT-v2\n" room "\n" seq "\n" prev "\n" author "\n" ts "\n" epoch "\n" scope "\n" domain "\n" hex(H(ctBytes))
aad2            = "PAIE-EVENT-AAD-v2\n" room "\n" seq "\n" author "\n" epoch "\n" scope "\n" domain
```

Wire form adds `"domain"`. One event = one scope and one domain, sealed with
`K_{epoch,domain}`. The relay checks that the author's claim covers `domain`
(`*` is open to every active member). Clients check that every change's site
equals the domain (site domains) or that its kind is a common kind (`*`).

**Kind → domain**

| domain | kinds |
| --- | --- |
| site `d` | `employee.save`, `employee.delete`, `period_employee.save`, `period_employee.remove`, `leave.save`, `leave.delete`, `navette.save`, `punch.batch`, `punch.correct`, `site.save` / `site.delete` of site `d`, `period.snapshots` (only snapshots of site `d`) |
| `*` | `settings.save`, `matricule_scheme.save`, `installation.code`, `period.create`, `period.reopen`, `period.delete`, `period.close`, `user.directory`, `user.command` |

`period.close` (v2) = `{closeId, period, closedAt, sites: {<siteId>: {count, digest}}}`;
a client applies it once the staged snapshots of every site it covers match
that site's entry, and ignores sites it does not cover.

**Receiving an event of a domain I do not hold:** if my claim does not cover
the domain, advance the cursor silently (not an error, nothing stored). If it
covers it and the key is missing, refresh `/keys`; still missing → stall and
report, as v1.

## V2.5 Upgrading a member (regrant)

`POST /members/<kid>/regrant {claim}`: a new claim2 for an active member,
signed by an issuer allowed to grant it (branch: owner only). The relay
checks grant rules and limits, replaces the member's claim, and the issuer
then sends `POST /wraps` for the newly covered domains (every epoch, so the
member can read the history of the added sites). A branch may create a site
only if its id is in its claim: allowing a branch to create sites = the
owner regrants it with the new site ids (within `max_branch_sites`).

## V2.6 Owner key backup

`PUT /v1/rooms/<room>/keybackup` (owner-authenticated, ≤ 16 KiB) stores
`{v: 1, kdf: "argon2id", t, m, p, salt, nonce, ct}` in D1
(`key_backups(room_id PK, blob, updated_at)`): `ct` = AES-256-GCM of the
owner's `identity.json` under `Argon2id(passphrase, salt, t=3, m=64 MiB, p=4)`,
aad `"PAIE-KEYBACKUP-v1\n" room`. The passphrase never leaves the client
(≥ 12 characters).

`GET /v1/keybackup/<room>` (no member auth: the restoring device has no
identity yet) returns the blob; throttled per IP (5 / hour) and per room
(20 / day). `DELETE` by the owner. The recovery data a user keeps = room id +
passphrase.

## V2.7 Wire changes (v2 rooms)

| method & path | auth | v2 body / response |
| --- | --- | --- |
| `POST /v1/rooms/<room>/register` | self-signed | v1 body + `"protocol": 2`, `"kind": "main"`; `wrap` → `"wraps": [{"domain":"*","wrap","sig"}]` (owner's own wraps; site domains may be added later with `POST /wraps`) |
| `POST /v1/rooms/<room>/join` | self-signed | unchanged (the kind comes from the token) |
| `POST /v1/rooms/<room>/tokens` | owner/admin | v1 body + `"kind": "clone" \| "branch"`; `branch` only by the owner, sites explicit (no `*`, no `SITE-01`) |
| `POST /v1/rooms/<room>/members/<kid>/admit` | owner/admin | `{role,sites,kind,iat,claimSig,wraps:[{epoch,domain,wrap,sig}]}` — limits checked here |
| `POST /v1/rooms/<room>/members/<kid>/regrant` | owner (branch) / owner-admin (others) | `{role,sites,kind,iat,claimSig}` — limits checked; `409 limit_*` |
| `POST /v1/rooms/<room>/wraps` | owner / all-sites admin | `{wraps:[{epoch,domain,kid,wrap,sig}]}` for existing epochs; recipient claim must cover `domain` |
| `POST /v1/rooms/<room>/keys` | owner/admin | `{epoch:e+1, wraps:[{domain,kid,wrap,sig}]}` |
| `GET /v1/rooms/<room>/keys` | member | `[{epoch,domain,wrap,by,sig}]` |
| `GET /v1/rooms/<room>/state` | member | v1 + `protocol`, `limits`, `usage`, members carry `kind` |
| `POST /v1/rooms/<room>/events` | active member | v1 + `"domain"` |
| `PUT/DELETE /v1/rooms/<room>/keybackup` | owner | `{v,kdf,t,m,p,salt,nonce,ct}` (≤ 16 KiB) |
| `GET /v1/keybackup/<room>` | none, throttled | the stored blob, `404` if none |
| `PATCH /v1/operator/rooms/<room>` | operator | v1 + `maxClonesPerSite`, `maxBranchSites`, `maxUsersPerInstallation` |

D1 migration `0003_v2.sql`: `rooms.protocol` (default 1),
`rooms.max_clones_per_site` (5), `rooms.max_branch_sites` (3),
`rooms.max_users_per_installation` (10), `members.kind` (default `main` for
v1 rows), table `key_backups`. Settings defaults for new rooms come from the
operator settings (`default_max_clones_per_site`, `default_max_branch_sites`,
`default_max_users_per_installation`).

## V2.8 Relay implementation notes

Choices made by the relay where V2.1–V2.7 left room; clients must match them.

* **Register.** v2 rooms are created by `POST /v1/rooms/<room>/register`
  (V2.7), not `POST /v1/rooms`. `protocol` absent or `1` = v1 body, unchanged.
  v2 requires `"kind": "main"` and `wraps` (no `wrap`) with a `"*"` wrap;
  extra site-domain wraps of epoch 1 to the owner are accepted. The owner
  claim is `claim2` (`kind = main`, `sites = *`). The response adds
  `protocol: 2` and `limits`.
* **Form mismatch.** A v2 form in a v1 room, or a v1 form in a v2 room,
  answers `400 {"error":"protocol_mismatch","protocol":<room protocol>}`.
  This covers: `kind` on tokens, admit and register; `domain` on events and
  wraps; and `/regrant`, `/wraps` and `/keybackup` in a v1 room. v1 responses
  are unchanged: no `domain`, no `kind`, no `limits`. `/state` returns
  `protocol` in every room (1 or 2). `GET /v1/health` adds `protocols: [1, 2]`.
* **Envelopes.** `GET /keys` keeps the v1 envelope `{"wraps": [...]}`. In v2
  each item is `{epoch, domain, wrap, by, sig}`, ordered by epoch, then
  domain. A v2 event on the wire and in `GET /events` pages is
  `{seq, prev, author, ts, epoch, scope, domain, ct, sig, hash}`.
* **Kinds.** A v2 token requires `kind` = `clone` or `branch`. `main` is
  never granted. Join copies the token's kind onto the pending member, and
  admit must repeat the same `role`, `sites` and `kind`
  (`403 grant_mismatch`). Branch (token, admit, regrant, or regrant *of* a
  branch) is owner only (`403 owner_only_branch`), with sites never `*` and
  never containing `SITE-01` (`400`).
* **Clone limit.** The relay counts active members whose `sites` string is
  identical, of any kind and role, with the owner included, and adds the
  candidate. It refuses when the count exceeds `max_clones_per_site`. With
  the default of 5, the owner plus 4 `*` clones are accepted and the 6th
  `*` installation is refused.
* **Branch limit.** The relay takes the union of site ids across active
  `branch` claims, including the candidate's claim, and refuses when the
  union exceeds `max_branch_sites`. On regrant, the target's current claim
  is replaced, not added. A change that does not raise a count is never
  refused, even above a limit the operator lowered.
* **Admit wraps (v2).** `wraps: [{epoch, domain, wrap, sig}]` need a `"*"`
  wrap for every epoch `1..e`. Site-domain wraps are optional, but each must
  be covered by the new claim (`403 domain_not_covered`). Any admitter
  allowed by the v1 rules may send them, including a site-limited admin.
* **Rotation (v2).** `POST /keys` is restricted to the owner or an all-sites
  admin (V2.3 wins over the V2.7 "owner/admin"). The domains of the new
  epoch are the ones present in the request, plus `"*"` and every site id
  named in an active claim. Each of these domains must be wrapped to
  exactly the active members whose claim covers it, otherwise
  `409 members_changed`.
* **`POST /wraps`.** Restricted to the owner or an all-sites admin. Each
  wrap's `epoch` must be at most the current epoch (`409 epoch_conflict`),
  and the recipient must be active with a claim covering `domain`. An
  existing `(epoch, domain, kid)` wrap is replaced, so retries are
  idempotent. Nothing is broadcast; clients refresh `/keys` when a key is
  missing. Response: `{count}`.
* **Regrant.** The body is the V2.7 form `{role, sites, kind, iat, claimSig}`
  (V2.5's `{claim}` means this). Requirements:
  * the target is active (`409 not_active`) and not the owner;
  * the caller may manage the target as it is now (the revocation rule:
    otherwise `403 forbidden`);
  * the caller may grant the new claim (`403 forbidden_grant`);
  * `iat` is greater than the stored claim's (`409 stale_claim`);
  * `ownerOnlyAdmit = 1` blocks an admin's regrant (`403 owner_only_admission`);
  * the limits pass.

  The relay then replaces role, sites, kind, issuer, iat and signature, and
  broadcasts `{"t":"member","kid","status":"active"}`. A downgrade does
  not delete wraps the member already holds: only a rotation removes access.
* **Events (v2).** `domain` is `*` or a site id. The author's claim must
  cover it (`403 forbidden_domain`); this is checked again synchronously
  before the append.
* **Key backup.** Available in v2 rooms only. `PUT` and `DELETE` go to
  `/v1/rooms/<room>/keybackup` and are owner only (`403 forbidden`); a body
  over 16 KiB gets `413`. The shape is strict:
  * exactly the keys `v, kdf, t, m, p, salt, nonce, ct`;
  * `v = 1`, `kdf = "argon2id"`;
  * `t` between 1 and 100, `m` between 8 and 2^32 (unit chosen by the
    client), `p` between 1 and 255;
  * `salt` is 16–64 bytes, `nonce` exactly 12 bytes, `ct` at least 17
    bytes, all b64.

  The blob is stored in normalised JSON and `GET /v1/keybackup/<room>`
  returns exactly that object. `PUT` answers `{room, updatedAt}`, `DELETE`
  `{room, deleted}` (`404` when none). The GET throttles are 5 per hour per
  IP (`429 ip_rate_limited`), then 20 per day per room
  (`429 room_rate_limited`), both with `Retry-After`. Every attempt counts,
  including 404s.
* **Operator.** `PATCH /v1/operator/rooms/<room>` accepts:
  * `maxClonesPerSite`, from 1 to 1000;
  * `maxBranchSites`, from 0 to 1000;
  * `maxUsersPerInstallation`, from 1 to 10000.

  It answers `{room, protocol, settings, limits}` and broadcasts
  `{"t":"settings"}`. The defaults for new rooms are the operator settings
  `default_max_clones_per_site`, `default_max_branch_sites` and
  `default_max_users_per_installation` (same ranges), which are stored for
  every new room, v1 included, but enforced only in v2 rooms. Operator
  room views add `protocol` and the three limits, and members add `kind`.
* **Storage.** v1 rooms keep the `wraps (epoch, kid)` table; v2 wraps live in
  `wraps2 (epoch, domain, kid)`. Live Durable Objects gain the new columns
  (`room.protocol` and the limits, `members.kind`, `tokens.kind`,
  `events.domain`) on start-up, and existing rows default to v1.
* **Regrant and dependents.** A regrant is refused with
  `409 dependent_claims` when the target issued active claims that its new
  role and sites could no longer grant. Re-issue those members first.
* **Body size.** A rotation must fit the 512 KiB JSON body, about 290
  `(domain, member)` wraps in one all-or-nothing request. Large admissions
  send the `"*"` wraps with `admit` and add site domains through batched
  `POST /wraps` calls. The wrap `epoch` is ignored where the endpoint fixes
  it: register uses epoch 1 and rotation the new epoch.
* **Deployment.** Apply D1 migration `0003_v2.sql` before deploying the
  Worker that uses it.

## V2.9 Client implementation notes

Choices made by the client (`paie-maroc/internal/relaysync`) where V2.1–V2.8
left room.

* **Protocol pinning.** `identity.json` gains `protocol` (absent = 1),
  `kind`, `limits` (last `/state` limits, for offline use) and
  `lastKeyBackupAt`; `version` stays 1. v2 keys live in the same `keys`
  map under `"<epoch>/<domain>"` (v1 keeps `"<epoch>"`). A `/state` whose
  `protocol` (absent = 1) differs from the pinned one stops the sync
  ("relais non fiable"). New groups are v2; `paie2.` tokens carry
  `"k": kind` in the token JSON and `kind` in the sealed grant, and the
  admitter checks token, grant and pending member agree.
* **Kinds.** The owner claim must be `kind = main`; any other claim must be
  `clone` or `branch` (V2.8), a branch issued by the owner with explicit
  sites without `SITE-01`. A clone's sites follow the v1 subset rule.
* **Who wraps.** Clients accept v2 wraps (and so keys) only from the owner
  or an all-sites admin (V2.3). The relay also lets a site-limited admin
  send admit wraps (V2.8); such wraps are refused by clients, so in v2 a
  site-limited admin never admits or rotates: joiners stay pending until
  the owner or an all-sites admin is online, and after a revocation by a
  site-limited admin the owner rotates when it sees the verified
  revocation.
* **Creating a site key.** Only for the current epoch (an older epoch
  without a key for `d` has no event in `d`). The creator first reads
  `GET /keys`; only after a successful read without a key does it create
  one, wrap it with `POST /wraps` to every active verified member covering
  `d` (itself included) and store it once the relay accepted the wraps. A
  key already held for `(epoch, domain)` is never replaced. Keys are created
  when sending to a domain without key, when admitting a member of explicit
  sites, and before a regrant names a new site.
* **Admit wraps.** Every epoch × (`"*"` + each covered domain whose key the
  admitter holds), in the `admit` request.
* **Rotation.** New keys for `"*"`, every site domain held in the current
  epoch and every site of an active claim, each wrapped to exactly the
  active members covering it, in one `POST /keys`.
* **Receiving.** Link, hash, signature and author are checked first; then an
  event of a domain the local claim does not cover advances the cursor
  without storing anything or recording an error (the epoch of the last
  applied event is unchanged). A covered event whose author's claim does not
  cover the domain, or holding a change whose domain (V2.4 table) differs
  from the event's, is skipped/recorded like any content failure. The v1
  per-change site check still applies.
* **Sending.** The outbox keeps unsigned changes; the domain is derived at
  send time and a batch is the longest prefix of one (scope, domain). Bulk
  emissions are grouped by domain before queueing.
* **Regrant.** Only additions (the new sites contain the old ones); removing
  a site = revoke (rotation) and invite again. `iat` is above the stored
  claim's. Calling it again with the same sites re-sends the wraps. A member
  whose own claim gained sites replays the chain from seq 0 once it holds
  the current keys of all its sites (state persisted in `identity.json`);
  changes are idempotent upserts/deletes re-applied in chain order.
* **`period.close` v2.** A snapshot's site is the `siteId` of its employee
  JSON (empty = `SITE-01`). For every manifest site the client covers, the
  staged snapshots of that site must match `count` and `digest`; the month
  then holds exactly those for the covered sites (entries of covered sites
  not in the snapshots are removed, others untouched) and is closed, also
  when no covered site is in the manifest.
* **Users limit.** Counts enabled local accounts; creation, enabling and a
  `user.command` upsert creating or enabling an account beyond it are
  refused (the command as an audited refusal); existing accounts are never
  disabled. Default 10 without a group or before the first `/state`.
* **Key backup.** `m` is in KiB (65536); `salt` 16 bytes, `nonce` 12 bytes,
  `ct` = AES-GCM ciphertext and tag without the nonce, b64. The plaintext is
  the compact identity file without the policy chain (served again and
  re-verified) and, if it would not fit, without content keys (the owner's
  own wraps restore them). The passphrase length is counted in characters
  (≥ 12, surrounding spaces not counted). Restore accepts only `t = 3,
  m = 65536, p = 4`, refuses when an identity exists, and checks that the
  room id derives from the restored signing key and that it is the owner.

## V2.10 Backup domain, first-wins wraps, moved employees

* **`@all` domain.** A key domain held only by all-sites members (claims
  with sites `*`: the owner, main-site clones, all-sites admins). Full
  database backups of a v2 room are sealed with `K_{epoch,@all}` instead of
  the common key, created by a key master on first use (`POST /wraps`). The
  relay refuses `/backups` (list, download, upload) to members whose sites
  are not `*` in v2 rooms (`403 forbidden_backups`); `coversDomain(sites,
  "@all")` is true only for `*`. A branch site therefore can neither fetch
  nor decrypt a full backup.
* **First wrap wins.** The relay keeps the first wrap of an
  `(epoch, domain, member)`: a different wrap is refused with
  `409 wrap_exists` (the whole request, before any insert); resending the
  identical wrap is accepted. Two key masters creating the same new domain
  key concurrently can thus never give members different keys; the loser
  stores nothing (keys are stored only after the relay accepted them) and
  reads the winner's key on its next attempt.
* **Moved employee.** When an employee's site changes, the author emits
  `employee.save` on the new site's domain and `employee.delete` on the old
  site's domain. A client applies `employee.delete` only if its local copy is
  still on the change's site, so a branch of the old site drops its stale
  copy while instances that already have the employee on the new site keep it.

---

# Protocol v3 additions — signals, device verification, e2e test coordination

Additive: v1/v2 rooms and clients are unaffected. Served by the Rust relay
(relay/rust) and, until the switch, by the TypeScript relay.

## V3.1 Signals (ephemeral member-to-member messages)

Signals are short-lived messages between active members of a room, outside
the event chain (never stored in it, never part of backups).

```
signal = {"id": b64(16 random), "from": kid (set by the relay), "to": kid | "*",
          "kind": text, "ts": ms, "epoch": e, "domain": "*",
          "ct": b64(nonce || AES-256-GCM(K_{e,*}, nonce, payloadJSON, aad)), "sig": b64}
aad    = "PAIE-SIGNAL-v1\n" room "\n" id "\n" from "\n" to "\n" kind "\n" ts
sigMsg = "PAIE-SIGNAL-SIG-v1\n" room "\n" id "\n" from "\n" to "\n" kind "\n" ts "\n" hex(H(ctBytes))
```

* `POST /v1/rooms/<room>/signals` (active member): body = signal without
  `from`; ≤ 16 KiB ct; `|ts − now| ≤ 120 s`; `to` must be `*` or an active
  member; kinds match `^(test|verify|keys)\.[a-z_.]{1,40}$`. The relay
  verifies `sig` with the author's key, stores it with a TTL of 10 minutes
  (max 500 per room, oldest dropped) and pushes `{"t":"signal","signal":{…}}`
  over the WebSocket to `to` (or every member but the sender).
* `GET /v1/rooms/<room>/signals?after=<ms>` returns the caller's pending
  signals (addressed to it or to `*`, not sent by it) newer than `after`.
* Rate: charged like every request; additionally 120 signals per member per
  minute (`429 signal_rate_limited`).
* Clients drop signals whose `sig` or AEAD fails, whose author is not an
  active verified member, or whose `id` they already handled.

## V3.2 Device verification and key alerts (encryption coordination)

* **Safety number** of two members A, B:
  `hex(H("PAIE-SAFETY-v1\n" room "\n" min(keysHashA,keysHashB) "\n" max(…)))`
  shown as 12 groups of 5 digits (decimal of successive 5-byte chunks mod
  100000). Users compare it in person or by phone; marking a member
  verified is local (identity.json `verified: {kid: keysHash}`).
* **Key alerts**: a client records each member's `keysHash` the first time
  it verifies its claim; a later different keysHash for the same kid is
  impossible by construction (kid = H(sigPub)), but a member *label* that
  reappears under a new kid while the old one is revoked or pending is shown
  as « Nouvel appareil pour <label> : vérifiez le numéro de sécurité ».
  Verified members whose key changed lose their verified mark.
* **Scheduled rotation**: an owner setting `rotateEveryDays` (0 = off,
  default 0, 30–365) rotates the epoch (V2.3 rotation) when the newest
  epoch is older than that; announced with a `keys.rotated` signal.

## V3.3 E2E test coordination

* A device takes part only if a local administrator turns on **« Mode test
  e2e »** (Paramètres › Synchronisation), which expires after 60 minutes
  and is never synced. While on, the app answers `test.*` signals from the
  coordinator kids listed in that setting (default: the owner), and only
  them.
* `test.step` payload `{runId, step, tool, args}`: the device runs the MCP
  tool `tool` (same registry, scopes `read` + `write` only — never manage,
  SQL, or excluded tools) as its local administrator, and replies to the
  sender with `test.result {runId, step, ok, result | error, ms}` (result
  truncated to 8 KiB). `test.ping` → `test.pong {version, kind, sites,
  testMode: true}`.
* Every executed step is written to the device's MCP audit (`tool` =
  `e2e:<tool>`, key name = coordinator label).
* The coordinator side is an MCP tool on the Mac: `e2e_devices` (lists group
  members answering `test.ping`), `e2e_step {targetKid, tool, args,
  timeoutMs}` (sends `test.step`, waits for the matching `test.result`).

## V3.5 Client notes

Choices made by the client (`paie-maroc/internal/relaysync`, app package)
where V3.1–V3.3 (and the announced V3.6/V3.7) left room.

* **Signals.** Sealed with the key of the sender's newest epoch (`cfg.key`,
  i.e. `K_{e,*}` in v2 rooms and `K_e` in v1 rooms); `domain` is always `"*"`.
  `id` is 16 random bytes in unpadded base64url, like every other b64 field.
  Received signals are checked in this order: kind pattern, `domain = "*"`,
  `from` ≠ self, `to` = self or `*`, `ts` within [now − 12 min, now + 2 min],
  id not already handled, author verified in the roster, active and not
  revoked locally, signature, then AEAD. An unknown epoch (checked after the
  signature) triggers one refresh of `/keys`. Ids are remembered (≤ 4096, at least 14 min) and only
  after a successful check, so a forged copy cannot block the real signal.
  Catch-up: `GET /signals?after=` at each (re)connection with the newest
  handled `ts` (at least now − 12 min); the client accepts a bare array or
  `{"signals": [...]}`. A missing `/signals` route never stops the sync.
  Handlers run outside the engine lock, on their own goroutine.
* **Safety number.** The 12 groups are cut from the 64-character hex text of
  the hash (its ASCII bytes): group *i* = big-endian integer of bytes
  `5i … 5i+4`, mod 100000, zero-padded to 5 digits. `min`/`max` compare the
  two `keysHash` hex strings as text. Vector: hex text
  `"0000000000" "1111111111" "aaaaaaaaaa" "ffffffffff" "0123456789"
  "abcdef0123" "4567"` → `94640 94640 04945 04945 99585 99585 51110 51110
  03700 55225 08645 94675`.
* **identity.json (V3.2).** `verified {kid: keysHash}`, `knownKeys {kid:
  keysHash}` (first verified claim), `verifyLost {kid: label}` (marks dropped
  because the keys changed, shown until re-verified), `rotateEveryDays`,
  `keyEpoch`, `keyEpochAt` (ms). All optional; older files load unchanged.
* **Key alert.** « Nouvel appareil » is raised for an active, verified,
  not-yet-marked member (not this instance) when another listed member with
  the same label (case-insensitive, trimmed), joined no later, is revoked
  (relay or local record) or pending. Marking the new member verified clears it.
* **Scheduled rotation.** The relay does not date epochs: the client dates
  the newest epoch when it first holds it (`keyEpochAt`; a file without a
  date gets "now", so enabling the schedule never rotates at once). Owner
  only, v1 and v2 rooms, using the existing rotation. After any successful
  rotation from the sync loop the owner sends `keys.rotated {epoch}` to `*`,
  sealed with the new epoch's key; a send failure never undoes the rotation.
  Receivers re-read `/keys` on their next refresh.
* **E2E test mode.** Kept in memory only (never in `identity.json`, which the
  owner key backup uploads): a restart turns it off. Coordinators default to
  the owner; they must be verified members other than this instance. Steps
  run one at a time, as the administrator who turned the mode on, with a
  synthetic key `{read, write}`; the tool must be classified exactly `read`
  or `write` and must not use file dialogs (`sql_*`, `mcp_whoami`, `e2e_*`
  are not registry tools and are refused). Refusals (off, expired,
  non-coordinator) are silent: no execution, no audit row, no reply. A step
  that is refused for a bad tool is audited and answered `ok: false`.
  `test.ping` / `test.step` carry `runId` (and `step`); `test.pong` echoes
  `runId`. A result above 8 KiB is sent as a JSON string of the first 8 KiB
  of its JSON text with `"truncated": true`. Secrets are scrubbed as for MCP.
  `e2e_step` uses `step = 1` and a fresh `runId` per call; `timeoutMs`
  defaults to 30000, clamped to 1000–120000. `e2e_devices` waits 3 s.
* **Transport (V3.7).** HTTP/3 over QUIC first (TLS ≥ 1.3, certificates
  verified); on any QUIC transport error the request is retried over
  HTTP/1.1–2 TCP and TCP is used for 10 minutes before QUIC is tried again.
  On HTTP/3 the live push is `GET /poll?after=<seq>&signalsAfter=<ms>&wait=25`
  (signed; response `{events, head, more, signals, epoch}`), on TCP the
  WebSocket. A poll error ends the session; the next one may use the other
  path. An `epoch` above the known one is treated as a `rekey` push. Polls
  are at least 1 s apart and the signal cursor advances past every signal
  served (also those the client drops). A `404`/`405` on `/poll` switches to
  the WebSocket for 10 minutes. Member/settings changes have no poll push:
  the 30 s refresh covers them.
* **Silent relay (V3.6).** The client sends only signed requests. An empty
  `404` is reported as « relais injoignable ou requête refusée ». The key
  backup read is signed with a fresh throwaway Ed25519 key: the usual
  `X-Paie-Kid` (= kid of that key), `X-Paie-Ts`, `X-Paie-Nonce`, `X-Paie-Sig`
  over the canonical request, plus `X-Paie-Pub` = b64 of the public key
  (assumption until V3.6 is written; the relay must agree). The client uses
  neither `/v1/health` nor any other unsigned endpoint.
  Open point: a revoked or pending member now sees the same empty `404`
  as an unreachable relay, so it cannot tell « révoqué » / « en attente »
  apart and keeps retrying with backoff (up to 1 min).

## V3.4 Rust relay notes

* `relay/rust` (workers-rs 0.8.7, wasm, `worker-build --release`, opt-level `z` + LTO) is the relay
  deployed by `wrangler.jsonc`; the TypeScript relay stays buildable with `wrangler.ts.jsonc`
  (`npm run test:ts`, `npm run deploy:ts`). Same Worker name, bindings, `RoomDO` class and migration
  tag (`v1`); no Durable Object migration was added.
* Room storage is the TypeScript schema, table for table and column for column. A room created by
  the TypeScript relay is upgraded in the object's constructor exactly as before (missing v2
  columns added with the same defaults); v3 only adds the tables `signals` and `presence`.
* D1 migration `0004_app_releases.sql` must be applied before the Rust Worker is deployed (V3.8).
  Without it the relay still serves rooms (no release known, proof not required).
* Every handler is synchronous between its storage reads and writes (Ed25519 verification is
  synchronous in Rust), so check-then-write sections cannot interleave; multi-row writes run in
  `storage.transactionSync`.
* Same routes, JSON shapes, error codes and French messages as the TypeScript relay, with the V3.6
  difference that unverified requests get the silent 404 and that `POST /tokens` is IP-throttled in
  the Durable Object after the member signature (it was throttled at the edge before).
* In-memory per object (as in the TypeScript relay, reset when the object is evicted or
  hibernates): the request token buckets and the `last_seen_at` mirror throttle. Persisting the
  buckets would cost one storage write per request; eviction only makes the limit more lenient.

### V3.4.1 Signals: relay rules (complements V3.1)

* `POST /signals` body `{id, to, kind, ts, epoch, domain: "*", ct, sig}`; `epoch` between 1 and the
  room epoch; `ct` ≥ 28 bytes. Errors: `400 bad_request` (shape), `400 bad_timestamp`, `413
  too_large`, `409 not_active` (recipient not an active member), `400 bad_signature`, `409
  signal_exists` (same id), `429 signal_rate_limited` (+ `retryAfter`). Answer `201 {signal}` with
  the stored signal `{id, from, to, kind, ts, epoch, domain, ct, sig}`.
* The rate (120 per member per sliding minute) is counted from the stored signals, so it survives
  hibernation. Expired signals are deleted on each post; the 500-per-room cap drops the oldest.
* `GET /signals?after=<ms>` → `{signals: [...]}` ordered by `ts`, charged like a read.

## V3.6 Silent relay

Anything that is not a well-formed, verified protocol request gets one answer: **HTTP 404, empty
body, no headers**. This covers unknown paths and methods, `OPTIONS`, malformed or missing
`x-paie-*` headers, a bad signature, an unknown member or room, a register/join body without a
usable `member.sigPub`, an operator request without the operator token, any unverifiable body
larger than the route's read cap, and every failure of `GET /v1/keybackup/<room>`.

* Detailed JSON errors start once a signature verifies: a member's request signature, the
  self-signature of register/join (verified at the edge before the register/join limits are
  counted, then again in the room), or the operator Bearer token. The order is: signature, then
  clock skew (`401 clock_skew`), then nonce (`401 replay`).
* `GET /v1/health` is gone; members use `GET /v1/rooms/<room>/health` (signed, any non-revoked
  member) → `{ok: true, protocol: 1, protocols: [1, 2], features: ["signals", "poll", "app-proof"]}`.
* `GET /operator` and `/v1/operator/*` need `Authorization: Bearer <OPERATOR_TOKEN>` (the token is
  never accepted in the URL). The page is therefore served only to a client that sends the header.
* `GET /v1/keybackup/<room>` (no identity yet) is signed by a throwaway Ed25519 key: headers
  `x-paie-pub: b64(pub)`, `x-paie-kid: hex(H(pub))[0:32]`, `x-paie-ts`, `x-paie-nonce`, `x-paie-sig`
  over the §5 canonical request (empty body). Each nonce is accepted once; the per-IP (5/hour) and
  per-room (20/day) throttles count verified attempts only; a throttled, missing or failed read is
  the silent 404.
* WebSocket upgrades are only accepted on a signed `GET /v1/rooms/<room>/ws`.
* Client impact: a 404 with an empty body replaces `401 unknown_member`, `404 room_not_found`,
  `400 bad_room`, `401 bad_signature`, `401 unauthenticated` and the public health check.

## V3.7 Long-poll

For clients on HTTP/3 (QUIC), where Cloudflare offers no WebSocket:

`GET /v1/rooms/<room>/poll?after=<seq>&signalsAfter=<ms>&wait=<0..25>` (signed, active member;
defaults `after=0`, `signalsAfter=0`, `wait=25`). The relay answers at once when events with
`seq > after` or signals for the caller with `ts > signalsAfter` are pending; otherwise it parks
the request in the room object (no polling: a waiter resolved by an append, by a signal for the
caller, or by the `wait` timer) and then answers
`{events, head, more, signals, epoch, presence}` (empty arrays on timeout). `events` is the first
page of `GET /events?after=` and is charged like it. Optional `presence=<state>&view=<text>`
carries the presence heartbeat (V3.9). A revoked member gets `403 revoked` when its poll returns.
Note: a parked poll keeps the room object awake (billed duration), unlike a hibernated WebSocket.

## V3.8 App release proof

Each app release embeds an Ed25519 release key (generated per version at build time; the private
key is a CI secret injected into the release build, never stored in the repository or the relay).
The relay knows the public keys in D1:

```
app_releases(kid TEXT PRIMARY KEY, version TEXT, pub TEXT, active INTEGER, added_at INTEGER)
kid = hex(SHA-256(pub))[0:32]          pub = b64url(32 bytes)
```

Operator API: `GET /v1/operator/releases`, `POST /v1/operator/releases {version, pub}` (→ 201, 409
`release_exists`), `PATCH /v1/operator/releases/<kid> {active: bool}`; setting
`app_proof_required` (0/1, default 0) in `PATCH /v1/operator/settings`.

Every request may carry:

```
x-radex-app:       releaseKid
x-radex-app-proof: b64(Ed25519_release("PAIE-APP-v1\n" releaseKid "\n" METHOD "\n" host "\n"
                                        pathAndQuery "\n" ts "\n" nonce "\n" hex(H(body))))
```

`host` is the URL authority the client used (e.g. `paie-relay.radex.ma`), `pathAndQuery` the
request path plus `?query` when the query is not empty, `ts` and `nonce` the same values as
`x-paie-ts` / `x-paie-nonce` of the signed request, `body` the bytes on the wire. The edge checks
the proof before the member signature: active release, valid signature, `|now − ts| ≤ 120 s`.
With `app_proof_required = 0` a request without both headers passes; a present proof is always
verified. Any failure is the silent 404. The nonce is consumed once with the member signature
(the room's nonce table). Release and switch changes reach other edge isolates within 30 s.

This stops casual and third-party clients; it is not a hard guarantee: the release key ships
inside the app binary and can be extracted by a determined attacker. It is defence in depth on top
of the silent relay and the member signatures, which remain the identity factor.

## V3.9 Wire format: binary frames, gzip, batching, presence

* **gzip requests**: a body may be sent with `content-encoding: gzip`. Signatures (request, app
  proof) cover the bytes on the wire; the relay inflates only after verification, within the
  route's limit (`400 bad_encoding` otherwise).
* **gzip answers**: verified JSON and frame answers carry `content-encoding: gzip` when the request
  accepts it; the runtime compresses natively on the wire. The silent 404 is never compressed.
* **Frames** (`application/x-paie-frames`):

```
frame  = "PAIE" u8(1) u8(type) varint(count) record{count} [trailer]
varint = unsigned LEB128 (≤ 2^53 − 1)    bytes = varint(len) raw    str = bytes (UTF-8)
scope  = u8: 0 settings, 1 payroll, 2 attendance        domain "" = none (v1 rooms)
type 1 events (answer of GET /events with "Accept: application/x-paie-frames"):
  record  = varint seq, raw32 prev, raw16 author, varint ts, varint epoch, u8 scope, str domain,
            bytes ct, raw64 sig, raw32 hash
  trailer = varint headSeq, raw32 headHash, u8 more
type 2 batch (body of POST /v1/rooms/<room>/batch):
  record  = u8 1, varint seq, raw32 prev, varint ts, varint epoch, u8 scope, str domain, bytes ct, raw64 sig
          | u8 2, u8 presenceState, str view
```

* **Batching**: `POST /batch` appends its events in order (each a complete signed chain event,
  validated exactly as `POST /events`), applies the presence record, and answers
  `{appended, head, presence}`. The first refused event stops the batch: its usual error is
  returned with `appended` (events stored before it) and `head`. Analytics are mirrored once per
  batch. One request per sync round instead of one per change.
* **Presence** (`state`: 0 offline, 1 online, 2 idle, 3 away; `view` ≤ 64 bytes): carried by a
  batch record or by `presence=&view=` on `/poll`, never by a request of its own. Coalesced: the
  stored row changes only when the state or view changes or every 15 s, and only a change is pushed
  (`{"t":"presence", kid, state, view, at}` on the WebSocket). `presence` lists members seen in the
  last 90 s with a state other than offline.

## V3.10 Origin time, closed months for joiners, one session per user (client-only)

No relay change: the payloads are encrypted, the relay checks scopes only.

* **Origin time.** Every change carries `"at"`: the UTC time (Unix ms) it was queued at its
  origin, kept when the change is queued while sync is off on that poste (the outbox is filled
  as usual and sent when sync is turned back on). A local edit is stamped past every clock this
  poste has already seen for that record or field (a poste whose clock is behind still wins with
  a later edit). Ties: main site first (rank 0 main, 1 clone, 2 branch), then the smaller kid.
* **Field-level merge.** `settings.save`, `site.save`, `site_identity.save` (fields of
  `identity`), `employee.save`, `period_employee.save` (fields of `employee`), `letterhead.save`
  and `leave.save` still carry the whole record in `data`, plus `"fields": {field: at}`: the
  top-level fields the user changed in the form (form value versus the record as the form loaded
  it, written over the current record; callers that send no loaded base: the fields whose value
  differs from the last value the sender knew, a hash per field being kept with its clock), each
  with its origin time; `"fields": {}` (present, empty) is a save that
  changed nothing. The receiver keeps a clock per field (`relay_entity_clock`, key
  `<record>#<field>`) and overlays on its own record only the fields newer than its clock of that
  field and than the record's delete; a record it does not hold is taken whole unless deleted here
  later. A change without `fields` (older clients) counts as every field at its `at`. A letterhead
  or site identity cut into `blob.chunk` slices is stamped whole: every slice carries the whole's
  `at` and `fields`. `employee.delete`/`leave.delete` keep a record clock: an older field edit
  arriving later is dropped, an edit made after the delete brings the record back (as a newer
  whole save always did), a delete older than an edit already applied is dropped; the delete of
  a moved employee's old-site copy leaves no clock where the employee lives on. `navette.save`
  is clocked per cell (month, employee, day), `doc_templates.save` per set. A change without
  `at` uses its event's `ts`; older clients ignore `at` and `fields`, apply the whole record in
  chain order and may differ from newer postes on concurrent edits of different fields. Other
  kinds keep chain order (talents and reminders keep their own rule).
* **Unknown kinds.** A client ignores a change kind it does not know, without error. (Clients
  before this version record « hors de la portée » for it and go on.)
* **`period.archive`** `{closeId, period, gz}` (payroll scope, the site's domain):
  `gz = b64(gzip({employeeId: snapshotJSON}))` of one site's frozen pays, each change under the
  per-event budget (about 96 KiB of base64); staged like `period.snapshots`. Every snapshot must be
  of the change's site and covered by the author. **`period.archive_close`**
  `{closeId, period, closedAt, sites: {site: {count, digest}}}` (common domain, all-sites author):
  closes the month for the sites the receiver holds exactly like a v2 `period.close`, except that
  a month already closed there is left as it is (the staged copy is dropped) and a pay whose
  employee is unknown there is skipped. Sent by the group seed (closed months existing when the
  group is created), by a migrating joiner for its own new closed months (all-sites postes only),
  and once per month by the first invitation an all-sites administrator issues in a group whose
  chain lacks them. A joiner replays the chain and so receives them; a received closed month is
  closed and read-only.
* **`cnss_situation.save`** `{period, cnss, code}` (payroll scope, domain of the site of the
  employee holding that CNSS number, the main site when none): the e-BDS situation chosen for a
  préétabli employee left out of the payroll (`code` "" clears it). Last writer wins per period
  and CNSS number (`relay_entity_clock` key `cnsssit:<period>:<cnss>`); in the group seed. Older
  clients ignore it.
* **Outbox while sync is off.** A poste without a real role (pending, revoked) queues nothing.
  A field-merged save queued while off is merged into the queued save of the same record (its
  place kept, union of `fields`, newest data): one row per record whatever the number of saves.
* **`session.claim`** `{account, username, at, session}` (payroll scope, common domain): a
  sign-in of the group account `account` at `at`. A group account is one the group owner created
  on a poste through the account directory (`user.command` upsert creating it): it carries
  `"<owner kid>/<username>"` there and is published in `user.directory` as `groupAccount`; the
  owner's own account of that username is the same group account once a directory lists it.
  Purely local accounts (each poste's own `admin`…) never claim and are never ended; two
  different group accounts never affect each other; a claim without `account` changes nothing.
  Queued at sign-in (never waits for the relay; at most one per account per 10 s from one poste),
  `at` stamped past the newest claim of that account seen here. Every other poste deletes that
  account's remembered sessions issued at or before `at` and, when its open window session is
  that account's and older than the claim (equal: rank then kid), ends it (the login screen shows
  « Session ouverte sur un autre poste »). The author's own claim coming back is ignored. A poste
  offline at the time is kicked when it catches up; a sign-in made offline is sent on
  reconnection and the newest sign-in wins. Postes whose role cannot write payroll (`lecteur`)
  do not publish claims.
