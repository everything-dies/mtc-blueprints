# 09. YouTube ABR (Adaptive Bitrate)

## Whiteboard Myth vs. Real Primitive

**The Myth**: "Spawn an FFmpeg goroutine when the video upload finishes."  
**The Reality**: Pods get restarted, memory exhausts during transcoding, and jobs disappear into the void with zero retries.

The real primitive is a **durable state machine flow** orchestrating external, dedicated compute resources safely.

## Architecture Breakdown

- **Circle 1**: PostgreSQL 17 tracking the definitive state machine transitions: `uploaded` -> `transcoding` -> `published`.
- **Circle 2**: 
  - `mtc-blob` handling the initial presigned ingest to MinIO.
  - A transactional outbox dispatching the transcoding job payload off the API pods.
- **Circle 3**: 
  - Real FFmpeg worker pods picking up jobs, downloading raw video, and transcoding multi-bitrate 360p+720p HLS `master.m3u8` and `.ts` segments back to MinIO.
  - MinIO serving the final HLS manifest.

## 1 -> 1,000 -> 1,000,000 Evolution

1. **1-1,000**: Synchronous shell `exec.Command("ffmpeg")` on the API pod. Will fail immediately under load.
2. **1,000-10,000**: Durable outbox orchestration. Dedicated FFmpeg workers poll for work, do heavy CPU lifting, and update state transition endpoints upon success.
3. **1,000,000+**: Specialized hardware encoding (ASICs/GPUs) and global CDN segment caching.

## Honest Limits & Trade-offs

- **Worker Capacity**: Strictly bound by the CPU/GPU resources allocated to the isolated FFmpeg worker pool.
- **Latency**: Heavy transcoding is slow. The database state machine requires robust retry and dead-letter logic for corrupted source files.

## How to Run the Live Test

Verify the `mtc-blob` -> outbox -> FFmpeg -> MinIO flow:
```bash
go test -race -v -run TestTranscode .
```
