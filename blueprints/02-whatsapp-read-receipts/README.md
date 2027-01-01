# 02. WhatsApp Read Receipts

## Whiteboard Myth vs. Real Primitive

**The Myth**: "Just use WebSockets and broadcast everything to everyone."  
**The Reality**: Stateful WebSocket servers memory leak, connection drops lose messages silently, and cross-pod fanout requires massive external coordination.

The real primitive is a **monotonic cursor** paired with a **durable replay log**. Clients catch up from their last known state, and real-time pushes are merely an optimization.

## Architecture Breakdown

- **Circle 1**: PostgreSQL 17 as the durable source of truth.
- **Circle 2**: 
  - `mtc-coalesce` using a `MaxInt64` monotonic `GREATEST` cursor to avoid regressing read receipt timestamps on out-of-order delivery.
  - `mtc-realtime` (v0.2.0) leveraging PostgreSQL's `pgbus` (`LISTEN`/`NOTIFY`) for cross-replica fanout and Last-Event-ID replay.
- **Circle 3**: None required initially.

## 1 -> 1,000 -> 1,000,000 Evolution

1. **1-1,000**: Direct DB polls. 
2. **1,000-10,000**: `mtc-realtime` via `pgbus` pushes events to connected pods. Clients provide a Last-Event-ID to resume without data loss.
3. **1,000,000+**: Swap `pgbus` for NATS or Redis Pub/Sub when exceeding 10k messages/second.

## Honest Limits & Trade-offs

- **7.5 KB NOTIFY Limit**: PostgreSQL restricts `NOTIFY` payload sizes. `mtc-realtime` handles this by sending IDs to trigger targeted DB fetches, not massive payloads.
- **Connection Overhead**: This does not replace Erlang/BEAM for millions of concurrent persistent connections at the extreme edge.

## How to Run the Live Test

Verify cursor progression and cross-pod notification:
```bash
go test -race -v -run TestReceipts .
```
