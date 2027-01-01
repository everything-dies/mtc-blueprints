# 06. Uber Live Location

## Whiteboard Myth vs. Real Primitive

**The Myth**: "Write every GPS ping directly to the database so riders see exactly where the driver is."  
**The Reality**: Constant spatial index updates destroy write performance. Ephemeral "display" location data does not need the same durability guarantees as financial dispatch events.

The real primitive is the **split-plane architecture**. Separate ephemeral visualization state from durable transactional state.

## Architecture Breakdown

- **Circle 1**: PostgreSQL 17 acting as the durable ledger for critical state changes (ride accepted, driver arrived).
- **Circle 2**: 
  - `mtc-coalesce` holding ephemeral GPS pings as the `Latest` coordinate in memory.
  - `mtc-realtime` streaming those live coordinates to connected clients directly.
- **Circle 3**: PostGIS 3.5 managing geography types and executing `ST_DWithin` radius searches for ride dispatch, rigorously enforced under `FORCE RLS`.

## 1 -> 1,000 -> 1,000,000 Evolution

1. **1-1,000**: Direct DB `UPDATE` on location columns for every ping. 
2. **1,000-10,000**: Split-plane. Live maps read from memory/streams. The database is only updated transactionally on critical checkpoints or batched historical intervals.
3. **1,000,000+**: Hex-grid clustering (H3) and dedicated geo-spatial ingestion pipelines.

## Honest Limits & Trade-offs

- **Memory Ephemerality**: High-frequency pings exist only in-flight or in-memory. If a pod dies, the driver map jumps momentarily until the next ping arrives.
- **PostGIS Constraints**: `ST_DWithin` searches scale well with GIST indexes, but write amplification on those indexes dictates overall write capacity.

## How to Run the Live Test

Verify the split-plane updates and spatial radius dispatch:
```bash
go test -race -v -run TestLocation .
```
