# 01. Instagram Likes

## Whiteboard Myth vs. Real Primitive

**The Myth**: "Just put a Redis cache in front of it and write-through."  
**The Reality**: Cache invalidation races, thundering herds on cache misses, and untracked silent data loss on Redis evictions.

The real primitive is **coalescing**. Instead of fighting concurrent updates for the exact same target ID, we buffer them in-memory for a fraction of a second, then flush a mathematically correct delta down to the database.

## Architecture Breakdown

- **Circle 1**: PostgreSQL 17 handles the heavy lifting with `UNNEST` array batching under strict `FORCE RLS` policies. No bypassing tenant or visibility constraints.
- **Circle 2**: `mtc-coalesce` (v0.2.0) configured with `Shards: 16` to stripe hot-key lock contention across buckets.
- **Circle 3**: None required for this scale.

## 1 -> 1,000 -> 1,000,000 Evolution

1. **1-1,000**: Direct `UPDATE` on the rows. Works fine, but quickly hits PostgreSQL row-level lock contention.
2. **1,000-10,000**: `mtc-coalesce` buffers updates for 250ms, squashing hundreds of likes for the same post into a single `+N` batch statement using `UNNEST`.
3. **1,000,000+**: When exceeding the write capacity of a single primary PostgreSQL node, the boundary is explicit: swap the `mtc-coalesce` sink to an `mtc-kafka` producer to distribute aggregation.

## Honest Limits & Trade-offs

- **250ms Crash-Loss Window**: If a pod crashes, up to 250ms of buffered likes are lost. This is acceptable for likes, but not for financial transactions.
- **Database Limits**: Handles roughly ~10k TPS per primary DB. Does not replace Meta's TAO.

## How to Run the Live Test

Verify the batching and crash semantics locally:
```bash
go test -race -v -run TestLikes .
```
