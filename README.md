# mtc-blueprints — 9 Classic System Designs, Running for Real

System design interviews often devolve into whiteboard theater. Boxes labeled "Kafka" and "Cassandra" mask the actual engineering mechanics of failure boundaries, consistency semantics, and crash resilience. 

This repository replaces whiteboard diagrams with runnable, verifiable code. It demonstrates how to build 9 classic system designs using **mtc**, PostgreSQL 17, and proven open-source community giants.

We do **not** build a "God Framework". We draw razor-sharp compiler-enforced boundaries:
- **Circle 1**: `mtc` core + PostgreSQL 17 `FORCE RLS` + TLA+-verified transactional outbox and state machine flows.
- **Circle 2**: Opt-in `mtc` satellite modules (`mtc-coalesce`, `mtc-realtime`, `mtc-guard`, `mtc-blob`, `mtc-grpc`).
- **Circle 3**: Narrow integration with community giants (PostGIS 3.5, MinIO/S3, Meilisearch, FFmpeg HLS, OpenAI-compatible open-weight inference).

One consistent design from 1 to 1,000 to 1,000,000. These blueprints prove how far a monolithic PostgreSQL database can take you when correctly leveraged before complex distributed systems are strictly required. They do not replace Meta's TAO, WhatsApp's Erlang/BEAM edge, Netflix's multi-region Cassandra, or vLLM's GPU KV-cache scheduler.

## The Blueprints

| Blueprint | Circle 1 & 2 Primitives | Circle 3 Alliance | Live Verification | Honest Scale Limit |
|-----------|-------------------------|-------------------|-------------------|--------------------|
| [01. Instagram Likes](./blueprints/01-instagram-likes) | `mtc-coalesce` (Shards:16 bucket striping), `UNNEST` batching | - | `go test -race -run TestLikes` | ~10k TPS per primary DB |
| [02. WhatsApp Read Receipts](./blueprints/02-whatsapp-read-receipts) | `mtc-coalesce` (MaxInt64 cursor), `mtc-realtime` (pgbus) | - | `go test -race -run TestReceipts` | ~5-10k msg/s before NATS/Redis swap |
| [03. Netflix Continue Watching](./blueprints/03-netflix-continue-watching) | `mtc-coalesce` (Latest playback checkpoint, stale-write guard) | - | `go test -race -run TestPlayback` | High concurrent checkpoint throughput |
| [04. Airbnb Reservations](./blueprints/04-airbnb-reservations) | btree_gist `EXCLUDE USING gist` atomic overlap, `mtc-guard` AIMD | - | `go test -race -run TestReservations` | Bounded by PG lock contention / pool size |
| [05. ChatGPT Stop Generating](./blueprints/05-chatgpt-stop-generating) | Outside-tx Prepare, `mtc-realtime` (CancelBus) tenant isolation | OpenAI-compatible inference | `go test -race -run TestInference` | Inference compute limits, not DB limits |
| [06. Uber Live Location](./blueprints/06-uber-live-location) | Split-plane `mtc-coalesce` Latest + `mtc-realtime`, durable checkpoints | PostGIS 3.5 (`ST_DWithin`) | `go test -race -run TestLocation` | PostGIS spatial index update rates |
| [07. Dropbox File Sync](./blueprints/07-dropbox-file-sync) | `mtc-blob` presigned URLs (0 bytes via Go), flow SHA-256 chunk manifest | MinIO/S3 | `go test -race -run TestFileSync` | PG metadata throughput; S3 bandwidth |
| [08. Google Autocomplete](./blueprints/08-google-autocomplete) | TLA+-verified outbox syncing, PG 17 pg_trgm GIN index | Meilisearch | `go test -race -run TestAutocomplete` | Meilisearch indexing latency bounds |
| [09. YouTube ABR](./blueprints/09-youtube-abr) | `mtc-blob`, outbox-dispatched durable state machine flow | FFmpeg (HLS master.m3u8), RustFS S3 | `go test -race -run TestTranscode` | FFmpeg transcoding worker capacity |
| [Bonus 10: Polyglot Rust (`tonic`) gRPC Bridge](./polyglot/rust-grpc) | `mtc-grpc@v0.1.1` zero-drift `service.proto` over HTTP/2 | Rust `tonic` client (0 CGo) | `go test -race -run TestPolyglot10` | Clean out-of-process RPC seam for Rust/C++/Python sidecars |
| [Bonus 11: Polyglot Blood (`0.0.30`) HTTP + `wasm32` Bridge](./polyglot/blood) | Zero-drift `generated.blood` (`needs { http.Client }`) + `wazero` (0 CGo, 0 host imports) | Native Blood HTTP client + `5.2 KB` Blood `wasm32` kernel (`caps: []`, 0 heap allocs) | `go test -race -run "TestBlood\|TestPolyglot11"` | Triple capability isolation (`needs {}` + WASM + `mtc` tx wall); ~1–5 µs WASM boundary vs. native sidecar |
| [Bonus 12: Bounded Multi-Agent Swarm Backend](./blueprints/12-bounded-agent-swarm) | `mtc-rag` Adaptive RRF, `mtc-realtime` pgbus, PG 17 `FORCE RLS` transaction bounds | Local Agent Worker Fanout | `go test -race -run Test12` | Predictable transactional bounded memory / coordination |

## Quickstart

Spin up the local infrastructure:
```bash
docker compose up -d
```

Run all 9 live verification tests against PostgreSQL 17 + PostGIS 3.5 + MinIO + Meilisearch + FFmpeg:
```bash
STORETEST_DATABASE_URL="postgres://postgres@127.0.0.1:5432/postgres?sslmode=disable" \
MINIO_ENDPOINT="http://127.0.0.1:9000" \
MINIO_ACCESS_KEY="minioadmin" \
MINIO_SECRET_KEY="minioadmin" \
MEILI_URL="http://127.0.0.1:7700" \
MEILI_MASTER_KEY="mtc_blueprints_master_key" \
go test -race -v ./blueprints/...
```

## References

- [Reproducible Throughput & Tail-Latency Benchmarks (Live PG 17 + gRPC + Blood WASM)](./BENCHMARKS.md)
- [Whiteboard Theater vs. Engineering Reality](https://mtc.everything-dies.org/articles/whiteboard-theater/)
- [The mtc Ecosystem](https://mtc.everything-dies.org/#ecosystem)
- [Anatomy X-Ray](https://everything-dies.github.io/mtc-blueprints/)
