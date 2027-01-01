# Reproducible Throughput & Tail-Latency Benchmarks

Every number below is produced by [`blueprints/bench_test.go`](./blueprints/bench_test.go) using Go's standard `testing.B` harness with `b.ReportMetric` — **zero synthetic charts, zero hand-picked warmups**.

- **Linux CI Reference Run:** [GitHub Actions Run `53184190905`](https://github.com/everything-dies/mtc-blueprints/actions/runs/53184190905) (`ubuntu-latest`, 4-vCPU `Intel Xeon Platinum 8573C`, Go 1.27.5, live `postgis/postgis:17-3.5` container, Blood `0.0.30`).
- **Local Reference Run:** `darwin/arm64`, Apple M5 (10 cores), Go 1.27.5, Blood `0.0.30`.

---

## 1. Hot-Key Write Contention on Live PostgreSQL 17 (`FORCE RLS`, 32 Concurrent Clients)

32 concurrent goroutines hammering the **exact same viral post** (`viral-bench`) under PostgreSQL 17 `FORCE ROW LEVEL SECURITY`:

- **`NaiveRowLock_C32`:** Direct per-request PG 17 transaction (`BEGIN` → `set_config('app.tenant', ...)` → `INSERT ... ON CONFLICT DO UPDATE` → `COMMIT`) — *without even paying HTTP overhead*.
- **`CoalesceSharded16_C32`:** Full HTTP/1.1 + Bearer JWT auth + JSON decode (`mtc` `work: "ask"`) → `mtc-coalesce@v0.2.0` (`Shards: 16`) → batched `UNNEST` flush under PG 17 `FORCE RLS`.

| Implementation (`Intel Xeon Platinum 8573C`, Live PG 17) | Throughput | p50 Latency | p99 Latency | PG 17 Txns | DB Tx Reduction |
|---|---:|---:|---:|---:|---:|
| **`NaiveRowLock_C32`** (direct PG 17, no HTTP) | 2,047 req/s | 13,144 µs (13.1 ms) | 42,758 µs (42.8 ms) | 1,198 | 1.0× |
| **`CoalesceSharded16_C32`** (full HTTP + JWT + `mtc-coalesce`) | **47,917 req/s** (**23.4×**) | **508.6 µs (0.51 ms)** (**25.8× lower**) | **3,641 µs (3.64 ms)** (**11.7× lower**) | **6** (for 25,836 reqs) | **4,306× fewer txns** |

> **Honest Trade-Off:** `mtc-coalesce` intentionally accepts a bounded volatile window (here 100 ms flush interval) in exchange for eliminating single-row database lock serialization. Use it for likes, impressions, read cursors, and playback checkpoints — **never for financial ledgers or inventory locks**.

---

## 2. Wire Protocol Truth Test (50-Term `SuggestTerms` Payload)

Direct comparison over real loopback TCP sockets testing the viral claim that *"gRPC is automatically 10× faster than JSON over REST"* against `mtc-grpc@v0.1.1` (zero-reflection `dynamicpb` transcoding gateway):

| Protocol (`SuggestTerms`, 50 items) | Linux Xeon (`req/s`) | Linux p50 / p99 | Apple M5 (`req/s`) | Wire Response Size | Allocs/op |
|---|---:|---:|---:|---:|---:|
| **REST JSON (HTTP/1.1)** | **13,958 req/s** | 67.5 µs / 257.5 µs | 26,255 req/s | 3,462 B | 81 |
| **Connect Binary Protobuf (HTTP/1.1)** | 3,365 req/s | 269.5 µs / 1,061 µs | 8,840 req/s | **2,553 B (-26.3%)** | 1,058 |
| **Standard gRPC Binary (HTTP/2 h2c)** | 2,871 req/s | 314.9 µs / 998.4 µs | 7,750 req/s | **2,558 B (-26.1%)** | 1,100 |

> **Honest Takeaway:** For Go-to-Go or browser calls, direct `mtc` REST JSON is already ~67 µs median. `mtc-grpc@v0.1.1` exists to give **polyglot clients** (Rust `tonic`, C++, Python, Java) zero-drift binary Protobuf contracts and **26% smaller wire payloads** without generating or maintaining server stubs — at a measured **~200–250 µs transcoding overhead on Linux (~75–90 µs on M5)**, which is noise compared to a 2–5 ms database query.

---

## 3. Polyglot Compute Crossover: Pure Go vs. `5,355`-Byte Blood `wasm32` via `wazero` (0 CGo)

Comparing identical pure-integer dispatch scoring (`ScoreDispatch`) and case-insensitive fuzzy prefix ranking (`ScorePrefixRank`) in pure Go vs. our freestanding **`5,355`-byte Blood `0.0.30` `wasm32-unknown-unknown` module** (`caps: []`, zero `unsafe`, zero host imports, `@budget(max_heap_allocs: 0)`, 4 MiB linear-memory cap) executed in-process inside Go via pure-Go `wazero`:

| Kernel | Linux Xeon (`ns/op`) | Apple M5 (`ns/op`) | Effective Rate (M5 / Xeon) | Allocs/op | Isolation |
|---|---:|---:|---:|---:|---|
| **Pure Go `ScoreDispatch`** | 54.56 ns | 14.89 ns | 67.2M / 18.3M ops/s | 0 | Shared Go heap |
| **Blood `wasm32` (`wazero`) `ScoreDispatch`** | **155.7 ns** | **64.81 ns** | **15.4M / 6.4M ops/s** | 2 (96 B) | **`caps: []` + 0 host imports + 4 MiB WASM sandbox** |
| **Pure Go `ScorePrefixRank`** | 32.03 ns | 11.50 ns | 87.0M / 31.2M ops/s | 0 | Shared Go heap |
| **Blood `wasm32` (`wazero`) `ScorePrefixRank`** | **155.3 ns** | **64.89 ns** | **15.4M / 6.4M ops/s** | 3 (88 B) | **`caps: []` + 0 host imports + 4 MiB WASM sandbox** |

> **Honest Takeaway:** `wazero`'s native compiler executes a freestanding Blood `wasm32` module with only **~50 ns (arm64) to ~100 ns (x86_64)** boundary overhead — **6.4M to 15.4M sandboxed calls/sec with zero CGo** — making Blood→WASM genuinely practical for hot-path tenant-extensible scoring, pricing, and validation kernels.

---

## 4. `mtc@v0.18.0` Core `work: "ask"` HTTP Dispatch (Auth + Tenant Bind + JSON Decode)

| Environment | Latency (`ns/op`) | Throughput / Core | Bytes/op | Allocs/op |
|---|---:|---:|---:|---:|
| **Linux x86_64 (`Xeon Platinum 8573C`)** | 9,290 ns (9.29 µs) | ~107,600 req/s | 10,260 B | 83 |
| **macOS arm64 (`Apple M5`)** | 4,318 ns (4.32 µs) | ~231,600 req/s | 10,251 B | 83 |

---

## Reproduce Locally

```bash
# Benchmarks 02–04 (no Docker required; Benchmark 03 builds Blood wasm32 if blood + wasm-ld are installed):
go test -run=^$ -bench="Benchmark0[234]" -benchmem -benchtime=1s ./blueprints/...

# Full suite including Benchmark 01 (live PG 17 hot-key contention):
docker compose up -d postgres
STORETEST_DATABASE_URL="postgres://postgres@127.0.0.1:5432/postgres?sslmode=disable" \
go test -run=^$ -bench="Benchmark0[1234]" -benchmem -benchtime=1s ./blueprints/...
```
