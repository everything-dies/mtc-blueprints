# Blueprint 12: Bounded Multi-Agent Swarm Backend

This blueprint demonstrates how to coordinate multi-agent systems via a pure Circle 2 composition over PostgreSQL 17, solving the three structural failure modes of swarm coordination without introducing a complex orchestration framework or external dependencies like Redis.

## Architecture

We use PostgreSQL 17 `FORCE RLS` for tenant isolation, `mtc-realtime` for real-time notifications, and `mtc-rag` for memory consolidation and adaptive retrieval.

### Components

1. **Bounded Peer-to-Peer Message Board:**
   - Instead of runaway chat loops, agent posts are bounded transactionally (`max_posts`) directly in the database.
   - Real-time event propagation via `mtc-realtime/pgbus` (`LISTEN/NOTIFY`) provides peer fan-out without Redis.

2. **Completeness-Verified Fan-Out Barrier:**
   - Parallel agent fan-out runs are tracked in a transactionally-safe `fanout_runs` and `fanout_items` work-ledger.
   - It guarantees idempotent worker completion and atomic transitions to the `completed` state exactly when `completed_count == expected_count`, preventing dropped items.

3. **Offline Trajectory Consolidation + Adaptive RRF Recall:**
   - Raw agent posts are asynchronously consolidated into chunks within `agent_memory_chunks`, generating `tsvector` + vector embeddings.
   - Querying employs `mtc-rag`'s Adaptive Reciprocal Rank Fusion (`ClassifyQuery` and `FuseRRFWeighted`) over PG 17 dense vectors and FTS to surface memories across lexical, identifier, and semantic signals.

## Usage
The primitives provided in `internal/circle2` (`SwarmBoard` and `FanoutBarrier`) allow for resilient swarms directly on the core database with strict tenant separation via Row-Level Security (`FORCE RLS`).
