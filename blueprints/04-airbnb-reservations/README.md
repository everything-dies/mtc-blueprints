# 04. Airbnb Reservations

## Whiteboard Myth vs. Real Primitive

**The Myth**: "Use a distributed lock to prevent double bookings."  
**The Reality**: Distributed locks expire, network partitions cause split-brain scenarios, and manual application-level checks invariably result in race conditions.

The real primitive is **compiler-enforced atomic exclusion at the storage layer**.

## Architecture Breakdown

- **Circle 1**: PostgreSQL 17 utilizing `btree_gist` and `EXCLUDE USING gist` to enforce atomic overlap exclusion natively at the row level. Combined with If-Match optimistic concurrency for safe mutation. Durable flow hold expiry manages abandoned carts.
- **Circle 2**: `mtc-guard` providing AIMD (Additive Increase/Multiplicative Decrease) connection pool protection to prevent thundering herds from dropping the database under lock contention.
- **Circle 3**: None required.

## 1 -> 1,000 -> 1,000,000 Evolution

1. **1-1,000**: Application-level `SELECT ... FOR UPDATE`. Brittle and prone to deadlocks.
2. **1,000-10,000**: `EXCLUDE USING gist` pushes the invariant into the storage engine. `mtc-guard` sheds load gracefully when contention spikes.
3. **1,000,000+**: Hard partitioning of inventory by geography or property ID across isolated database shards.

## Honest Limits & Trade-offs

- **Write Contention**: GIST index updates on highly concurrent overlapping ranges incur locking overhead. Bounded strictly by PostgreSQL lock contention and pool size.
- **Not Global Spanner**: Requires inventory to live within a single logical relational domain.

## How to Run the Live Test

Verify double-booking rejection and hold expirations:
```bash
go test -race -v -run TestReservations .
```
