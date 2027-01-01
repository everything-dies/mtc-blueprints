# 07. Dropbox File Sync

## Whiteboard Myth vs. Real Primitive

**The Myth**: "Stream the file through the API server, then save it to the database."  
**The Reality**: Memory exhaustion, blocked I/O threads, and massive bandwidth costs on the API pods.

The real primitive is **delegated client-side transfers** paired with **durable manifest verification**. The application server never touches the file bytes.

## Architecture Breakdown

- **Circle 1**: PostgreSQL 17 managing immutable revisions and file metadata under strict `FORCE RLS`.
- **Circle 2**: 
  - `mtc-blob` generating presigned S3/MinIO upload/download URLs. Exactly 0 file bytes pass through the Go API pods.
  - A durable `mtc` flow state machine that activates after upload to verify the SHA-256 chunk manifest before committing the immutable revision to the database.
- **Circle 3**: MinIO / S3 serving as the raw block storage backend.

## 1 -> 1,000 -> 1,000,000 Evolution

1. **1-1,000**: `multipart/form-data` through the Go server to disk.
2. **1,000-10,000**: Presigned URLs shift bandwidth entirely to S3. Go API pods handle metadata and cryptographic manifest verification.
3. **1,000,000+**: Edge-accelerated uploads, intelligent chunk deduplication, and block-level diffing protocols.

## Honest Limits & Trade-offs

- **Client Complexity**: Requires a thicker client capable of negotiating URLs, chunking files, calculating SHA-256 hashes, and resuming uploads.
- **Storage Bandwidth**: Bound solely by S3 ingestion bandwidth and database metadata transaction throughput.

## How to Run the Live Test

Verify the zero-byte transfer contract and immutable revision commits:
```bash
go test -race -v -run TestFileSync .
```
