# Peer-to-peer / local-first sync, and what it means for Furnace

Compiled 2026-10-04.

> **What was built from this (2026-12-26):** a small HTTP server on the host behind Tailscale
> Serve, plus an inbox for new ideas while the host is away. SSH, option (c)(i) below, was built
> first and replaced. Claims and checkpoints stay on the host. See
> [Furnace on several machines](../tools/furnace/README.md#several-machines). Paths, line numbers and
> sizes of `furnace.py` below describe the version of October 2026; the store is now
> `tools/furnace/tracker/store.py`. Project activity and star counts are from the same day.

## 1. Summary

- Local-first/P2P sync is a well-studied problem with 30 years of prior art: Bayou (1995) pioneered weak-consistency replication with app-defined conflict resolution; CRDTs (Shapiro et al., 2011) gave a formal recipe for data structures that merge automatically; the "local-first software" essay (Kleppmann, Wiggins, van Hardenberg, McGranaghan — Ink & Switch, 2019) turned that into a design philosophy for user-owned apps that sync across devices.
- Every actively-maintained implementation checked (Automerge, Yjs, CouchDB/PouchDB, cr-sqlite, Syncthing, Git, Hypercore, ElectricSQL, Evolu) is alive as of October 2026. None is archived. Litestream is **not** peer-to-peer — it is one-way streaming replication to a passive replica, included here only for contrast.
- The theoretical ceiling is well established and directly relevant to Furnace: the **CALM theorem** (Hellerstein & Alvaro) and **invariant confluence** (Bailis et al.) both say, from different angles, that coordination-free (CRDT-style) execution is only safe for *monotonic* operations and invariants that are "invariant confluent." A global mutual-exclusion constraint — exactly what Furnace's `active_repo` unique index enforces — is the textbook example of something that is **not** invariant confluent, so no CRDT or merge algorithm removes the need for a single authority over claims.
- In `tools/furnace/furnace.py`, `add`/`edit`/`event()` (adding ideas, editing text, appending history) are coordination-free and would merge fine under a CRDT or op-log model. `claim()` and the `active_repo` unique index (`furnace.py:47-48, 112-134`) are the one place that needs a single writer — they implement exactly the kind of global invariant the sources above say cannot be made coordination-free.
- Recommendation: do not adopt a general CRDT/merge engine for Furnace. The cleanest fit is an **op-log replicated for read/idea data, with claims and checkpoints staying authoritative only on the host**, reachable from the laptop/phone over the existing Tailscale network — i.e. option (c) below, not (a) or (b). Full reasoning in §4.

## 2. Furnace as it stands today

`furnace.py` (~330 lines, stdlib only) keeps all state in one SQLite file with three tables — `items`, `runs`, `history` — behind `BEGIN IMMEDIATE` transactions. The critical constraint is a partial unique index:

```sql
CREATE UNIQUE INDEX IF NOT EXISTS active_repo ON items(repo)
    WHERE status IN ('running', 'waiting_quota');
```

`claim()` (furnace.py:112-134) runs inside `BEGIN IMMEDIATE`, re-reads the item, and only then flips it to `running` — SQLite's write lock is the mutual-exclusion mechanism. `checkpoint()` (furnace.py:137-159) similarly re-validates `run_id` ownership before changing status. Agents execute only on the host today, and `item.repo` is stored as an absolute path resolved on that machine (`add()`, furnace.py:72-87), so even reading an item on the laptop doesn't currently mean anything executable happens there — the repo path wouldn't resolve.

## 3. Foundations

- **Bayou** (Terry et al., *Managing Update Conflicts in Bayou, a Weakly Connected Replicated Storage System*, SOSP 1995) — the original "any replica writes, conflicts resolved later" design for mobile/disconnected use, using dependency checks and client-supplied per-write merge procedures rather than locking. [paper](https://www.cs.princeton.edu/courses/archive/fall15/cos518/papers/bayou.pdf)
- **CRDTs** (Shapiro, Preguiça, Baquero, Zawirski, *Conflict-free Replicated Data Types*, SSS 2011) — formalizes Strong Eventual Consistency: replicas that receive the same set of updates (in any order) converge to the same state, for both state-based (CvRDT) and operation-based (CmRDT) designs. [paper](https://www.cs.tufts.edu/~nr/cs257/archive/marc-shapiro/CRDTs_SSS-2011.pdf)
- **Local-first software** (Kleppmann, Wiggins, van Hardenberg, McGranaghan, Onward! 2019, Ink & Switch) — names the goal (work offline, sync across your own devices, keep data ownership) and proposes CRDTs as the mechanism that can give both multi-device editing and offline availability without a server-arbitrated source of truth. [essay](https://www.inkandswitch.com/local-first/) · [Wikipedia summary](https://en.wikipedia.org/wiki/Local-first_software)
- **CouchDB/Lotus Notes lineage** — CouchDB's replication protocol (inherited from Lotus Notes' document-replication model) is the production precedent that predates "CRDT" as a term: multi-master, HTTP-based, each document carries a revision history, replication is bidirectional and resumable via a replication log. [CouchDB Replication Protocol](https://docs.couchdb.org/en/3.5.1/replication/protocol.html)
- **Logical/vector/hybrid-logical clocks** are the usual causality-tracking layer underneath all of the above (used to order operations without a shared physical clock); not independently verified here beyond their role as a supporting primitive in the CRDT and Bayou papers above.

## 4. Implementations, and whether coordination-free sync covers your case

| Project | How it actually syncs | Oct 2026 status |
|---|---|---|
| [Automerge](https://github.com/automerge/automerge) | CRDT document (JSON-like); `automerge-repo` ships a WebSocket sync protocol that exchanges compact sync messages per peer | Active — pushed 2026-10-03, 6.6k★ |
| [Yjs](https://github.com/yjs/yjs) | CRDT for shared types; transport-agnostic — `y-websocket` (client/server) and `y-webrtc` (true P2P via signaling + WebRTC) providers can run simultaneously | Active — pushed 2026-10-03, 22.9k★ |
| [CouchDB](https://docs.couchdb.org/en/3.5.1/replication/protocol.html) / [PouchDB](https://pouchdb.com/guides/replication.html) | HTTP-based multi-master replication protocol; each doc keeps a revision tree, replicator walks a `_changes` feed and checkpoints progress in a replication log doc | Active, long-standing Apache project |
| [cr-sqlite (vlcn.io)](https://vlcn.io/docs/cr-sqlite/intro) | Loadable SQLite/libSQL extension; marks tables as CRRs (convergent replicated records), tracks per-column versions, lets independently-written SQLite DBs be merged — "git for your data" | Active — pushed 2026-08-10, 3.8k★, 56 open issues |
| [Syncthing](https://docs.syncthing.net/specs/bep-v1) | Block Exchange Protocol (BEP v1): devices exchange a file/block index over a direct TLS 1.3 connection (relay/discovery-assisted), transfer only changed blocks (128 KiB–16 MiB) | Active — pushed 2026-10-04, 89k★ |
| Git (as a sync model) | Content-addressed DAG of commits; any two clones can push/pull/merge via `git fetch`/`merge` with no central authority required, though a shared remote is the common pattern | N/A — stable, universally deployed |
| [Hypercore](https://docs.pears.com/how-tos/replicate-and-persist-with-hypercore) / [Hyperswarm](https://github.com/holepunchto/hyperswarm) (Holepunch) | Single-writer append-only signed log; readers replicate over a P2P swarm found via a Kademlia DHT, using a discovery key derived from the writer's public key | Active — hypercore pushed 2026-09-28 (2.9k★), hyperswarm 2026-09-22 |
| [ElectricSQL](https://electric-sql.com) | Not peer-to-peer: a sync engine that streams partial Postgres replicas ("Shapes") to clients over logical replication; server remains authoritative | Active, GA since March 2025, still releasing (v1.4.x, March 2026) |
| [Evolu](https://github.com/evoluhq/evolu) | CRDT over SQLite, end-to-end encrypted sync/backup, mnemonic-based identity, no login server holding plaintext | Active — pushed 2026-10-04, 1.9k★ |
| [Litestream](https://litestream.io/how-it-works/) | **Not P2P.** Streams SQLite WAL pages to one passive replica/object store for disaster recovery, one-way | Active — pushed 2026-10-02, 14.4k★, included only to make clear what it is *not* |
| **Taskwarrior / taskchampion** (closest analogue — also a task tracker) | Taskwarrior 3.x stores tasks in a local SQLite-backed store; `taskchampion-sync-server` is an HTTP server that each client pushes/pulls an encrypted operation log against. Encryption is client-side; the server never sees plaintext and only brokers the op-log, it does not resolve conflicts itself. [Taskwarrior sync docs](https://taskwarrior.org/docs/sync/) · [sync server repo](https://github.com/GothenburgBitFactory/taskchampion-sync-server) | Active — pushed 2026-09-22, 195★ |

Taskwarrior is the most informative comparison for Furnace: it does not try to make "which task is active" itself conflict-free. Its model is multi-writer for the *task list* (title, tags, due dates) via an op-log merged with last-writer-wins-per-field semantics, while anything resembling "this task is running right now" is left to the user's own discipline — Taskwarrior has no server-side equivalent of Furnace's single-active-claim invariant. That absence is itself evidence: nobody in this space ships a CRDT for mutual exclusion because it is not the kind of thing CRDTs do (see §5).

## 5. The hard part: claims are not mergeable

Two independent results say the same thing in different vocabularies:

- **CALM theorem** (Hellerstein & Alvaro, *Keeping CALM: When Distributed Consistency is Easy*, [arXiv:1901.01930](https://arxiv.org/abs/1901.01930)): a program has a consistent, **coordination-free** distributed implementation *if and only if* it can be expressed in **monotonic logic** — i.e., its output only grows/accumulates with more input, never retracts a decision already made.
- **Invariant confluence** (Bailis, Fekete, Franklin, Ghodsi, Hellerstein, Stoica, *Coordination Avoidance in Database Systems*, [arXiv:1402.2237](https://arxiv.org/abs/1402.2237)): an application invariant can be preserved without coordination *only if* merging any two valid, independently-evolved states never violates it ("I-confluence"). Uniqueness and mutual-exclusion constraints are the canonical examples that fail I-confluence — two replicas can each locally look valid and still collide on merge.

Furnace's own invariant — "at most one `items` row has `status IN ('running','waiting_quota')` per `repo`" — is a non-monotonic, non-I-confluent constraint by construction: granting a claim on one device and granting a different claim on another device are each locally valid, but their merge is not. This is exactly the shape of problem these two results say *requires* coordination; no CRDT design, however clever, removes that requirement — it can only move where the coordination happens (one paper directly addressed this gap by encoding locks as programmable replicated types rather than eliminating the lock: [*Distributed Locking as a Data Type*](https://arxiv.org/abs/2405.15578), 2024).

Mapped onto `furnace.py`:

| Operation | Shape | Needs a single authority? |
|---|---|---|
| `add()` — new idea (furnace.py:72-87) | Append a new row, new UUID key | No — concurrent adds from different devices never collide |
| `edit()` on an idle item (furnace.py:90-109) | Field update, blocked while `running`/`waiting_quota` | Mostly no (per-field last-writer-wins would be fine) — note the code *already* refuses edits on active work, i.e. it already treats "active" specially |
| `event()` / `history` append (furnace.py:54-56) | Append-only log row per item | No — history is monotonic by construction (an append-only sequence), the textbook CALM-friendly case |
| `claim()` + the `active_repo` unique index (furnace.py:47-48, 112-134) | Flip status to `running`, exclusive per repo | **Yes** — mutual exclusion, non-monotonic, not invariant-confluent |
| `checkpoint()` run-ownership check (furnace.py:137-159) | Validate `run_id` still owns the item before writing | **Yes** — it's enforcing the same single-owner invariant claim created |

So the dividing line in Furnace is precisely "idea backlog" (coordination-free, could be multi-writer) versus "claim lifecycle" (needs one authority) — which also lines up with the existing constraint that agents execute only on the host.

## 6. Options for Furnace

**(a) Op-log replication, single-writer for claims, multi-writer for ideas.**
Ship an append-only operation log (à la taskchampion) that any device can write "add idea" / "edit idea" ops into, replicated to all devices; but route `claim`/`checkpoint`/`arm` ops exclusively through the host, which remains the only node allowed to accept them (reject or defer anything else). Cost: this is a real second protocol — a log format, a replicate/merge step, last-writer-wins or similar for edits, and a rejection path for claim ops attempted elsewhere. For a 330-line single-user tool, that is a lot of new code and a new class of bug (merge logic) for a backlog that's mostly edited from wherever you are anyway.

**(b) cr-sqlite on the `items` table.**
Mark `items` as a CRR and replicate the SQLite file via cr-sqlite's merge, get automatic convergence on idea fields "for free." But the `active_repo` partial unique index is not something cr-sqlite's CRDT merge can arbitrate — per §5, that's exactly the non-mergeable case — so you would still need a side-channel rule ("the host's claim always wins, reject conflicting claims"), while taking on a C extension dependency, a schema migration, and a second mental model (CRDT semantics) on top of a currently plain, stdlib SQLite file. It buys convergence for the part of Furnace that didn't need convergence help in the first place (ideas rarely edited concurrently by the same single user), while doing nothing for the part that does need help.

**(c) Keep it centralized; make the host reachable over Tailscale.**
Leave `furnace.sqlite3` and all five actions exactly where they are — the host, the only machine that can execute repo paths anyway — and give the laptop/phone a thin remote path: either (i) run `furnace.py` over SSH/Tailscale from the other devices, or (ii) put a small read/write HTTP shim in front of the same SQLite file, reachable at the host's Tailscale MagicDNS name. No merge logic, no new invariant-confluence problem to solve, no new storage engine. Cost: it's not "local-first" in the Kleppmann sense — no offline writes on the laptop/phone, and the host being down means no reads either (though it already being always-on is stated as a constraint).

**Recommendation: (c).** Furnace's own design already made the call that matters here — agents run only on the host, and task state references absolute paths meaningful only there. Given that, there is no idea or claim that can usefully be created or acted on from the laptop/phone without the host anyway; the sync problem Furnace actually has is "let me look at and queue work from my phone," not "let me keep working on the plane." That's a remote-access problem, not a CRDT problem, and Tailscale already solves it. (a) is worth revisiting only if you genuinely want to add ideas while the host is offline — and even then, per §5, the claim half of the system would still need to stay centralized.

## 7. Caveats / unverifiable claims

- The `cr-sqlite` repo showed a WebSearch-reported "last push 2024-10-25" from a (likely cached) search snippet; the live GitHub API contradicts this with `pushed_at: 2026-08-10`. I trusted the live API check, not the search snippet — flagging the discrepancy since one source is clearly stale.
- I could not find a passage in Kleppmann's own "local-first software" essay or talks that states the CRDT/mutual-exclusion limitation in those exact terms; the claim in §5 is sourced instead to CALM and invariant-confluence, which is a stronger and more precise citation anyway, but readers expecting a direct Kleppmann quote on this point won't find one here.
- Vector clocks / hybrid logical clocks are mentioned only as background (per the Bayou and CRDT papers' own mechanisms) — I did not independently verify a primary HLC paper (Kulkarni et al.) since it wasn't load-bearing for the Furnace-specific argument.
