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
