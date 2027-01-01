# Polyglot Bridge: Rust (`tonic`) ↔ Go (`mtc-grpc`) ↔ PostgreSQL 17 (`FORCE RLS`)

## Why gRPC Over Zero-Drift `service.proto` (Instead of CGo)

When a workload genuinely benefits from another language's runtime — a Rust `io_uring` WebSocket edge proxy, a Rust pricing/matching engine, a C++ media pipeline, or a Python/CUDA inference service — bridging **in-process with CGo** breaks fast cross-compilation, bloats static containers, pins OS threads against Go's scheduler, and imports C memory-safety risks.

Instead, `mtc` bridges polyglot services **out-of-process over binary HTTP/2 gRPC** with **zero hand-written `.proto` files**:

1. `mtc-grpc` compiles `mtc`'s deterministic Compiler IR (`openapi.json` + `anatomy.json`) into zero-drift [`../../service.proto`](../../service.proto) (CI-gated via `diff`).
2. Rust (`tonic-build` in [`build.rs`](./build.rs) — 6 lines) generates a strongly typed async HTTP/2 gRPC client straight from `../../service.proto`.
3. Every RPC carries standard `Authorization: Bearer <token>` gRPC metadata into `mtc-grpc`, which executes inside `mtc`'s full auth, optimistic concurrency, and PostgreSQL 17 `FORCE ROW LEVEL SECURITY` pipeline.

The exact same `service.proto` works unchanged for **C++** (`grpc_cpp_plugin`), **Python** (`grpcio-tools`), **Java/Kotlin**, and **TypeScript** (Connect-ES).

## Running Locally

Requires `cargo`, `protoc`, and a running PostgreSQL 17 instance:

```bash
STORETEST_DATABASE_URL="postgres://postgres@127.0.0.1:5432/postgres?sslmode=disable" \
go test -race -v -run TestPolyglot10 ./blueprints/...
```
