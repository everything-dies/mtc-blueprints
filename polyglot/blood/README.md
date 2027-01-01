# Polyglot Bridge: Blood (`0.0.30`) ↔ Go (`mtc`) ↔ PostgreSQL 17 (`FORCE RLS`)

## Shared Thesis: Compiler-Enforced Capability Walls

[Blood](https://github.com/anomalyco/blood) and **Mechanization Takes Command (`mtc`)** converge on the exact same engineering rule at two complementary layers:

- **Blood** enforces capabilities in the language type system via `needs { ... }` / `fails { ... }` and package-level `caps: []` — a pure function literally cannot touch the filesystem, clock, or network unless declared.
- **`mtc`** enforces capabilities at the backend architecture boundary via its compile-time transaction wall (`Prepare(services)` vs. `Process(env)` where `env.Tx` carries zero network clients) + PostgreSQL 17 `FORCE ROW LEVEL SECURITY` + TLA+-verified outbox.

Because Blood explicitly warns that its pre-alpha TLS and database stack is unaudited for production, pairing them plays strictly to each side's strengths: **Go + `mtc` + PostgreSQL 17 owns the production security, auth, and transactional perimeter**, while **Blood runs pure, zero-GC, capability-checked compute and typed sidecar workflows**.

---

## Two Verified Modes (Both Live in CI)

### 1. Zero-Drift Generated Native Blood HTTP Client (`./client`)
- [`cmd/gen-blood`](../../cmd/gen-blood) compiles `mtc`'s deterministic Compiler IR (`../../openapi.json`) into [`client/src/generated.blood`](./client/src/generated.blood) (CI-gated via `go run ./cmd/gen-blood -check`).
- Every generated endpoint carries exact Blood typed effects: `needs { http.Client } fails { http.ClientError }` — zero filesystem, env, or process authority.
- Uses `tls.Disabled` for cleartext localhost/sidecar hops (zero unaudited TLS), proves zero-socket unit testing via `http.Client.Stub` (`client/src/client_tests.blood`), and runs live against Go `mtc` + PostgreSQL 17 `FORCE RLS` (`acme` vs. `globex` tenant isolation + optimistic-concurrency reservation confirmation).

### 2. Freestanding `5.2 KB` Blood `wasm32` Compute Kernel Inside Go via `wazero` (`./kernel`)
- [`kernel/package.blood`](./kernel/package.blood) declares `caps: []` — **zero capabilities, zero `unsafe`, zero host imports**.
- [`kernel/src/kernel_tests.blood`](./kernel/src/kernel_tests.blood) verifies **zero heap allocations** using Blood's `@budget(max_heap_allocs: 0)`.
- Compiles via `blood build mtc_blood_kernel.root --emit cdylib --target wasm32-unknown-unknown` into a **~5.2 KB** freestanding `.wasm` binary containing:
  - `b_score_dispatch` (Blueprint 06: deterministic fixed-point spatial distance, ETA, and surge multiplier in bps)
  - `b_score_prefix_rank` (Blueprint 08: zero-allocation case-insensitive exact / prefix / fuzzy subsequence autocomplete ranker)
- Loaded in-process inside Go via [`internal/circle3/blood_kernel.go`](../../internal/circle3/blood_kernel.go) on [`wazero`](https://wazero.io/) (**pure Go, zero CGo, hard 4 MiB memory cap, fail-closed assertion that `len(ImportedFunctions()) == 0`**).

### Honest Trade-Off: When to Use WASM vs. Native Sidecar
- **Blood → WASM (`wazero`, 0 CGo):** Measured at **`64.8 ns/op` on Apple M5 (15.4M calls/s, ~50 ns sandbox overhead)** and **`155.3 ns/op` on Linux Xeon (6.4M calls/s)** in [`BENCHMARKS.md`](../../BENCHMARKS.md) — genuinely fast enough for hot-path sandboxed pure compute & tenant-extensible scoring/pricing rules with triple isolation (`needs {}` + WASM linear memory + `mtc` tx wall).
- **Native Blood sidecar (`generated.blood` / HTTP / gRPC):** Ideal for **stateful in-memory engines or multi-core SIMD/network daemons** (e.g., `fst` tries, `H3` spatial indexes, `tokio`/Blood socket edges) that need OS threads, mmap, or sockets.

---

## Running Locally

Install Blood (`0.0.30`) and `wasm-ld` (`lld` / `clang`):

```bash
curl -fsSL https://blood-lang.org/install.sh | sh
export PATH="$HOME/.blood/bin:$PATH"

# Verify zero-drift generated Blood client (works even without Blood installed):
go run ./cmd/gen-blood -check

# Run Blood's own check, zero-alloc tests, stub tests, and linter:
(cd polyglot/blood/kernel && blood check && blood test && blood lint)
(cd polyglot/blood/client && blood check && blood test && blood lint)

# Run the full Go + wazero + PostgreSQL 17 FORCE RLS live integration suite:
STORETEST_DATABASE_URL="postgres://postgres@127.0.0.1:5432/postgres?sslmode=disable" \
go test -race -v -run "TestBlood|TestPolyglot11" ./internal/circle3 ./blueprints/...
```
