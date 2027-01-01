# 03. Netflix Continue Watching

## Whiteboard Myth vs. Real Primitive

**The Myth**: "Just write the timestamp to the database every second."  
**The Reality**: Unbounded write amplification kills the database. Video clients send timestamps constantly, creating massive write load for data that is mostly transient until the session ends.

The real primitive is **stale-write guarded monotonic checkpointing**. Only the latest valid timestamp matters, and writes can be aggressively coalesced.

## Architecture Breakdown

- **Circle 1**: PostgreSQL 17 storing the finalized watch history and resume pointers.
- **Circle 2**: `mtc-coalesce` configured for `Latest` monotonic playback checkpointing. It includes a stale-write guard to reject out-of-order or delayed packets that would artificially regress the watch time.
- **Circle 3**: None required.

## 1 -> 1,000 -> 1,000,000 Evolution

1. **1-1,000**: Synchronous DB updates per client heartbeat.
2. **1,000-10,000**: `mtc-coalesce` buffers heartbeats in memory, flushing only the absolute latest timestamp to PostgreSQL every few seconds. Graceful `Close` drain ensures terminal states are persisted on pod shutdown.
3. **1,000,000+**: Dedicated multi-region ingestion pipelines (e.g., Kafka -> Cassandra) to handle geographically distributed telemetry.

## Honest Limits & Trade-offs

- **In-Memory Buffering**: Pod restarts lose un-flushed heartbeats (a few seconds of watch time).
- **Not Multi-Region Cassandra**: This setup relies on a single logical database primary. It does not replace Netflix's custom active-active global architecture.

## How to Run the Live Test

Verify monotonic updates and graceful drain:
```bash
go test -race -v -run TestPlayback .
```
