# ArcadeDB 26.12.1: the native image, FACETS and the one-way upgrade

Date: 2026-12-10. ArcadeDB 26.12.1 was released on 2026-12-08. The operator asked to look at
every new feature and at the native image ("guarda tutte le nuove funzionalità e l'immagine
nativa"). This file records a probe on throwaway containers. It is not an acceptance run: Aura's
code was not run against 26.12.1.

**The images, both pulled on 2026-12-10 (multi-arch index digests):**
- **JVM:** `arcadedata/arcadedb:26.12.1@sha256:6d1f66511614d59c8d696963eefb6be176bc65d23986df2c66d99871c02f4892`,
  build `c55540759ba455cde88f8232567779a6142e9984`.
- **Native:** `arcadedata/arcadedb:26.12.1-native@sha256:3e66b3fa4cfd5657d43bd80a0536bbf5344541a3362ae3d9beb513d3e0b035b1`,
  build `137eb41366479e84b2d7233b9114d0989ff39125`.
- The two report different builds of 26.12.1, as 26.11.1's did. This file did not check which
  commits separate them.

**Verdict:**
- **The native image no longer needs an Aura-built image.** It runs as `1000:1000` and now ships a
  static BusyBox (#11546) with `/bin/sh` and `/bin/wget`. Compose's `wget` healthcheck runs in it
  unchanged.
  - Decision 2 of [the native spec](../specs/2026-10-17-arcadedb-26-11-native-design.md) existed
    for three gaps: the UID, the users-file SEVERE, and the missing shell. The first two were
    fixed in 26.11.1 ([2026-11-12](2026-11-12-arcadedb-26-11-1-native-release.md)), and this file
    closes the third.
- **A volume moves between 26.12.1 native and 26.12.1 JVM in both directions.**
- **The upgrade is one-way, and going back stops the whole server.** 26.11.1 exits at boot on a
  volume 26.12.1 has opened.
- **`FACETS` gives the same counts as `GROUP BY`** on a synthetic library shaped like
  `IndexedDocument`.
- **The `where` option of `vector.neighbors`** returns only the requested space.

## Setup

- **Host.** The development host, with Docker 29.10.1 driven from WSL. Nothing else from Aura's
  stack ran.
- **Settings.** Compose's four, as on the `arcadedb` service: root password,
  `defaultDatabases=aura_memory[]`, `restoreImportAllowLocalUrls=true`, and the Bolt plugin.
  - The JVM read them from `JAVA_OPTS`, with `ARCADEDB_OPTS_MEMORY=-Xms256M -Xmx768M`.
  - The native took them as trailing `-D` arguments to its entrypoint.
  - Both ran with `--memory 3g`, and with `docker/arcadedb/backup.json` mounted.
- **Data.** Synthetic and generated with seed 42: 200 vertices with `df_type`, `df_tags`,
  `embed_space`, `text` and a 4-float embedding. The upgrade test used `Entity` vertices and
  `FACT` edges with Aura's index DDL (`memory.go`, `memory_vector.go`), at 4 dimensions.
- **Scripts.** They lived in the session scratchpad, not in the repo. The statements that matter
  are quoted below.

## Image, start and idle memory

| | JVM 26.12.1 | native 26.12.1 |
|---|---|---|
| Image on disk (`docker image inspect`) | 726 MB | 1360 MB |
| User | `arcadedb` | `1000:1000` |
| Start to `/api/v1/ready` 204 (one cold start) | 2.2 s | 0.8 s |
| Compose's healthcheck run inside (`docker exec … wget -q -O /dev/null http://localhost:2480/api/v1/ready`) | healthy | healthy |
| Control, `wget` on a closed port | fails | fails |
| Bolt port 7687 accepts a TCP connection | yes | yes |
| SEVERE lines after the whole probe | 0 | 0 |
| `docker stats` about 25 s after the probe | 406 MiB | 80 MiB |

- **The native file tree** is 42 entries: the binary, `config/`, `/etc/ssl`, and `bin/busybox`
  with `sh`, `wget`, `cat`, `grep`, `ls`, `ps`, `tail`, `df`, `du`. It has no `find`, `awk` or
  `wc`.
- **Plugins.** Both runtimes start `AutoBackupSchedulerPlugin`, `Neo4j-Bolt` and `MCPPlugin`.
  - ArcadeDB's own MCP server is disabled by its default `config/mcp-config.json`
    (`"enabled": false`).
  - A root `tools/list` on `/api/v1/mcp` answers `MCP server is disabled`.

## Aura's statements on both runtimes

Same results on both images:

| Statement | Result |
|---|---|
| `CREATE INDEX … FULL_TEXT METADATA {analyzer:'org.apache.lucene.analysis.en.EnglishAnalyzer'}` | created |
| `CREATE INDEX … LSM_VECTOR METADATA { "dimensions": 4, "similarity": "COSINE", "quantization": "NONE" }` | created |
| `SEARCH_INDEX('Doc[text]', 'work')` | 181 rows: `works` and `working` stemmed to `work` |
| `vector.neighbors(…, 40, { where: { embed_space: 'b' } })`, grouped by `embed_space` | 40 rows, all `b` |
| `DELETE FROM Doc WHERE` | refused ("Cannot execute command"); `count(*)` still 200 |

## FACETS against today's counting

**The statements:**
- `CREATE INDEX ON Doc (df_type) COLUMNAR`, and `CREATE INDEX ON Doc (df_tags BY ITEM) COLUMNAR`.
- `SELECT @rid FROM Doc WHERE embed_space = 'a' FACETS df_type TERMS TOP 10, df_tags TERMS TOP 20 LIMIT 3`.

| Facet | `FACETS` (`source: index`, `exact: true`) | `GROUP BY` over the same rows |
|---|---|---|
| `df_type` | manual 41, invoice 36, contract 32, letter 32, missing 9 | manual 41, invoice 36, contract 32, letter 32, null 9 |
| `df_tags` | 2026 53, tax 50, acme 47, hr 37, urgent 37, missing 35 | the same with `UNWIND`, and null 35 |

**What adopting it in `internal/docfields/library.go` would meet:**
- **The response shape.** The facets come back in a top-level `facets` key, beside `result`.
  `Client.execute` (`internal/arcadedb/client.go:350`) decodes only `result`, so it would drop
  them.
- **Unassigned values.** `missing` counts null. `libraryCounts` also counts an empty string as
  unassigned. What Aura stores for an unassigned field was not checked.
- **Not measured:** the time against today's read of every row, `CREATE INDEX IF NOT EXISTS …
  COLUMNAR`, and a non-root tenant user.

## The upgrade path on one volume

1. **26.11.1 JVM** (Aura's pin, `@sha256:22a04989…`) writes two `Entity` vertices and 5 `FACT`
   edges.
   - Result: 5 facts, 5 stemmed full-text hits, the vector neighbours, and 4 indexes.
2. **26.12.1 native** opens the volume.
   - The same 5 facts, 5 hits, the same neighbours at the same distances, and the same 4 indexes.
   - A sixth edge is written. 0 SEVERE.
3. **26.12.1 JVM** opens the volume the native last wrote.
   - 6 facts, the native's edge first among the neighbours, the same 4 indexes.
   - A seventh edge is written. 0 SEVERE.
   - Files under `databases/` not owned by 1000: 0. Owned by 1000, the control: 20.
4. **26.11.1 JVM** on the same volume. The server exits at boot with exit 1, before
   `/api/v1/ready`, with:

   `DatabaseMetadataException: Dictionary '…/databases/aura_memory/dictionary.0.65536.v2.dict' was
   written with format version 2, which this version of ArcadeDB cannot read (latest known is 1)`

   - The upgraded database was the one in `defaultDatabases`, as `aura_memory` is in compose.
   - The release notes name this #12234. They also say `arcadedb.serializer.fixedWidthFloatArrays=false`,
     set before 26.12.1 first opens a database, keeps the old format. That was not tested, and the
     key did not appear in `GET /api/v1/server` settings.

## Release-note items that change Aura's answers, not yet measured

- **Full-text phrases now honour word order and adjacency** (#12165, #12435). `memory_search`
  tells the model to quote phrases that must appear verbatim, so recall on quoted queries can
  change. The gate is the gold sets and Agent Memory MRS.
- **openCypher answers** (#12354, #11557, #14314): a query must end with `RETURN`, an update or a
  `CALL`; `RETURN *` orders columns by name; `INT` is 64-bit. This reaches CocoIndex's writes over
  Bolt, which this file did not exercise beyond a TCP connect.

## What this does not prove

- **Aura on 26.12.1.** Not run: the `arcadedb_integration` tier on either runtime, `aura serve`,
  `cmd/arcadedb-mcp`, and the web E2E.
- **Bolt.** Only a TCP connection. No CocoIndex catch-up wrote through it.
- **Backups.** No archive from `AutoBackupSchedulerPlugin`, and no file-URL restore.
- **Real data.** No volume from the lab VM: real identity databases with 68 to 86 indexes and 768-d
  vectors were not opened.
- **Latency.** Not measured on 26.12.1. The 26.11.1 figures (native about 45% slower on dense
  search, about 25% faster on full-text) are not carried forward.
- **Memory under load.** Only an idle figure after a small probe, one sample each.
- **Not exercised:** arm64, a non-root tenant user, concurrent load, the 3 GB limit, and how
  `deploy/aura-image-update.sh` behaves when ArcadeDB exits at boot.
