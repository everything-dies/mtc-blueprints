# 08. Google Autocomplete

## Whiteboard Myth vs. Real Primitive

**The Myth**: "Update Elasticsearch synchronously whenever a record changes."  
**The Reality**: Distributed transactions fail. The index gets out of sync with the primary database, resulting in stale data and 404s on user clicks.

The real primitive is a **TLA+-verified transactional outbox**. Write the mutation and the search intent to the primary database in exactly one transaction, then asynchronously project it.

## Architecture Breakdown

- **Circle 1**: PostgreSQL 17 holding the canonical data and the transactional outbox table.
- **Circle 2**: The TLA+-verified outbox worker polling and guaranteeing at-least-once delivery to the search engine.
- **Circle 3**: 
  - **Tier 1 (1-10k scale)**: PostgreSQL `pg_trgm` GIN index for native substring search without external dependencies.
  - **Tier 2 (10k-1M scale)**: Outbox-synced Meilisearch for ultra-fast, typo-tolerant prefix search, applying tenant filter isolation.

## 1 -> 1,000 -> 1,000,000 Evolution

1. **1-1,000**: Native `ILIKE '%query%'` or `pg_trgm` GIN index searches directly against PostgreSQL. Exact same write contract from day one.
2. **1,000-10,000**: The outbox worker activates, streaming updates reliably to Meilisearch. Queries shift to the Meilisearch frontend.
3. **1,000,000+**: Sharded inverted indexes across massive search clusters.

## Honest Limits & Trade-offs

- **Indexing Latency**: The outbox implies eventual consistency. An entity created in PostgreSQL will not appear in Meilisearch for ~50-200ms.
- **Throughput**: Bounded by Meilisearch indexing capacity.

## How to Run the Live Test

Verify the unified write contract and outbox projection reliability:
```bash
go test -race -v -run TestAutocomplete .
```
